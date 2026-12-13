package reduce

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/oflannabhra/deck-tuner/internal/board"
	"github.com/oflannabhra/deck-tuner/internal/deckjson"
	"github.com/oflannabhra/deck-tuner/internal/events"
	"github.com/oflannabhra/deck-tuner/internal/gameplan"
	"github.com/oflannabhra/deck-tuner/internal/jobs"
	"github.com/oflannabhra/deck-tuner/internal/store"
)

// deckHashDriftWarning is emitted once per deck path when the deck.json file's
// SHA-256 differs from game_start's deck_sha256, but its name, library slot
// set, and commander names still match. Event files do not carry slot card
// names, so checking name, slot set, and commanders is the strongest identity
// check available.
const deckHashDriftWarning = "deck.json differs from the one played (hash); slots and commanders match, using its current tags"

// Options configures a reduce Run.
type Options struct {
	JobsPaths    []string
	ResultsPaths []string
	EventsPaths  []string // event files (.jsonl / .jsonl.gz) or directories
	OutPath      string
	Rebuild      bool
	GameplanDir  string
	Build        string // defaults to BuildVersion() when empty
}

// TableCounts records rows inserted per results.sqlite table during a Run.
type TableCounts struct {
	Games      int
	Seats      int
	Cards      int
	Turns      int
	Milestones int
}

// Summary reports the outcome of a reduce Run.
type Summary struct {
	GamesAdded        int
	GamesSkipped      int      // already in the database
	DuplicatesDropped int      // earlier duplicate copies skipped
	MissingResults    []string // job_ids skipped because no result line was found
	Refused           int
	RefusedErrors     []string
	Warnings          []string
	Rows              TableCounts
	Elapsed           time.Duration
}

// WriteSummary writes warnings, refusal errors, and the run summary to w.
func (s *Summary) WriteSummary(w io.Writer) {
	for _, warn := range s.Warnings {
		fmt.Fprintf(w, "warning: %s\n", warn)
	}
	for _, msg := range s.RefusedErrors {
		fmt.Fprintf(w, "refused: %s\n", msg)
	}
	fmt.Fprintf(w, "reduce: added=%d skipped=%d duplicates_dropped=%d missing_results=%d refused=%d warnings=%d elapsed=%s\n",
		s.GamesAdded, s.GamesSkipped, s.DuplicatesDropped, len(s.MissingResults), s.Refused, len(s.Warnings), s.Elapsed.Round(time.Millisecond))
	if len(s.MissingResults) > 0 {
		fmt.Fprintf(w, "missing results (%d): %s\n", len(s.MissingResults), strings.Join(s.MissingResults, ", "))
	}
	fmt.Fprintf(w, "rows: games=%d game_seats=%d game_cards=%d turns=%d milestones=%d\n",
		s.Rows.Games, s.Rows.Seats, s.Rows.Cards, s.Rows.Turns, s.Rows.Milestones)
}

// BuildVersion returns the module's VCS revision from runtime/debug.ReadBuildInfo,
// or "dev" when unavailable.
func BuildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" && s.Value != "" {
			return s.Value
		}
	}
	return "dev"
}

type gameLoc struct {
	fileIdx int
	ordinal int
}

type loadedDeck struct {
	deck   *deckjson.DeckJSON
	sha256 string
}

type deckInput struct {
	path   string
	sha256 string
}

type gameStartSeat struct {
	Seat       int      `json:"seat"`
	Deck       string   `json:"deck"`
	DeckSHA256 string   `json:"deck_sha256"`
	Commanders []string `json:"commanders"`
	Library    []int    `json:"library"`
}

type gameStartInfo struct {
	JobID string          `json:"job_id"`
	Seats []gameStartSeat `json:"seats"`
}

// Run executes the two-pass reduce pipeline over the configured input files and
// writes the resulting rows into opts.OutPath.
func Run(opts Options) (*Summary, error) {
	start := time.Now()
	summary := &Summary{}

	eventFiles, err := expandEventsPaths(opts.EventsPaths)
	if err != nil {
		return nil, err
	}

	build := opts.Build
	if build == "" {
		build = BuildVersion()
	}

	db, err := store.Open(opts.OutPath, store.Options{
		Rebuild: opts.Rebuild,
		Build:   build,
	})
	if err != nil {
		return nil, err
	}
	defer db.Close()

	known, err := db.KnownJobs()
	if err != nil {
		return nil, err
	}

	jobByID := make(map[string]jobs.Job)
	for _, jp := range opts.JobsPaths {
		sha, err := fileSHA256(jp)
		if err != nil {
			return nil, fmt.Errorf("hash jobs %s: %w", jp, err)
		}
		jlist, err := jobs.ReadJobs(jp)
		if err != nil {
			return nil, err
		}
		if err := db.AddInput(jp, "jobs", sha); err != nil {
			return nil, err
		}
		for _, j := range jlist {
			if _, exists := jobByID[j.JobID]; exists {
				return nil, fmt.Errorf("duplicate job_id %q across jobs files", j.JobID)
			}
			jobByID[j.JobID] = j
		}
	}

	resByID := make(map[string]jobs.Result)
	for _, rp := range opts.ResultsPaths {
		sha, err := fileSHA256(rp)
		if err != nil {
			return nil, fmt.Errorf("hash results %s: %w", rp, err)
		}
		rlist, err := jobs.ReadResults(rp)
		if err != nil {
			return nil, err
		}
		if err := db.AddInput(rp, "results", sha); err != nil {
			return nil, err
		}
		for _, r := range rlist {
			resByID[r.JobID] = r
		}
	}

	// Pass 1: stream every events file to locate the last copy of each job_id
	// and record each events file in the inputs table.
	lastCopy := make(map[string]gameLoc)
	for fileIdx, ep := range eventFiles {
		sha, err := fileSHA256(ep)
		if err != nil {
			return nil, fmt.Errorf("hash events %s: %w", ep, err)
		}
		if err := db.AddInput(ep, "events", sha); err != nil {
			return nil, err
		}
		r, err := events.Open(ep)
		if err != nil {
			return nil, fmt.Errorf("open events %s: %w", ep, err)
		}
		for ordinal := 0; ; ordinal++ {
			g, err := r.NextGame()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				_ = r.Close()
				return nil, fmt.Errorf("read events %s: %w", ep, err)
			}
			if g.JobID != "" {
				if _, exists := lastCopy[g.JobID]; exists {
					summary.DuplicatesDropped++
				}
				lastCopy[g.JobID] = gameLoc{fileIdx: fileIdx, ordinal: ordinal}
			}
		}
		if stray := r.StrayRecords(); len(stray) > 0 {
			rec := stray[0]
			_ = r.Close()
			return nil, fmt.Errorf("%s:%d: record outside a game", rec.File, rec.Line)
		}
		if err := r.Close(); err != nil {
			return nil, fmt.Errorf("close events %s: %w", ep, err)
		}
	}

	deckCache := make(map[string]*loadedDeck)
	deckWarned := make(map[string]bool)
	planCache := make(map[string]*gameplan.Plan)
	planMissing := make(map[string]bool)

	refuse := func(msg string) {
		summary.Refused++
		summary.RefusedErrors = append(summary.RefusedErrors, msg)
	}

	// Pass 2: stream each events file again and process only last copies not
	// already in the database, committing one transaction per events file.
	for fileIdx, ep := range eventFiles {
		r, err := events.Open(ep)
		if err != nil {
			return nil, fmt.Errorf("open events %s: %w", ep, err)
		}

		tx, err := db.Begin()
		if err != nil {
			_ = r.Close()
			return nil, err
		}

		var pendingDeckInputs []deckInput
		loadDeck := func(path string) (*loadedDeck, error) {
			if ld, ok := deckCache[path]; ok {
				return ld, nil
			}
			sha, err := fileSHA256(path)
			if err != nil {
				return nil, fmt.Errorf("read deck %s: %w", path, err)
			}
			d, err := deckjson.LoadFile(path)
			if err != nil {
				return nil, err
			}
			ld := &loadedDeck{deck: d, sha256: sha}
			deckCache[path] = ld
			pendingDeckInputs = append(pendingDeckInputs, deckInput{path: path, sha256: sha})
			return ld, nil
		}

		loadPlan := func(d *deckjson.DeckJSON) (*gameplan.Plan, error) {
			var planPath string
			if opts.GameplanDir != "" {
				planPath = filepath.Join(opts.GameplanDir, d.Name+".yaml")
			} else if d.Gameplan != nil && d.Gameplan.Path != "" {
				planPath = d.Gameplan.Path
			} else {
				return nil, nil
			}
			if p, ok := planCache[planPath]; ok {
				return p, nil
			}
			if planMissing[planPath] {
				return nil, nil
			}
			if _, err := os.Stat(planPath); err != nil {
				if errors.Is(err, os.ErrNotExist) {
					planMissing[planPath] = true
					return nil, nil
				}
				return nil, fmt.Errorf("stat game plan %s: %w", planPath, err)
			}
			p, err := gameplan.LoadFile(planPath)
			if err != nil {
				return nil, err
			}
			planCache[planPath] = p
			return p, nil
		}

		var fatalErr error
		for ordinal := 0; ; ordinal++ {
			g, err := r.NextGame()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				fatalErr = fmt.Errorf("read events %s: %w", ep, err)
				break
			}

			if g.JobID == "" {
				refuse(fmt.Sprintf("%s:%d: missing job_id in game_start", g.File, g.StartLine))
				continue
			}

			loc := gameLoc{fileIdx: fileIdx, ordinal: ordinal}
			if lastCopy[g.JobID] != loc {
				continue
			}

			if known[g.JobID] {
				summary.GamesSkipped++
				continue
			}

			if parseErr := firstParseErr(g); parseErr != nil {
				refuse(fmt.Sprintf("%s: %v", g.JobID, parseErr))
				continue
			}
			if !g.HasEnd {
				refuse(fmt.Sprintf("%s: %s:%d: missing game_end", g.JobID, g.File, g.EndLine))
				continue
			}

			job, ok := jobByID[g.JobID]
			if !ok {
				refuse(fmt.Sprintf("%s: missing job in jobs files", g.JobID))
				continue
			}

			res, ok := resByID[g.JobID]
			if !ok {
				summary.MissingResults = append(summary.MissingResults, g.JobID)
				summary.Warnings = append(summary.Warnings, fmt.Sprintf("%s: missing result line, skipping (sim will replay it)", g.JobID))
				continue
			}

			gotHash := events.Hash(g)
			if gotHash != res.EventsSHA256 {
				refuse(fmt.Sprintf("%s: events_sha256 mismatch (computed %s, result %s)", g.JobID, gotHash, res.EventsSHA256))
				continue
			}

			var gs gameStartInfo
			if err := json.Unmarshal(g.Records[0].Raw, &gs); err != nil {
				refuse(fmt.Sprintf("%s: decode game_start: %v", g.JobID, err))
				continue
			}
			gsSeats := make(map[int]gameStartSeat, len(gs.Seats))
			for _, s := range gs.Seats {
				gsSeats[s.Seat] = s
			}
			if len(gsSeats) != 4 {
				refuse(fmt.Sprintf("%s: game_start has %d seats, want 4", g.JobID, len(gsSeats)))
				continue
			}

			var (
				decks       [5]*deckjson.DeckJSON
				plans       [5]*gameplan.Plan
				driftPaths  []string
				seatRefused bool
			)
			for s := 1; s <= 4; s++ {
				gsSeat, ok := gsSeats[s]
				if !ok {
					refuse(fmt.Sprintf("%s: game_start missing seat %d", g.JobID, s))
					seatRefused = true
					break
				}
				deckPath := job.Seats[s-1].Deck
				ld, err := loadDeck(deckPath)
				if err != nil {
					refuse(fmt.Sprintf("%s: seat %d deck %q: %v", g.JobID, s, gsSeat.Deck, err))
					seatRefused = true
					break
				}
				if ld.sha256 != gsSeat.DeckSHA256 {
					if !deckMatchesStart(ld.deck, gsSeat) {
						refuse(fmt.Sprintf("%s: seat %d deck %q (%s) does not match game_start", g.JobID, s, gsSeat.Deck, deckPath))
						seatRefused = true
						break
					}
					driftPaths = append(driftPaths, deckPath)
				}
				p, err := loadPlan(ld.deck)
				if err != nil {
					refuse(fmt.Sprintf("%s: seat %d deck %q game plan: %v", g.JobID, s, ld.deck.Name, err))
					seatRefused = true
					break
				}
				decks[s] = ld.deck
				plans[s] = p
			}
			if seatRefused {
				continue
			}

			recs, err := board.DecodeGame(g)
			if err != nil {
				refuse(fmt.Sprintf("%s: decode records: %v", g.JobID, err))
				continue
			}

			rows, err := Game(GameInput{
				Records:      recs,
				RawStart:     g.Records[0].Raw,
				EventsSHA256: gotHash,
				EventsFile:   ep,
				Job:          job,
				Result:       res,
				Decks:        decks,
				Plans:        plans,
			})
			if err != nil {
				refuse(err.Error())
				continue
			}

			for _, dp := range driftPaths {
				if !deckWarned[dp] {
					deckWarned[dp] = true
					summary.Warnings = append(summary.Warnings, fmt.Sprintf("%s: %s", dp, deckHashDriftWarning))
				}
			}

			if err := insertGameRows(tx, rows); err != nil {
				fatalErr = err
				break
			}

			known[g.JobID] = true
			summary.GamesAdded++
			summary.Rows.Games++
			summary.Rows.Seats += len(rows.Seats)
			summary.Rows.Cards += len(rows.Cards)
			summary.Rows.Turns += len(rows.Turns)
			summary.Rows.Milestones += len(rows.Milestones)
			summary.Warnings = append(summary.Warnings, rows.Warnings...)
		}

		closeErr := r.Close()
		if fatalErr != nil {
			_ = tx.Rollback()
			return nil, fatalErr
		}
		if closeErr != nil {
			_ = tx.Rollback()
			return nil, fmt.Errorf("close events %s: %w", ep, closeErr)
		}
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("commit %s: %w", ep, err)
		}

		// Record deck inputs after the transaction closes to avoid contending
		// with store.DB's single-connection pool.
		for _, di := range pendingDeckInputs {
			if err := db.AddInput(di.path, "deck", di.sha256); err != nil {
				return nil, err
			}
		}
	}

	summary.Elapsed = time.Since(start)
	return summary, nil
}

func insertGameRows(tx *store.Tx, rows *GameRows) error {
	if err := tx.InsertGame(rows.Game); err != nil {
		return err
	}
	for _, s := range rows.Seats {
		if err := tx.InsertSeat(s); err != nil {
			return err
		}
	}
	for _, c := range rows.Cards {
		if err := tx.InsertCard(c); err != nil {
			return err
		}
	}
	for _, tr := range rows.Turns {
		if err := tx.InsertTurn(tr); err != nil {
			return err
		}
	}
	for _, m := range rows.Milestones {
		if err := tx.InsertMilestone(m); err != nil {
			return err
		}
	}
	return nil
}

func firstParseErr(g *events.Game) error {
	for _, rec := range g.Records {
		if rec.ParseErr != nil {
			return fmt.Errorf("%s:%d: %w", rec.File, rec.Line, rec.ParseErr)
		}
	}
	return nil
}

func deckMatchesStart(d *deckjson.DeckJSON, gs gameStartSeat) bool {
	if d.Name != gs.Deck {
		return false
	}
	if len(d.Commanders) != len(gs.Commanders) {
		return false
	}
	for i := range d.Commanders {
		if d.Commanders[i].Name != gs.Commanders[i] {
			return false
		}
	}
	if len(d.Cards) != len(gs.Library) {
		return false
	}
	deckSlots := make(map[int]bool, len(d.Cards))
	for _, c := range d.Cards {
		deckSlots[c.Slot] = true
	}
	if len(deckSlots) != len(gs.Library) {
		return false
	}
	seenLib := make(map[int]bool, len(gs.Library))
	for _, slot := range gs.Library {
		if !deckSlots[slot] || seenLib[slot] {
			return false
		}
		seenLib[slot] = true
	}
	return true
}

func expandEventsPaths(inputs []string) ([]string, error) {
	var out []string
	for _, p := range inputs {
		info, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("stat %s: %w", p, err)
		}
		if !info.IsDir() {
			out = append(out, p)
			continue
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return nil, fmt.Errorf("read dir %s: %w", p, err)
		}
		var names []string
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if !strings.HasSuffix(name, ".jsonl") && !strings.HasSuffix(name, ".jsonl.gz") {
				continue
			}
			if name == "jobs.jsonl" || name == "results.jsonl" ||
				strings.HasSuffix(name, ".jobs.jsonl") || strings.HasSuffix(name, ".results.jsonl") {
				continue
			}
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			out = append(out, filepath.Join(p, name))
		}
	}
	return out, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
