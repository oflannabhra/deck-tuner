package board

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/oflannabhra/deck-tuner/internal/events"
)

func replayFile(t *testing.T, name string) []*State {
	t.Helper()
	byName := loadDecksByName(t, filepath.Join(fixtures, "decks"))
	games, err := events.ReadFile(filepath.Join(fixtures, name))
	if err != nil {
		t.Fatal(err)
	}
	var out []*State
	for _, g := range games {
		recs, err := DecodeGame(g)
		if err != nil {
			t.Fatal(err)
		}
		st, err := Replay(recs, g.Records[0].Raw, gameDecks(t, g, byName), Hooks{})
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, st)
	}
	return out
}

func zoneOf(t *testing.T, st *State, ref string) string {
	t.Helper()
	c, ok := st.Cards[ref]
	if !ok {
		t.Fatalf("%s: no card %s", st.JobID, ref)
	}
	return c.Zone
}

func noSnapDiffs(t *testing.T, st *State) {
	t.Helper()
	for _, d := range st.SnapDiffs {
		t.Errorf("%s: snap t=%d seat %d disagrees: %+v", st.JobID, d.T, d.Seat, d)
	}
}

func TestCounteredPermanent(t *testing.T) {
	st := replayFile(t, "hand-countered.events.jsonl")[0]
	noSnapDiffs(t, st)
	for ref, want := range map[string]string{
		"1.84": Battlefield, // Sol Ring resolved
		"2.51": Graveyard,   // Llanowar Elves countered: never entered
		"1.22": Exile,       // Flumph resolved, then exiled by Swords to Plowshares
		"3.82": Graveyard,   // the instant resolved to the graveyard
		"2.18": Battlefield,
	} {
		if got := zoneOf(t, st, ref); got != want {
			t.Errorf("%s in %s, want %s", ref, got, want)
		}
	}
	if st.Seats[1].Life != 42 {
		t.Errorf("seat 1 life %d, want 42", st.Seats[1].Life)
	}
}

func TestTokenLeavesBattlefield(t *testing.T) {
	var entered, left []string
	byName := loadDecksByName(t, filepath.Join(fixtures, "decks"))
	games, _ := events.ReadFile(filepath.Join(fixtures, "hand-token.events.jsonl"))
	recs, _ := DecodeGame(games[0])
	st, err := Replay(recs, games[0].Records[0].Raw, gameDecks(t, games[0], byName), Hooks{
		Enter: func(_ *State, c *Card, _ Rec) {
			if c.Token {
				entered = append(entered, c.Ref)
			}
		},
		Leave: func(_ *State, c *Card, to string, _ Rec) {
			if c.Token {
				left = append(left, c.Ref+">"+to)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	noSnapDiffs(t, st)
	if !slices.Equal(entered, []string{"t1", "t2"}) || !slices.Equal(left, []string{"t1>graveyard", "t2>graveyard"}) {
		t.Errorf("entered %v left %v", entered, left)
	}
	for _, ref := range []string{"t1", "t2"} {
		if got := zoneOf(t, st, ref); got != Gone {
			t.Errorf("%s in %s, want gone (a token ceases to exist off the battlefield)", ref, got)
		}
	}
	if !st.Cards["t1"].Is("Treasure") || !st.Cards["t2"].Is("Creature") {
		t.Error("token types not taken from the token record")
	}
	if got := st.Cards["4.20"].Counters["p1p1"]; got != 1 {
		t.Errorf("4.20 p1p1 counters %d, want 1", got)
	}
}

func TestDuplicatedGameReplaysBothCopies(t *testing.T) {
	sts := replayFile(t, "hand-dup.events.jsonl")
	if len(sts) != 2 {
		t.Fatalf("%d games, want 2", len(sts))
	}
	// The first copy stopped before the sacrifices; the second has them.
	if zoneOf(t, sts[0], "t1") != Battlefield || zoneOf(t, sts[1], "t1") != Gone {
		t.Error("copies did not replay independently")
	}
}

func TestSeatLosesMidGame(t *testing.T) {
	st := replayFile(t, "hand-lose.events.jsonl")[0]
	noSnapDiffs(t, st)
	s := st.Seats[3]
	if s.Alive || s.LostT != 5 || s.LostOwn != 1 || s.LoseReason != "life" {
		t.Errorf("seat 3: alive %v lost t=%d own=%d reason %q", s.Alive, s.LostT, s.LostOwn, s.LoseReason)
	}
	if st.Alive() != 3 {
		t.Errorf("alive %d, want 3", st.Alive())
	}
	for _, ref := range []string{"3.23", "3.51", "3.c1"} {
		if got := zoneOf(t, st, ref); got != Gone {
			t.Errorf("%s in %s, want gone with its owner", ref, got)
		}
	}
	if n := len(st.Battlefield(3)); n != 0 {
		t.Errorf("seat 3 still controls %d permanents", n)
	}
}

// knownSnapExceptions are snaps in the phase 3 fixtures where the replayed
// creature count cannot match, with the reason. Schema 1 events do not
// record phasing or control changes.
var knownSnapExceptions = map[string]string{
	"aa1-3 t=44 seat 2 creatures": "Ripples of Potential phased out four of Animar's creatures",
	"ab-3 t=44 seat 2 creatures":  "Ripples of Potential phased out four of Animar's creatures",
}

func TestPhase3FixturesMatchSnaps(t *testing.T) {
	byName := loadDecksByName(t, filepath.Join(fixtures, "decks"))
	seen := map[string]bool{}
	for _, f := range []string{"aa1-1", "aa1-3", "ab-3", "xpos-116"} {
		games, err := events.ReadFile(filepath.Join(fixtures, f+".events.jsonl.gz"))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range checkSnaps(t, games[0], gameDecks(t, games[0], byName)) {
			key := m.job + " t=" + itoa(m.t) + " seat " + itoa(m.seat) + " " + m.field
			if _, ok := knownSnapExceptions[key]; ok {
				seen[key] = true
				continue
			}
			t.Errorf("unexpected: %s", m)
		}
	}
	for k, why := range knownSnapExceptions {
		if !seen[k] {
			t.Errorf("known exception no longer occurs (remove it): %s (%s)", k, why)
		}
	}
}

func itoa(n int) string {
	return fmtInt(n)
}
