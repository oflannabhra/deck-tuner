package milestone

import (
	"fmt"
	"strings"

	"github.com/oflannabhra/deck-tuner/internal/board"
	"github.com/oflannabhra/deck-tuner/internal/cards"
	"github.com/oflannabhra/deck-tuner/internal/deckjson"
	"github.com/oflannabhra/deck-tuner/internal/gameplan"
)

// target is a set of the seat's card refs, each optionally pinned to a
// face (-1: any face). A type filter ({type: Angel}) matches any permanent
// the seat controls whose face in use has the type word.
type target struct {
	refs     map[string]int // ref -> face, -1 any
	typeWord string
}

func (t target) has(c *board.Card) bool {
	if t.typeWord != "" {
		return c.Is(t.typeWord)
	}
	f, ok := t.refs[c.Ref]
	return ok && (f < 0 || f == c.Face)
}

// resolver turns game-plan names (commander, faces keys, groups, card or
// face names) into one seat's refs. Groups come from the game plan's own
// lists, so a deck.json written before a group existed still resolves.
type resolver struct {
	plan *gameplan.Plan
	seat int
	deck *deckjson.DeckJSON
}

func fold(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// cardRefs resolves one card or face name to refs (every copy) and, for a
// face name of a multi-face card, the face index.
func (rv *resolver) cardRefs(name string) (map[string]int, bool) {
	want := fold(name)
	norm := fold(cards.NormalizeSlashes(name))
	out := map[string]int{}
	match := func(ref string, c *deckjson.Card) {
		if fold(c.Name) == want || fold(c.Name) == norm {
			out[ref] = -1
			return
		}
		for i, f := range c.Faces {
			if fold(f) == want {
				if len(c.Faces) > 1 {
					out[ref] = i
				} else {
					out[ref] = -1
				}
				return
			}
		}
	}
	for i := range rv.deck.Commanders {
		match(fmt.Sprintf("%d.c%d", rv.seat, i+1), &rv.deck.Commanders[i])
	}
	for i := range rv.deck.Cards {
		match(fmt.Sprintf("%d.%d", rv.seat, rv.deck.Cards[i].Slot), &rv.deck.Cards[i])
	}
	return out, len(out) > 0
}

// name resolves one plan name.
func (rv *resolver) name(n string) (map[string]int, error) {
	if n == "commander" {
		out := map[string]int{}
		for i := range rv.deck.Commanders {
			out[fmt.Sprintf("%d.c%d", rv.seat, i+1)] = -1
		}
		return out, nil
	}
	if face, ok := rv.plan.Faces[n]; ok {
		refs, ok := rv.cardRefs(face)
		if !ok {
			return nil, fmt.Errorf("face %s (%s) not in deck", n, face)
		}
		return refs, nil
	}
	if names, ok := rv.plan.Groups[n]; ok {
		out := map[string]int{}
		for _, cn := range names {
			refs, ok := rv.cardRefs(cn)
			if !ok {
				return nil, fmt.Errorf("group %s: card %q not in deck", n, cn)
			}
			for r, f := range refs {
				out[r] = f
			}
		}
		return out, nil
	}
	refs, ok := rv.cardRefs(n)
	if !ok {
		return nil, fmt.Errorf("%q is not commander, a face, a group or a card in the deck", n)
	}
	return refs, nil
}

// names resolves a union of plan names.
func (rv *resolver) names(ns []string) (target, error) {
	t := target{refs: map[string]int{}}
	for _, n := range ns {
		refs, err := rv.name(n)
		if err != nil {
			return t, err
		}
		for r, f := range refs {
			t.refs[r] = f
		}
	}
	return t, nil
}

// isGroupOrCard reports whether n names something the resolver knows.
func (rv *resolver) known(n string) bool {
	_, err := rv.name(n)
	return err == nil
}
