package goldfish

import (
	"encoding/json"
	"math"
	"reflect"
	"sort"
	"testing"
)

func deckOf(name string, cards []*Profile) *Deck {
	d := &Deck{Name: name, Path: name + ".deck.json", Identity: W | U,
		Commanders: []*Profile{commander("Kwain", "{1}{W}{U}")}}
	for i, c := range cards {
		cc := *c
		cc.Slot = i + 1
		d.Cards = append(d.Cards, &cc)
	}
	return d
}

func seeded(n int, seed int64, slots int) []Start {
	starts := make([]Start, n)
	for i := range starts {
		starts[i] = SeededStart(seed, i, slots)
	}
	return starts
}

// logChoose returns log(n choose k).
func logChoose(n, k int) float64 {
	a, _ := math.Lgamma(float64(n + 1))
	b, _ := math.Lgamma(float64(k + 1))
	c, _ := math.Lgamma(float64(n - k + 1))
	return a - b - c
}

// hyperAtLeast is P(X >= k) for X ~ Hypergeometric(population, successes, draws).
func hyperAtLeast(population, successes, draws, k int) float64 {
	p := 0.0
	for x := k; x <= draws && x <= successes; x++ {
		if draws-x > population-successes {
			continue
		}
		p += math.Exp(logChoose(successes, x) + logChoose(population-successes, draws-x) - logChoose(population, draws))
	}
	return p
}

// Exit check 1: with sources and draw off and no mulligans, land cards seen by
// own turn N follow the hypergeometric distribution, on the play and on the draw.
func TestKnownAnswerHypergeometric(t *testing.T) {
	const games, lands = 200000, 37
	cards := make([]*Profile, 0, 99)
	for i := 0; i < lands; i++ {
		cards = append(cards, plains())
	}
	for len(cards) < 99 {
		cards = append(cards, spell("Bear", "{1}{W}"))
	}
	d := deckOf("known-answer", cards)
	cfg := Config{Turns: 7, Mulligan: "never", DrawModel: false, Sources: false}
	recs, err := Run([]*Deck{d}, cfg, seeded(games, 20261213, 99), 0)
	if err != nil {
		t.Fatal(err)
	}
	maxZ := 0.0
	for _, onPlay := range []bool{true, false} {
		var group []GameRecord
		for _, r := range recs[0] {
			if r.OnPlay == onPlay {
				group = append(group, r)
			}
		}
		n := float64(len(group))
		for turn := 1; turn <= 7; turn++ {
			drawn := 7 + turn - 1
			if !onPlay {
				drawn++
			}
			for k := 2; k <= 5; k++ {
				want := hyperAtLeast(99, lands, drawn, k)
				got := 0
				for _, r := range group {
					if r.Turns[turn-1].LandCardsSeen >= k {
						got++
					}
				}
				p := float64(got) / n
				se := math.Sqrt(want * (1 - want) / n)
				if se > 0 && math.Abs(p-want)/se > maxZ {
					maxZ = math.Abs(p-want) / se
				}
				if turn == 3 || turn == 5 || turn == 7 {
					t.Logf("on play %-5v turn %d  P(>=%d lands) observed %.4f exact %.4f", onPlay, turn, k, p, want)
				}
				if math.Abs(p-want) > 4*se+1e-12 {
					t.Errorf("on play %v, turn %d, >=%d lands: got %.4f want %.4f (4 SE = %.4f)", onPlay, turn, k, p, want, 4*se)
				}
			}
		}
	}
	t.Logf("largest deviation over 56 cells: %.2f standard errors", maxZ)
}

// Two variants that differ in one slot play identical games whenever that slot
// is never drawn.
func TestPairedOnlyDivergesWhenSlotSeen(t *testing.T) {
	base := make([]*Profile, 0, 99)
	for len(base) < 99 {
		switch len(base) % 5 {
		case 0, 2:
			base = append(base, plains())
		case 1:
			base = append(base, island())
		case 3:
			base = append(base, spell("Bear", "{1}{W}"))
		default:
			base = append(base, spell("Drake", "{3}{U}"))
		}
	}
	variant := append([]*Profile(nil), base...)
	const swapped = 4 // slot 4 is a Bear; the variant makes it a Sol Ring
	variant[swapped-1] = rock("Sol Ring", "{1}", Mana{C, C}, 0)
	a, b := deckOf("a", base), deckOf("b", variant)
	cfg := DefaultConfig()
	cfg.Mulligan = "never"
	starts := seeded(3000, 5, 99)
	recs, err := Run([]*Deck{a, b}, cfg, starts, 0)
	if err != nil {
		t.Fatal(err)
	}
	same, diverged := 0, 0
	for i, s := range starts {
		ra, rb := recs[0][i], recs[1][i]
		ra.Variant, rb.Variant = 0, 0
		drawn := 7 + cfg.Turns - 1
		if !s.deal.OnPlay {
			drawn++
		}
		pos := -1
		for k, slot := range s.deal.Library {
			if slot == swapped {
				pos = k
			}
		}
		if pos >= drawn {
			if !reflect.DeepEqual(ra, rb) {
				t.Fatalf("game %d: slot %d at depth %d never drawn, yet records differ", i, swapped, pos+1)
			}
			same++
		} else if !reflect.DeepEqual(ra, rb) {
			diverged++
		}
	}
	if same == 0 || diverged == 0 {
		t.Errorf("same %d diverged %d: want both", same, diverged)
	}
}

func TestRunIndependentOfWorkers(t *testing.T) {
	cards := make([]*Profile, 0, 99)
	for len(cards) < 99 {
		cards = append(cards, plains(), island(), spell("Bear", "{1}{W}"), rock("Sol Ring", "{1}", Mana{C, C}, 0))
	}
	d := deckOf("j", cards[:99])
	starts := seeded(500, 9, 99)
	one, err := Run([]*Deck{d}, DefaultConfig(), starts, 1)
	if err != nil {
		t.Fatal(err)
	}
	eight, err := Run([]*Deck{d}, DefaultConfig(), starts, 8)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(one, eight) {
		t.Fatal("-j 1 and -j 8 differ")
	}
	info := RunInfo{Games: 500, Seed: 9, Turns: 10, Mulligan: "keep-2-5", DrawModel: true, Sources: true}
	r1, _ := BuildReport([]*Deck{d}, one, info, CardData{})
	r8, _ := BuildReport([]*Deck{d}, eight, info, CardData{})
	b1, _ := r1.Marshal()
	b8, _ := r8.Marshal()
	if string(b1) != string(b8) {
		t.Fatal("reports differ")
	}
}

func keysOf(t *testing.T, v any) []string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// The report carries the fields docs/goldfish-json.md lists.
func TestReportFields(t *testing.T) {
	cards := make([]*Profile, 0, 99)
	for len(cards) < 99 {
		cards = append(cards, plains(), island(), spell("Bear", "{1}{W}"))
	}
	a := deckOf("a", cards[:99])
	b := deckOf("b", append(append([]*Profile(nil), cards[:98]...), plains()))
	starts := seeded(200, 1, 99)
	recs, err := Run([]*Deck{a, b}, DefaultConfig(), starts, 0)
	if err != nil {
		t.Fatal(err)
	}
	rep, _ := BuildReport([]*Deck{a, b}, recs, RunInfo{Turns: 10}, CardData{})
	want := map[string][]string{
		"top":         {"assumptions", "card_data", "paired", "run", "schema_version", "variants"},
		"run":         {"deals", "draw_model", "games", "mulligan", "seed", "sources", "turns"},
		"variant":     {"commander", "deck", "deck_sha256", "flood_rate", "games", "gaps", "land_drops_hit_through", "mana_use_t6", "models", "mulligan_rate", "name", "on_play_share", "overrides", "turns"},
		"turn":        {"colour_screw", "hand_end", "lands", "lands_main1", "mana", "mana_main1", "missed_drop", "spent", "turn"},
		"paired":      {"binary", "games", "numeric", "slots_differing"},
		"binary_diff": {"a_only", "b_only", "ci95", "diff"},
	}
	got := map[string][]string{
		"top":         keysOf(t, rep),
		"run":         keysOf(t, rep.Run),
		"variant":     keysOf(t, rep.Variants[0]),
		"turn":        keysOf(t, rep.Variants[0].Turns[0]),
		"paired":      keysOf(t, rep.Paired),
		"binary_diff": keysOf(t, rep.Paired.Binary["flood"]),
	}
	for k := range want {
		if !reflect.DeepEqual(got[k], want[k]) {
			t.Errorf("%s keys: got %v want %v", k, got[k], want[k])
		}
	}
	var numeric, binary []string
	for k := range rep.Paired.Numeric {
		numeric = append(numeric, k)
	}
	for k := range rep.Paired.Binary {
		binary = append(binary, k)
	}
	sort.Strings(numeric)
	sort.Strings(binary)
	if !reflect.DeepEqual(numeric, []string{"commander_turn", "lands_main1_t3", "lands_main1_t5", "lands_main1_t7", "mana_t5", "missed_drops_through_t4", "spent_through_t6"}) {
		t.Errorf("numeric metrics %v", numeric)
	}
	if !reflect.DeepEqual(binary, []string{"colour_screw_by_t5", "commander_by_5", "flood", "missed_drop_by_t4"}) {
		t.Errorf("binary metrics %v", binary)
	}
	if rep.Paired.SlotsDiffering != 1 {
		t.Errorf("slots differing %d, want 1", rep.Paired.SlotsDiffering)
	}
}

func TestMix(t *testing.T) {
	// sha256("1/goldfish/0"), first 8 bytes big-endian signed, computed outside Go.
	if got := Mix(int64(1), "goldfish", 0); got != 3917739357189616206 {
		t.Fatalf("Mix(1, goldfish, 0) = %d", got)
	}
}
