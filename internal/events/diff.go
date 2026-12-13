package events

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// PairDiff holds the comparison result for a pair of games sharing a seed.
type PairDiff struct {
	Seed          int64  `json:"seed"`
	Identical     bool   `json:"identical"`
	GameStartDiff bool   `json:"game_start_diff,omitempty"`
	DiffIndex     *int   `json:"diff_index,omitempty"` // 0-based line index after game_start
	LineA         int    `json:"line_a,omitempty"`     // 1-based file line number in A
	LineB         int    `json:"line_b,omitempty"`     // 1-based file line number in B
	DiffT         *int   `json:"t,omitempty"`
	DiffK         string `json:"k,omitempty"`
	Slot          string `json:"slot,omitempty"`
	SlotMentionA  *int   `json:"slot_mention_a,omitempty"` // 0-based line index after game_start
	SlotMentionB  *int   `json:"slot_mention_b,omitempty"`
	LibMoveA      *int   `json:"lib_move_a,omitempty"` // 0-based line index after game_start
	LibMoveB      *int   `json:"lib_move_b,omitempty"`
	Pass          bool   `json:"pass"`
}

// DiffResult holds all paired and unpaired game comparison results between two files.
type DiffResult struct {
	Slot      string
	Pairs     []PairDiff
	UnpairedA []int64
	UnpairedB []int64
}

// IdenticalCount returns the number of paired games that are identical.
func (r *DiffResult) IdenticalCount() int {
	n := 0
	for _, p := range r.Pairs {
		if p.Identical {
			n++
		}
	}
	return n
}

// DifferCount returns the number of paired games that differ.
func (r *DiffResult) DifferCount() int {
	return len(r.Pairs) - r.IdenticalCount()
}

// PassCount returns the number of paired games that passed.
func (r *DiffResult) PassCount() int {
	n := 0
	for _, p := range r.Pairs {
		if p.Pass {
			n++
		}
	}
	return n
}

// FailCount returns the number of paired games that failed.
func (r *DiffResult) FailCount() int {
	return len(r.Pairs) - r.PassCount()
}

// UnpairedCount returns the total number of seeds present in only one file.
func (r *DiffResult) UnpairedCount() int {
	return len(r.UnpairedA) + len(r.UnpairedB)
}

// Diff compares two slices of games paired by seed according to the
// "Comparing two games" contract in docs/events-jsonl.md.
// If slot is non-empty (e.g., "1.12"), A-vs-B pass rules apply.
func Diff(a, b []*Game, slot string) (*DiffResult, error) {
	var seatPrefix string
	if slot != "" {
		if !deckCardRefRe.MatchString(slot) {
			return nil, fmt.Errorf("invalid --slot ref %q (expected <seat>.<slot> such as 1.12)", slot)
		}
		seatPrefix = slot[:2] // "<seat>."
	}

	byA, err := indexBySeed(a, "A")
	if err != nil {
		return nil, err
	}
	byB, err := indexBySeed(b, "B")
	if err != nil {
		return nil, err
	}

	var pairedSeeds []int64
	var unpairedA []int64
	var unpairedB []int64

	for seed := range byA {
		if _, ok := byB[seed]; ok {
			pairedSeeds = append(pairedSeeds, seed)
		} else {
			unpairedA = append(unpairedA, seed)
		}
	}
	for seed := range byB {
		if _, ok := byA[seed]; !ok {
			unpairedB = append(unpairedB, seed)
		}
	}

	slices.Sort(pairedSeeds)
	slices.Sort(unpairedA)
	slices.Sort(unpairedB)

	res := &DiffResult{
		Slot:      slot,
		Pairs:     make([]PairDiff, 0, len(pairedSeeds)),
		UnpairedA: unpairedA,
		UnpairedB: unpairedB,
	}

	for _, seed := range pairedSeeds {
		pair := comparePair(byA[seed], byB[seed], slot, seatPrefix)
		res.Pairs = append(res.Pairs, pair)
	}

	return res, nil
}

func indexBySeed(games []*Game, label string) (map[int64]*Game, error) {
	m := make(map[int64]*Game, len(games))
	for _, g := range games {
		if !g.HasSeed {
			return nil, fmt.Errorf("file %s (%s:%d): game missing valid seed", label, g.File, g.StartLine)
		}
		if prev, dup := m[g.Seed]; dup && prev.JobID == g.JobID {
			// A replayed job (killed between events and result): keep the last copy.
			m[g.Seed] = g
			continue
		} else if dup {
			fileName := g.File
			if fileName == "" {
				fileName = label
			}
			return nil, fmt.Errorf("duplicate seed %d in %s (lines %d and %d)", g.Seed, fileName, prev.StartLine, g.StartLine)
		}
		m[g.Seed] = g
	}
	return m, nil
}

func comparePair(ga, gb *Game, slot, seatPrefix string) PairDiff {
	pd := PairDiff{
		Seed: ga.Seed,
		Slot: slot,
	}

	var afterA, afterB []Record
	if len(ga.Records) > 1 {
		afterA = ga.Records[1:]
	}
	if len(gb.Records) > 1 {
		afterB = gb.Records[1:]
	}

	if slot != "" {
		pd.SlotMentionA = findFirstSlotMention(afterA, slot)
		pd.SlotMentionB = findFirstSlotMention(afterB, slot)
		pd.LibMoveA = findFirstLibMove(afterA, seatPrefix)
		pd.LibMoveB = findFirstLibMove(afterB, seatPrefix)
	}

	if !gameStartEqual(ga, gb) {
		pd.Identical = false
		pd.GameStartDiff = true
		pd.LineA = ga.StartLine
		pd.LineB = gb.StartLine
		pd.DiffK = "game_start"
		pd.Pass = false
		return pd
	}

	minLen := len(afterA)
	if len(afterB) < minLen {
		minLen = len(afterB)
	}

	diffIdx := -1
	for i := 0; i < minLen; i++ {
		if !bytes.Equal(afterA[i].Raw, afterB[i].Raw) {
			diffIdx = i
			break
		}
	}
	if diffIdx < 0 && len(afterA) != len(afterB) {
		diffIdx = minLen
	}

	if diffIdx < 0 {
		pd.Identical = true
		pd.Pass = true
		return pd
	}

	pd.Identical = false
	pd.DiffIndex = intPtr(diffIdx)

	if diffIdx < len(afterA) {
		pd.LineA = afterA[diffIdx].Line
		pd.DiffK = afterA[diffIdx].K
		if afterA[diffIdx].HasT {
			pd.DiffT = intPtr(afterA[diffIdx].T)
		}
	}
	if diffIdx < len(afterB) {
		pd.LineB = afterB[diffIdx].Line
		if diffIdx >= len(afterA) {
			pd.DiffK = afterB[diffIdx].K
			if afterB[diffIdx].HasT {
				pd.DiffT = intPtr(afterB[diffIdx].T)
			}
		}
	}

	if slot == "" {
		pd.Pass = false
		return pd
	}

	cutoff := minIntPtr(pd.SlotMentionA, pd.SlotMentionB, pd.LibMoveA, pd.LibMoveB)
	if cutoff == nil {
		pd.Pass = false
		return pd
	}
	pd.Pass = diffIdx >= *cutoff
	return pd
}

// gameStartEqual compares two games' game_start records on seed, first_seat,
// and each seat's library only.
func gameStartEqual(ga, gb *Game) bool {
	if len(ga.Records) == 0 || len(gb.Records) == 0 {
		return false
	}
	fa, fb := ga.Records[0].Fields, gb.Records[0].Fields
	if fa == nil || fb == nil {
		return false
	}
	if ga.Seed != gb.Seed {
		return false
	}
	fsA, okA := asInt(fa["first_seat"])
	fsB, okB := asInt(fb["first_seat"])
	if !okA || !okB || fsA != fsB {
		return false
	}
	libsA, okA := extractLibraries(fa["seats"])
	libsB, okB := extractLibraries(fb["seats"])
	if !okA || !okB || len(libsA) != len(libsB) {
		return false
	}
	for seat, libA := range libsA {
		libB, ok := libsB[seat]
		if !ok || !slices.Equal(libA, libB) {
			return false
		}
	}
	return true
}

func extractLibraries(seatsRaw any) (map[int][]int, bool) {
	arr, ok := seatsRaw.([]any)
	if !ok {
		return nil, false
	}
	out := make(map[int][]int, len(arr))
	for _, item := range arr {
		so, ok := item.(map[string]any)
		if !ok {
			return nil, false
		}
		seat, ok := asInt(so["seat"])
		if !ok {
			return nil, false
		}
		libRaw, ok := so["library"].([]any)
		if !ok {
			return nil, false
		}
		lib := make([]int, len(libRaw))
		for i, elem := range libRaw {
			slot, ok := asInt(elem)
			if !ok {
				return nil, false
			}
			lib[i] = slot
		}
		out[seat] = lib
	}
	return out, true
}

func findFirstSlotMention(recs []Record, ref string) *int {
	for i, rec := range recs {
		if valueMentionsRef(rec.Fields, ref) {
			return intPtr(i)
		}
	}
	return nil
}

func valueMentionsRef(v any, ref string) bool {
	switch val := v.(type) {
	case string:
		return val == ref
	case []any:
		for _, elem := range val {
			if valueMentionsRef(elem, ref) {
				return true
			}
		}
	case map[string]any:
		for _, elem := range val {
			if valueMentionsRef(elem, ref) {
				return true
			}
		}
	}
	return false
}

func findFirstLibMove(recs []Record, seatPrefix string) *int {
	for i, rec := range recs {
		if rec.K != "zone" || rec.Fields == nil {
			continue
		}
		from, ok := rec.Fields["from"].(string)
		if !ok || from != "library" {
			continue
		}
		c, ok := rec.Fields["c"].(string)
		if !ok || !strings.HasPrefix(c, seatPrefix) {
			continue
		}
		return intPtr(i)
	}
	return nil
}

func intPtr(v int) *int {
	return &v
}

func minIntPtr(ptrs ...*int) *int {
	var best *int
	for _, p := range ptrs {
		if p == nil {
			continue
		}
		if best == nil || *p < *best {
			v := *p
			best = &v
		}
	}
	return best
}

// Format renders a human-readable diff report with one line per paired seed,
// any unpaired seeds, and a final summary line.
func (r *DiffResult) Format() string {
	var b strings.Builder
	for _, p := range r.Pairs {
		if p.Identical {
			fmt.Fprintf(&b, "%d identical", p.Seed)
		} else if p.GameStartDiff {
			fmt.Fprintf(&b, "%d differs at game_start (A:%d B:%d)", p.Seed, p.LineA, p.LineB)
		} else {
			tStr := "?"
			if p.DiffT != nil {
				tStr = strconv.Itoa(*p.DiffT)
			}
			fmt.Fprintf(&b, "%d differs at line %d (A:%d B:%d) t=%s k=%s",
				p.Seed, *p.DiffIndex, p.LineA, p.LineB, tStr, p.DiffK)
		}

		if r.Slot != "" {
			fmt.Fprintf(&b, " slot=%s lib_move=%s ",
				formatIdxPair(p.SlotMentionA, p.SlotMentionB),
				formatIdxPair(p.LibMoveA, p.LibMoveB))
			if p.Pass {
				b.WriteString("pass")
			} else {
				b.WriteString("FAIL")
			}
		}
		b.WriteByte('\n')
	}

	if len(r.UnpairedA) > 0 {
		fmt.Fprintf(&b, "unpaired A: %s\n", joinInt64s(r.UnpairedA))
	}
	if len(r.UnpairedB) > 0 {
		fmt.Fprintf(&b, "unpaired B: %s\n", joinInt64s(r.UnpairedB))
	}

	fmt.Fprintf(&b, "pairs %d identical %d differ %d pass %d fail %d unpaired %d\n",
		len(r.Pairs), r.IdenticalCount(), r.DifferCount(), r.PassCount(), r.FailCount(), r.UnpairedCount())
	return b.String()
}

func formatIdxPair(a, b *int) string {
	if a == nil && b == nil {
		return "none"
	}
	sa, sb := "none", "none"
	if a != nil {
		sa = strconv.Itoa(*a)
	}
	if b != nil {
		sb = strconv.Itoa(*b)
	}
	return sa + "/" + sb
}

func joinInt64s(vals []int64) string {
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = strconv.FormatInt(v, 10)
	}
	return strings.Join(parts, ",")
}
