package plan

import (
	"fmt"
	"math"
	"sort"

	"github.com/oflannabhra/deck-tuner/internal/goldfish"
)

// ScreenOutcome classifies a package against the goldfish screen.
type ScreenOutcome string

const (
	OutcomeMoves   ScreenOutcome = "moves"
	OutcomeNothing ScreenOutcome = "moves nothing"
	OutcomeOutside ScreenOutcome = "outside goldfish's view"
)

// DefaultScreenGames and DefaultScreenSeed are the screen's fixed run shape.
const (
	DefaultScreenGames = 20000
	DefaultScreenSeed  = int64(1)
)

// ScreenResult holds the outcome and details of a goldfish screen.
type ScreenResult struct {
	Outcome ScreenOutcome
	Visible []string // "slot 12: Island -> Counterspell (land -> plain)"
	Moved   []string // "commander_by_5 +0.018 [+0.015, +0.021]"
	Report  *goldfish.Report
}

// screenFloors maps each paired metric in docs/goldfish-json.md to its minimum
// movement floor. A metric moves when its 95% interval lies wholly beyond its
// floor (lower bound >= floor, or upper bound <= -floor).
var screenFloors = map[string]float64{
	"lands_main1_t3":          0.05,
	"lands_main1_t5":          0.05,
	"lands_main1_t7":          0.05,
	"mana_t5":                 0.05,
	"spent_through_t6":        0.25,
	"commander_turn":          0.05,
	"missed_drops_through_t4": 0.02,
	"commander_by_5":          0.01,
	"missed_drop_by_t4":       0.01,
	"colour_screw_by_t5":      0.01,
	"flood":                   0.01,
}

// Screen plays base and pkg solo on the same seeded shuffles and reports
// whether the package moves anything goldfish can see.
func Screen(base, pkg *goldfish.Deck, games int, seed int64) (*ScreenResult, error) {
	if base == nil || pkg == nil {
		return nil, fmt.Errorf("screen requires both baseline and package decks")
	}
	if games < 1 {
		return nil, fmt.Errorf("screen games must be positive, got %d", games)
	}
	if !sameGoldfishCommanders(base, pkg) {
		return nil, fmt.Errorf("decks %s and %s have different commanders", base.Path, pkg.Path)
	}

	visible := visibleSlots(base, pkg)

	cfg := goldfish.DefaultConfig()
	starts := make([]goldfish.Start, games)
	for i := range starts {
		starts[i] = goldfish.SeededStart(seed, i, len(base.Cards))
	}
	records, err := goldfish.Run([]*goldfish.Deck{base, pkg}, cfg, starts, 0)
	if err != nil {
		return nil, err
	}
	info := goldfish.RunInfo{
		Games:     games,
		Seed:      seed,
		Turns:     cfg.Turns,
		Mulligan:  cfg.Mulligan,
		DrawModel: cfg.DrawModel,
		Sources:   cfg.Sources,
	}
	rep, _ := goldfish.BuildReport([]*goldfish.Deck{base, pkg}, records, info, goldfish.CardData{})

	moved, err := evaluatePaired(rep.Paired)
	if err != nil {
		return nil, err
	}

	outcome := OutcomeOutside
	if len(moved) > 0 {
		outcome = OutcomeMoves
	} else if len(visible) > 0 {
		outcome = OutcomeNothing
	}

	return &ScreenResult{
		Outcome: outcome,
		Visible: visible,
		Moved:   moved,
		Report:  rep,
	}, nil
}

// ClosestMisses returns up to limit non-moving paired metrics ordered from
// closest to crossing their floor to farthest.
func (r *ScreenResult) ClosestMisses(limit int) []string {
	if r == nil || r.Report == nil || r.Report.Paired == nil || limit <= 0 {
		return nil
	}
	type miss struct {
		name     string
		val      float64
		ci       [2]float64
		floor    float64
		progress float64
		absRatio float64
	}
	var misses []miss
	add := func(name string, val float64, ci [2]float64) {
		floor, ok := screenFloors[name]
		if !ok || floor <= 0 || metricMoves(ci, floor) {
			return
		}
		prog := math.Max(ci[0], -ci[1]) / floor
		misses = append(misses, miss{
			name:     name,
			val:      val,
			ci:       ci,
			floor:    floor,
			progress: prog,
			absRatio: math.Abs(val) / floor,
		})
	}
	for name, d := range r.Report.Paired.Numeric {
		add(name, d.MeanDiff, d.CI95)
	}
	for name, d := range r.Report.Paired.Binary {
		add(name, d.Diff, d.CI95)
	}
	sort.Slice(misses, func(i, j int) bool {
		if misses[i].progress != misses[j].progress {
			return misses[i].progress > misses[j].progress
		}
		if misses[i].absRatio != misses[j].absRatio {
			return misses[i].absRatio > misses[j].absRatio
		}
		return misses[i].name < misses[j].name
	})
	if len(misses) > limit {
		misses = misses[:limit]
	}
	out := make([]string, len(misses))
	for i, m := range misses {
		out[i] = fmt.Sprintf("%s %+.3f [%+.3f, %+.3f] (floor %.2f)", m.name, m.val, m.ci[0], m.ci[1], m.floor)
	}
	return out
}

func sameGoldfishCommanders(a, b *goldfish.Deck) bool {
	if len(a.Commanders) != len(b.Commanders) {
		return false
	}
	for i := range a.Commanders {
		if a.Commanders[i].Name != b.Commanders[i].Name {
			return false
		}
	}
	return true
}

func isVisibleKind(kind string) bool {
	switch kind {
	case "land", "source", "ramp", "draw":
		return true
	}
	return false
}

func visibleSlots(base, pkg *goldfish.Deck) []string {
	baseBySlot := make(map[int]*goldfish.Profile, len(base.Cards))
	pkgBySlot := make(map[int]*goldfish.Profile, len(pkg.Cards))
	slotSet := make(map[int]struct{}, len(base.Cards)+len(pkg.Cards))
	for _, p := range base.Cards {
		baseBySlot[p.Slot] = p
		slotSet[p.Slot] = struct{}{}
	}
	for _, p := range pkg.Cards {
		pkgBySlot[p.Slot] = p
		slotSet[p.Slot] = struct{}{}
	}
	slots := make([]int, 0, len(slotSet))
	for s := range slotSet {
		slots = append(slots, s)
	}
	sort.Ints(slots)

	var out []string
	for _, s := range slots {
		bc, inBase := baseBySlot[s]
		pc, inPkg := pkgBySlot[s]
		if inBase && inPkg && bc.Name == pc.Name {
			continue
		}
		baseVis := inBase && isVisibleKind(bc.Kind())
		pkgVis := inPkg && isVisibleKind(pc.Kind())
		if !baseVis && !pkgVis {
			continue
		}
		switch {
		case inBase && inPkg:
			out = append(out, fmt.Sprintf("slot %d: %s -> %s (%s -> %s)", s, bc.Name, pc.Name, bc.Kind(), pc.Kind()))
		case inBase:
			out = append(out, fmt.Sprintf("slot %d: %s -> (none) (%s -> none)", s, bc.Name, bc.Kind()))
		default:
			out = append(out, fmt.Sprintf("slot %d: (none) -> %s (none -> %s)", s, pc.Name, pc.Kind()))
		}
	}
	return out
}

func metricMoves(ci [2]float64, floor float64) bool {
	return ci[0] >= floor || ci[1] <= -floor
}

func evaluatePaired(p *goldfish.Paired) ([]string, error) {
	if p == nil {
		return nil, fmt.Errorf("missing paired goldfish report")
	}
	type entry struct {
		name string
		val  float64
		ci   [2]float64
	}
	entries := make([]entry, 0, len(p.Numeric)+len(p.Binary))
	for name, d := range p.Numeric {
		entries = append(entries, entry{name: name, val: d.MeanDiff, ci: d.CI95})
	}
	for name, d := range p.Binary {
		entries = append(entries, entry{name: name, val: d.Diff, ci: d.CI95})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })

	var moved []string
	for _, e := range entries {
		floor, ok := screenFloors[e.name]
		if !ok {
			return nil, fmt.Errorf("paired metric %q has no screen floor", e.name)
		}
		if metricMoves(e.ci, floor) {
			moved = append(moved, fmt.Sprintf("%s %+.3f [%+.3f, %+.3f]", e.name, e.val, e.ci[0], e.ci[1]))
		}
	}
	return moved, nil
}
