package deckjson

import (
	"fmt"
	"strings"
)

// SlotChange describes a single library slot that changed between two deck.json files.
type SlotChange struct {
	Slot int
	Out  *Card
	In   *Card
}

// DiffResult summarizes commander and slot-level differences between two decks.
type DiffResult struct {
	FromName      string
	ToName        string
	CommandersOut []string
	CommandersIn  []string
	Slots         []SlotChange
}

// Empty reports whether the two decks have identical commanders and identical cards in every slot.
func (r *DiffResult) Empty() bool {
	return len(r.CommandersOut) == 0 && len(r.CommandersIn) == 0 && len(r.Slots) == 0
}

// Diff compares deck a (old) and deck b (new) by commander oracle_ids and by library slot.
func Diff(a, b *DeckJSON) *DiffResult {
	res := &DiffResult{
		FromName: a.Name,
		ToName:   b.Name,
	}

	// Compare commanders by oracle_id multiset.
	aCmdCounts := map[string]int{}
	bCmdCounts := map[string]int{}
	for _, c := range a.Commanders {
		aCmdCounts[cardKey(c)]++
	}
	for _, c := range b.Commanders {
		bCmdCounts[cardKey(c)]++
	}
	remB := copyMap(bCmdCounts)
	for _, c := range a.Commanders {
		k := cardKey(c)
		if remB[k] > 0 {
			remB[k]--
		} else {
			res.CommandersOut = append(res.CommandersOut, c.Name)
		}
	}
	remA := copyMap(aCmdCounts)
	for _, c := range b.Commanders {
		k := cardKey(c)
		if remA[k] > 0 {
			remA[k]--
		} else {
			res.CommandersIn = append(res.CommandersIn, c.Name)
		}
	}

	// Compare library slots 1..maxSlot.
	aBySlot := make(map[int]Card, len(a.Cards))
	bBySlot := make(map[int]Card, len(b.Cards))
	maxSlot := 0
	for _, c := range a.Cards {
		aBySlot[c.Slot] = c
		if c.Slot > maxSlot {
			maxSlot = c.Slot
		}
	}
	for _, c := range b.Cards {
		bBySlot[c.Slot] = c
		if c.Slot > maxSlot {
			maxSlot = c.Slot
		}
	}

	for s := 1; s <= maxSlot; s++ {
		ac, aOK := aBySlot[s]
		bc, bOK := bBySlot[s]
		if !aOK && !bOK {
			continue
		}
		if aOK && bOK && cardKey(ac) == cardKey(bc) {
			continue
		}
		sc := SlotChange{Slot: s}
		if aOK {
			cp := ac
			sc.Out = &cp
		}
		if bOK {
			cp := bc
			sc.In = &cp
		}
		res.Slots = append(res.Slots, sc)
	}

	return res
}

func cardKey(c Card) string {
	if c.OracleID != "" {
		return c.OracleID
	}
	return c.Name
}

func copyMap(m map[string]int) map[string]int {
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// Format renders a human-readable slot-by-slot diff.
func (r *DiffResult) Format() string {
	var b strings.Builder
	fmt.Fprintf(&b, "diff %s -> %s: %d slot(s) changed", r.FromName, r.ToName, len(r.Slots))
	if len(r.CommandersOut) > 0 || len(r.CommandersIn) > 0 {
		fmt.Fprintf(&b, ", commander changed")
	}
	b.WriteByte('\n')

	for _, name := range r.CommandersOut {
		fmt.Fprintf(&b, "commander: - %s\n", name)
	}
	for _, name := range r.CommandersIn {
		fmt.Fprintf(&b, "commander: + %s\n", name)
	}
	for _, sc := range r.Slots {
		switch {
		case sc.Out != nil && sc.In != nil:
			fmt.Fprintf(&b, "slot %2d: - %s  + %s\n", sc.Slot, sc.Out.Name, sc.In.Name)
		case sc.Out != nil:
			fmt.Fprintf(&b, "slot %2d: - %s\n", sc.Slot, sc.Out.Name)
		case sc.In != nil:
			fmt.Fprintf(&b, "slot %2d: + %s\n", sc.Slot, sc.In.Name)
		}
	}
	return b.String()
}
