package board

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oflannabhra/deck-tuner/internal/deckjson"
	"github.com/oflannabhra/deck-tuner/internal/events"
)

const fixtures = "../reduce/testdata"

// snapMismatch is one disagreement between the replay and a snap record.
type snapMismatch struct {
	job   string
	t     int
	seat  int
	field string
	got   string
	want  string
}

func (m snapMismatch) String() string {
	return fmt.Sprintf("%s t=%d seat %d %s: replay %s, snap %s", m.job, m.t, m.seat, m.field, m.got, m.want)
}

// loadDecksByName loads deck.json files from dir keyed by deck name.
func loadDecksByName(t *testing.T, dir string) map[string]*deckjson.DeckJSON {
	t.Helper()
	paths, _ := filepath.Glob(filepath.Join(dir, "*.deck.json"))
	out := map[string]*deckjson.DeckJSON{}
	for _, p := range paths {
		d, err := deckjson.LoadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		out[d.Name] = d
	}
	return out
}

func gameDecks(t *testing.T, g *events.Game, byName map[string]*deckjson.DeckJSON) [5]*deckjson.DeckJSON {
	t.Helper()
	var decks [5]*deckjson.DeckJSON
	seats, _ := g.Records[0].Fields["seats"].([]any)
	for _, s := range seats {
		m := s.(map[string]any)
		n, _ := m["seat"].(interface{ String() string })
		var seat int
		fmt.Sscanf(n.String(), "%d", &seat)
		d := byName[m["deck"].(string)]
		if d == nil {
			t.Fatalf("%s: no deck %v", g.JobID, m["deck"])
		}
		decks[seat] = d
	}
	return decks
}

// checkSnaps replays a game and compares every snap with the replay.
func checkSnaps(t *testing.T, g *events.Game, decks [5]*deckjson.DeckJSON) []snapMismatch {
	t.Helper()
	recs, err := DecodeGame(g)
	if err != nil {
		t.Fatal(err)
	}
	var out []snapMismatch
	add := func(r Rec, field string, got, want any) {
		out = append(out, snapMismatch{g.JobID, r.T, r.Seat, field, fmt.Sprint(got), fmt.Sprint(want)})
	}
	st, err := Replay(recs, g.Records[0].Raw, decks, Hooks{Record: func(st *State, r Rec) {
		if r.K != "snap" {
			return
		}
		for i, l := range r.Life {
			s := st.Seats[i+1]
			if l == nil {
				if s.Alive {
					add(r, fmt.Sprintf("life[%d]", i+1), s.Life, "null")
				}
				continue
			}
			if s.Life != *l {
				add(r, fmt.Sprintf("life[%d]", i+1), s.Life, *l)
			}
		}
	}})
	for _, d := range st.SnapDiffs {
		r := Rec{T: d.T, Seat: d.Seat}
		if len(d.HandExtra) > 0 || len(d.HandMissed) > 0 {
			add(r, "hand", fmt.Sprintf("extra %v", d.HandExtra), fmt.Sprintf("missed %v", d.HandMissed))
		}
		if d.Lands[0] != d.Lands[1] {
			add(r, "lands", d.Lands[0], d.Lands[1])
		}
		if d.Creatures[0] != d.Creatures[1] {
			add(r, "creatures", d.Creatures[0], d.Creatures[1])
		}
		if d.Lib[0] != d.Lib[1] {
			add(r, "lib", d.Lib[0], d.Lib[1])
		}
	}
	if err != nil {
		t.Fatalf("%s: %v", g.JobID, err)
	}
	return out
}

// TestSnapsPhase3All replays every game of a phase 3 run directory when
// DECKTUNER_PHASE3_DIR is set (decks from the fixtures, by name).
func TestSnapsPhase3All(t *testing.T) {
	dir := os.Getenv("DECKTUNER_PHASE3_DIR")
	if dir == "" {
		t.Skip("DECKTUNER_PHASE3_DIR not set")
	}
	byName := loadDecksByName(t, filepath.Join(fixtures, "decks"))
	byField := map[string]int{}
	shown := 0
	snaps := 0
	for _, f := range []string{"aa1", "aa2", "ab", "xpos-1"} {
		games, err := events.ReadFile(filepath.Join(dir, f+".events.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range games {
			for _, r := range g.Records {
				if r.K == "snap" {
					snaps++
				}
			}
			for _, m := range checkSnaps(t, g, gameDecks(t, g, byName)) {
				byField[m.field]++
				if shown < 60 || strings.Contains(os.Getenv("DECKTUNER_SHOW"), m.field) {
					t.Log(m)
					shown++
				}
			}
		}
	}
	t.Logf("snaps %d, mismatches by field %v", snaps, byField)
}

func fmtInt(n int) string { return fmt.Sprint(n) }
