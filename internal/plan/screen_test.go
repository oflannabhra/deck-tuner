package plan

import (
	"bytes"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/oflannabhra/deck-tuner/internal/cards"
	"github.com/oflannabhra/deck-tuner/internal/deckjson"
	"github.com/oflannabhra/deck-tuner/internal/goldfish"
)

func loadFixtureIndex(t *testing.T) *cards.Index {
	t.Helper()
	bulk := filepath.Join("..", "cards", "testdata", "oracle-cards-fixture.jsonl.gz")
	idx, err := cards.Load(bulk)
	if err != nil {
		t.Fatalf("load fixture bulk: %v", err)
	}
	return idx
}

// buildFixtureDeck writes a 99-card deck.json built from oracle-cards-fixture cards
// and loads it through goldfish.LoadDeck.
// Slots:
//
//	 1..19: Island (19)
//	20..37: Plains (18)  -> 37 lands total
//	    38: Thought Vessel (source, {2} -> {C})
//	    39: Arcane Signet (source, {2} -> any)
//	    40: Sol Ring (source, {1} -> {C}{C})
//	41..69: Swords to Plowshares (29, {W} plain)
//	70..99: Propaganda (30, {2}{U} plain)
func buildFixtureDeck(t *testing.T, dir, name string, idx *cards.Index, swaps map[int]string) *goldfish.Deck {
	t.Helper()
	cmdrCard, err := idx.Resolve("The Council of Four")
	if err != nil {
		t.Fatalf("resolve commander: %v", err)
	}
	slotNames := make([]string, 99)
	for i := 0; i < 19; i++ {
		slotNames[i] = "Island"
	}
	for i := 19; i < 37; i++ {
		slotNames[i] = "Plains"
	}
	slotNames[37] = "Thought Vessel"
	slotNames[38] = "Arcane Signet"
	slotNames[39] = "Sol Ring"
	for i := 40; i < 69; i++ {
		slotNames[i] = "Swords to Plowshares"
	}
	for i := 69; i < 99; i++ {
		slotNames[i] = "Propaganda"
	}
	for slot, cardName := range swaps {
		slotNames[slot-1] = cardName
	}

	djCards := make([]deckjson.Card, 99)
	for i, cn := range slotNames {
		c, err := idx.Resolve(cn)
		if err != nil {
			t.Fatalf("resolve slot %d (%s): %v", i+1, cn, err)
		}
		djCards[i] = deckjson.Card{
			Slot:          i + 1,
			Name:          c.Name,
			OracleID:      c.OracleID,
			ColorIdentity: c.ColorIdentity,
		}
	}
	dj := &deckjson.DeckJSON{
		SchemaVersion: deckjson.SchemaVersion,
		Name:          name,
		Commanders: []deckjson.Card{{
			Name:          cmdrCard.Name,
			OracleID:      cmdrCard.OracleID,
			ColorIdentity: cmdrCard.ColorIdentity,
		}},
		Cards:      djCards,
		Unresolved: []string{},
	}
	path := filepath.Join(dir, name+".deck.json")
	if err := dj.WriteFile(path); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	d, err := goldfish.LoadDeck(path, idx, "")
	if err != nil {
		t.Fatalf("LoadDeck %s: %v", path, err)
	}
	return d
}

func TestScreenOutcomes(t *testing.T) {
	idx := loadFixtureIndex(t)
	tmp := t.TempDir()
	base := buildFixtureDeck(t, tmp, "base", idx, nil)

	t.Run("land swapped for plain spell moves", func(t *testing.T) {
		// Swap slot 19 (Island) -> Propaganda (plain).
		pkg := buildFixtureDeck(t, tmp, "pkg-land-cut", idx, map[int]string{19: "Propaganda"})
		res, err := Screen(base, pkg, DefaultScreenGames, DefaultScreenSeed)
		if err != nil {
			t.Fatalf("Screen: %v", err)
		}
		if res.Outcome != OutcomeMoves {
			t.Fatalf("outcome = %q, want %q (visible=%v moved=%v closest=%v)",
				res.Outcome, OutcomeMoves, res.Visible, res.Moved, res.ClosestMisses(3))
		}
		wantVis := []string{"slot 19: Island -> Propaganda (land -> plain)"}
		if !reflect.DeepEqual(res.Visible, wantVis) {
			t.Errorf("Visible = %v, want %v", res.Visible, wantVis)
		}
		if len(res.Moved) == 0 {
			t.Errorf("expected moved metrics, got none")
		}
	})

	t.Run("source swapped for identical source moves nothing", func(t *testing.T) {
		// Thought Vessel and Mind Stone are both {2} artifacts producing {C} without overrides.
		pkg := buildFixtureDeck(t, tmp, "pkg-rock-swap", idx, map[int]string{38: "Mind Stone"})
		res, err := Screen(base, pkg, DefaultScreenGames, DefaultScreenSeed)
		if err != nil {
			t.Fatalf("Screen: %v", err)
		}
		if res.Outcome != OutcomeNothing {
			t.Fatalf("outcome = %q, want %q (visible=%v moved=%v)", res.Outcome, OutcomeNothing, res.Visible, res.Moved)
		}
		wantVis := []string{"slot 38: Thought Vessel -> Mind Stone (source -> source)"}
		if !reflect.DeepEqual(res.Visible, wantVis) {
			t.Errorf("Visible = %v, want %v", res.Visible, wantVis)
		}
		if len(res.Moved) != 0 {
			t.Errorf("Moved = %v, want empty", res.Moved)
		}
		misses := res.ClosestMisses(3)
		if len(misses) != 3 {
			t.Errorf("ClosestMisses(3) len = %d, want 3: %v", len(misses), misses)
		}
	})

	t.Run("plain spell swapped for plain spell of same cost is outside view", func(t *testing.T) {
		// Swords to Plowshares ({W}) -> Path to Exile ({W}): both plain, identical cost.
		pkg := buildFixtureDeck(t, tmp, "pkg-plain-swap", idx, map[int]string{41: "Path to Exile"})
		res, err := Screen(base, pkg, DefaultScreenGames, DefaultScreenSeed)
		if err != nil {
			t.Fatalf("Screen: %v", err)
		}
		if res.Outcome != OutcomeOutside {
			t.Fatalf("outcome = %q, want %q (visible=%v moved=%v)", res.Outcome, OutcomeOutside, res.Visible, res.Moved)
		}
		if len(res.Visible) != 0 {
			t.Errorf("Visible = %v, want empty", res.Visible)
		}
		if len(res.Moved) != 0 {
			t.Errorf("Moved = %v, want empty", res.Moved)
		}
	})
}

func TestScreenDeterminism(t *testing.T) {
	idx := loadFixtureIndex(t)
	tmp := t.TempDir()
	base := buildFixtureDeck(t, tmp, "base", idx, nil)
	pkg := buildFixtureDeck(t, tmp, "pkg", idx, map[int]string{19: "Propaganda"})

	prev := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(prev)
	r1, err := Screen(base, pkg, 2000, DefaultScreenSeed)
	if err != nil {
		t.Fatalf("Screen 1 (GOMAXPROCS=1): %v", err)
	}
	runtime.GOMAXPROCS(4)
	r2, err := Screen(base, pkg, 2000, DefaultScreenSeed)
	if err != nil {
		t.Fatalf("Screen 2 (GOMAXPROCS=4): %v", err)
	}
	if r1.Outcome != r2.Outcome || !reflect.DeepEqual(r1.Visible, r2.Visible) || !reflect.DeepEqual(r1.Moved, r2.Moved) {
		t.Fatalf("Screen results differ:\n1: %+v\n2: %+v", r1, r2)
	}
	b1, err := r1.Report.Marshal()
	if err != nil {
		t.Fatalf("Marshal 1: %v", err)
	}
	b2, err := r2.Report.Marshal()
	if err != nil {
		t.Fatalf("Marshal 2: %v", err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatalf("Screen report JSON is not byte-identical across calls")
	}
}

func TestScreenFloorEdges(t *testing.T) {
	cases := []struct {
		name  string
		ci    [2]float64
		floor float64
		want  bool
	}{
		{"strictly above positive floor", [2]float64{0.015, 0.021}, 0.01, true},
		{"lower bound equals positive floor", [2]float64{0.010, 0.020}, 0.01, true},
		{"straddles positive floor", [2]float64{0.0099, 0.020}, 0.01, false},
		{"upper bound touches positive floor from inside", [2]float64{0.002, 0.010}, 0.01, false},
		{"strictly below negative floor", [2]float64{-0.021, -0.015}, 0.01, true},
		{"upper bound equals negative floor", [2]float64{-0.020, -0.010}, 0.01, true},
		{"straddles negative floor", [2]float64{-0.020, -0.0099}, 0.01, false},
		{"lower bound touches negative floor from inside", [2]float64{-0.010, -0.002}, 0.01, false},
		{"straddles zero and both floors", [2]float64{-0.020, 0.020}, 0.01, false},
		{"zero interval", [2]float64{0, 0}, 0.01, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := metricMoves(tc.ci, tc.floor); got != tc.want {
				t.Errorf("metricMoves(%v, %v) = %v, want %v", tc.ci, tc.floor, got, tc.want)
			}
		})
	}

	// Verify evaluatePaired formatting and unknown-metric error.
	p := &goldfish.Paired{
		Games: 20000,
		Numeric: map[string]goldfish.NumericDiff{
			"lands_main1_t5": {MeanDiff: 0.049, CI95: [2]float64{0.045, 0.053}}, // straddles 0.05 -> no
			"mana_t5":        {MeanDiff: 0.080, CI95: [2]float64{0.050, 0.110}}, // lo == 0.05 -> yes
		},
		Binary: map[string]goldfish.BinaryDiff{
			"commander_by_5": {Diff: 0.018, CI95: [2]float64{0.015, 0.021}},   // yes
			"flood":          {Diff: -0.005, CI95: [2]float64{-0.010, 0.000}}, // touches -0.01 from inside -> no
		},
	}
	moved, err := evaluatePaired(p)
	if err != nil {
		t.Fatalf("evaluatePaired: %v", err)
	}
	wantMoved := []string{
		"commander_by_5 +0.018 [+0.015, +0.021]",
		"mana_t5 +0.080 [+0.050, +0.110]",
	}
	if !reflect.DeepEqual(moved, wantMoved) {
		t.Errorf("moved = %v, want %v", moved, wantMoved)
	}

	// Unknown paired metric must error.
	pBad := &goldfish.Paired{
		Numeric: map[string]goldfish.NumericDiff{
			"brand_new_metric": {MeanDiff: 0.5, CI95: [2]float64{0.4, 0.6}},
		},
		Binary: map[string]goldfish.BinaryDiff{},
	}
	if _, err := evaluatePaired(pBad); err == nil || !strings.Contains(err.Error(), "brand_new_metric") {
		t.Errorf("expected error for unknown metric, got: %v", err)
	}
}

func TestScreenFloorsCoverAllPairedMetrics(t *testing.T) {
	idx := loadFixtureIndex(t)
	tmp := t.TempDir()
	base := buildFixtureDeck(t, tmp, "base", idx, nil)
	pkg := buildFixtureDeck(t, tmp, "pkg", idx, map[int]string{19: "Propaganda"})

	res, err := Screen(base, pkg, 100, DefaultScreenSeed)
	if err != nil {
		t.Fatalf("Screen: %v", err)
	}
	seen := map[string]bool{}
	for name := range res.Report.Paired.Numeric {
		seen[name] = true
		if _, ok := screenFloors[name]; !ok {
			t.Errorf("numeric paired metric %q is missing from screenFloors", name)
		}
	}
	for name := range res.Report.Paired.Binary {
		seen[name] = true
		if _, ok := screenFloors[name]; !ok {
			t.Errorf("binary paired metric %q is missing from screenFloors", name)
		}
	}
	for name := range screenFloors {
		if !seen[name] {
			t.Errorf("screenFloors contains %q which is not in goldfish.Paired", name)
		}
	}
}

func TestVisibleSlotsOnlyInOneDeck(t *testing.T) {
	land := &goldfish.Profile{Slot: 1, Name: "Island", Lands: []*goldfish.Land{{Face: "Island"}}}
	plain := &goldfish.Profile{Slot: 2, Name: "Propaganda"}
	draw := &goldfish.Profile{Slot: 3, Name: "DrawSpell", OnCast: &goldfish.Effect{Draw: 2}}

	base := &goldfish.Deck{Cards: []*goldfish.Profile{land, plain}}
	pkg := &goldfish.Deck{Cards: []*goldfish.Profile{plain, draw}}
	got := visibleSlots(base, pkg)
	want := []string{
		"slot 1: Island -> (none) (land -> none)",
		"slot 3: (none) -> DrawSpell (none -> draw)",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("visibleSlots = %v, want %v", got, want)
	}
}
