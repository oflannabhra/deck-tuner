package milestone

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oflannabhra/deck-tuner/internal/board"
	"github.com/oflannabhra/deck-tuner/internal/deckjson"
	"github.com/oflannabhra/deck-tuner/internal/events"
	"github.com/oflannabhra/deck-tuner/internal/gameplan"
)

const fixtures = "../reduce/testdata"

func loadPlan(t *testing.T, deck string) *gameplan.Plan {
	t.Helper()
	p, err := gameplan.LoadFile(filepath.Join(fixtures, "gameplans", deck+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func loadDeck(t *testing.T, path string) *deckjson.DeckJSON {
	t.Helper()
	d, err := deckjson.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// evalGame replays one fixture game with an evaluator for every seat.
func evalGame(t *testing.T, file string) []Row {
	t.Helper()
	games, err := events.ReadFile(filepath.Join(fixtures, file))
	if err != nil {
		t.Fatal(err)
	}
	g := games[len(games)-1]
	recs, err := board.DecodeGame(g)
	if err != nil {
		t.Fatal(err)
	}
	var decks [5]*deckjson.DeckJSON
	var evs []*Evaluator
	seats, _ := g.Records[0].Fields["seats"].([]any)
	for i, s := range seats {
		name := s.(map[string]any)["deck"].(string)
		decks[i+1] = loadDeck(t, filepath.Join(fixtures, "decks", name+".deck.json"))
		if strings.HasSuffix(name, "-b") {
			name = strings.TrimSuffix(name, "-b")
		}
		ev, err := New(loadPlan(t, name), i+1, decks[i+1])
		if err != nil {
			t.Fatal(err)
		}
		evs = append(evs, ev)
	}
	var hooks []board.Hooks
	for _, ev := range evs {
		hooks = append(hooks, ev.Hooks())
	}
	st, err := board.Replay(recs, g.Records[0].Raw, decks, board.Hooks{
		Record: func(st *board.State, r board.Rec) {
			for _, h := range hooks {
				h.Record(st, r)
			}
		},
		Enter: func(st *board.State, c *board.Card, r board.Rec) {
			for _, h := range hooks {
				h.Enter(st, c, r)
			}
		},
		Leave: func(st *board.State, c *board.Card, to string, r board.Rec) {
			for _, h := range hooks {
				h.Leave(st, c, to, r)
			}
		},
		Resolve: func(st *board.State, c *board.Card, countered bool, r board.Rec) {
			for _, h := range hooks {
				h.Resolve(st, c, countered, r)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var out []Row
	for _, ev := range evs {
		out = append(out, ev.Rows(st)...)
	}
	return out
}

func fmtRow(r Row) string {
	s := fmt.Sprintf("seat %d %-24s %-26s %-12s %-11s", r.Seat, r.Deck, r.MilestoneID+"/"+r.Part, r.Kind, r.Status)
	if r.OwnTurn != nil {
		s += fmt.Sprintf(" own=%d", *r.OwnTurn)
	}
	if r.Value != nil {
		s += fmt.Sprintf(" value=%.3f", *r.Value)
	}
	if r.Reason != "" {
		s += " (" + r.Reason + ")"
	}
	return s
}

func TestPhase3FixturesEvaluate(t *testing.T) {
	for _, f := range []string{"aa1-1", "aa1-3", "ab-3", "xpos-116"} {
		rows := evalGame(t, f+".events.jsonl.gz")
		if len(rows) == 0 {
			t.Errorf("%s: no rows", f)
		}
		if os.Getenv("SHOW_ROWS") != "" {
			t.Logf("== %s", f)
			for _, r := range rows {
				t.Log(fmtRow(r))
			}
		}
	}
}
