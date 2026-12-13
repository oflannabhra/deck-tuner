package goldfish

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/oflannabhra/deck-tuner/internal/events"
)

// Mix is the seed derivation in docs/jobs-jsonl.md: SHA-256 over the parts joined
// with "/" (integers in decimal), the first 8 bytes as a big-endian signed int64.
func Mix(parts ...any) int64 {
	strs := make([]string, len(parts))
	for i, p := range parts {
		switch v := p.(type) {
		case string:
			strs[i] = v
		case int:
			strs[i] = strconv.Itoa(v)
		case int64:
			strs[i] = strconv.FormatInt(v, 10)
		default:
			panic(fmt.Sprintf("Mix: unsupported part %T", p))
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(strs, "/")))
	return int64(binary.BigEndian.Uint64(sum[:8]))
}

// Start is where one game begins: its deal, and the random stream that carries on into it.
type Start struct {
	Game  int
	Seed  int64
	JobID string
	deal  Deal
	pcg   rand.PCG
}

// SeededStart is game i of a run with seed S (docs/goldfish-json.md "Seeds").
func SeededStart(seed int64, i int, slots int) Start {
	pcg := rand.NewPCG(uint64(Mix(seed, "goldfish", i)), 0)
	r := rand.New(pcg)
	onPlay := 1+r.IntN(4) == 1
	lib := make([]int, slots)
	for k := range lib {
		lib[k] = k + 1
	}
	r.Shuffle(len(lib), func(a, b int) { lib[a], lib[b] = lib[b], lib[a] })
	return Start{Game: i, Seed: seed, deal: Deal{Library: lib, OnPlay: onPlay}, pcg: *pcg}
}

// Deal returns the start's deal (a copy).
func (s Start) Deal() Deal {
	return Deal{Library: append([]int(nil), s.deal.Library...), OnPlay: s.deal.OnPlay}
}

// ReadDeals reads each game_start's pinned library and first seat for the seat
// playing deckName. A (seed, deck_sha256) pair already read is skipped.
func ReadDeals(paths []string, deckName string) ([]Start, error) {
	var out []Start
	seen := map[string]bool{}
	for _, path := range paths {
		r, err := events.Open(path)
		if err != nil {
			return nil, err
		}
		for {
			g, err := r.NextGame()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				r.Close()
				return nil, err
			}
			if g == nil || len(g.Records) == 0 || g.Records[0].K != "game_start" {
				continue
			}
			var gs struct {
				JobID     string `json:"job_id"`
				Seed      int64  `json:"seed"`
				FirstSeat int    `json:"first_seat"`
				Seats     []struct {
					Seat    int    `json:"seat"`
					Deck    string `json:"deck"`
					SHA256  string `json:"deck_sha256"`
					Library []int  `json:"library"`
				} `json:"seats"`
			}
			if err := json.Unmarshal(g.Records[0].Raw, &gs); err != nil {
				r.Close()
				return nil, fmt.Errorf("%s line %d: game_start: %w", path, g.Records[0].Line, err)
			}
			for _, s := range gs.Seats {
				if s.Deck != deckName {
					continue
				}
				key := strconv.FormatInt(gs.Seed, 10) + "/" + s.SHA256
				if seen[key] {
					break
				}
				seen[key] = true
				pcg := rand.NewPCG(uint64(Mix(gs.Seed, "goldfish-deal")), 0)
				out = append(out, Start{
					Game:  len(out),
					Seed:  gs.Seed,
					JobID: gs.JobID,
					deal:  Deal{Library: s.Library, OnPlay: s.Seat == gs.FirstSeat},
					pcg:   *pcg,
				})
				break
			}
		}
		if err := r.Close(); err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no game_start in %d file(s) has a seat playing %q", len(paths), deckName)
	}
	return out, nil
}

// Run plays every start for every deck. records[v][i] is deck v's game i. The
// result does not depend on workers.
func Run(decks []*Deck, cfg Config, starts []Start, workers int) ([][]GameRecord, error) {
	for _, d := range decks {
		for _, s := range starts {
			if len(s.deal.Library) != len(d.Cards) {
				return nil, fmt.Errorf("deck %s has %d library cards, deal %d has %d", d.Name, len(d.Cards), s.Game, len(s.deal.Library))
			}
		}
	}
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	records := make([][]GameRecord, len(decks))
	for v := range records {
		records[v] = make([]GameRecord, len(starts))
	}
	type job struct{ v, i int }
	jobs := make(chan job, workers*4)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				s := starts[j.i]
				pcg := s.pcg
				rec := Play(decks[j.v], cfg, s.Deal(), &pcg)
				rec.Variant, rec.Game, rec.Seed, rec.JobID = j.v, s.Game, s.Seed, s.JobID
				records[j.v][j.i] = rec
			}
		}()
	}
	for i := range starts {
		for v := range decks {
			jobs <- job{v, i}
		}
	}
	close(jobs)
	wg.Wait()
	return records, nil
}
