package goldfish

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/oflannabhra/deck-tuner/internal/cards"
	"github.com/oflannabhra/deck-tuner/internal/deckjson"
)

// Deck is a deck.json with a profile for every card.
type Deck struct {
	Path       string
	Name       string
	SHA256     string
	Identity   Colours
	Commanders []*Profile
	Cards      []*Profile // index i holds slot i+1
	Overrides  *Overrides
	Gaps       []string
}

// CardLookup resolves deck.json names to Scryfall records.
type CardLookup interface {
	Resolve(name string) (*cards.Card, error)
}

// LoadDeck reads a deck.json and builds its profiles. overridesDir may be "".
func LoadDeck(path string, lookup CardLookup, overridesDir string) (*Deck, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dj, err := deckjson.LoadFile(path)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	var ov *Overrides
	if overridesDir != "" {
		if ov, err = LoadOverrides(overridesDir, dj.Name); err != nil {
			return nil, err
		}
	}
	d, err := BuildDeck(dj, lookup, ov)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	d.Path = path
	d.SHA256 = hex.EncodeToString(sum[:])
	return d, nil
}

// BuildDeck builds profiles for a parsed deck.json.
func BuildDeck(dj *deckjson.DeckJSON, lookup CardLookup, ov *Overrides) (*Deck, error) {
	if ov != nil && ov.Deck != dj.Name {
		return nil, fmt.Errorf("overrides %s are for deck %q, not %q", ov.Path, ov.Deck, dj.Name)
	}
	var identityLetters []string
	for _, c := range dj.Commanders {
		identityLetters = append(identityLetters, c.ColorIdentity...)
	}
	d := &Deck{Name: dj.Name, Identity: IdentityColours(identityLetters), Overrides: ov}

	names := map[string]bool{}
	build := func(c deckjson.Card, commander bool) (*Profile, error) {
		names[c.Name] = true
		sc, err := lookup.Resolve(c.Name)
		if err != nil {
			return nil, fmt.Errorf("card %q: %w", c.Name, err)
		}
		p := Infer(sc, c.Slot, commander, c.Roles, d.Identity)
		overridden, err := ov.Apply(p, d.Identity)
		if err != nil {
			return nil, err
		}
		if overridden {
			co := ov.Cards[p.Name]
			p.Gaps = keepGaps(p.Gaps, co)
		}
		p.Gaps = append(p.Gaps, roleGaps(p)...)
		return p, nil
	}
	for _, c := range dj.Commanders {
		p, err := build(c, true)
		if err != nil {
			return nil, err
		}
		if p.Spell == nil {
			return nil, fmt.Errorf("commander %q has no castable face", c.Name)
		}
		d.Commanders = append(d.Commanders, p)
	}
	for i, c := range dj.Cards {
		if c.Slot != i+1 {
			return nil, fmt.Errorf("card %q: slot %d at position %d (want slots 1..N in order)", c.Name, c.Slot, i+1)
		}
		p, err := build(c, false)
		if err != nil {
			return nil, err
		}
		d.Cards = append(d.Cards, p)
	}
	if ov != nil {
		var unknown []string
		for n := range ov.Cards {
			if !names[n] {
				unknown = append(unknown, n)
			}
		}
		if len(unknown) > 0 {
			sort.Strings(unknown)
			return nil, fmt.Errorf("overrides %s name cards not in the deck: %s", ov.Path, strings.Join(unknown, "; "))
		}
	}
	seen := map[string]bool{}
	for _, p := range append(slices.Clone(d.Commanders), d.Cards...) {
		for _, g := range p.Gaps {
			line := p.Name + ": " + g
			if !seen[line] {
				seen[line] = true
				d.Gaps = append(d.Gaps, line)
			}
		}
	}
	return d, nil
}

// keepGaps drops inference gaps an override answers.
func keepGaps(gaps []string, co *CardOverride) []string {
	if co.None != nil {
		return nil
	}
	var out []string
	for _, g := range gaps {
		if co.Land != nil && (strings.HasPrefix(g, "enters:") || strings.HasPrefix(g, "land:")) {
			continue
		}
		out = append(out, g)
	}
	return out
}

func roleGaps(p *Profile) []string {
	if p.Plain != "" || p.Note != "" {
		return nil
	}
	var gaps []string
	kind := p.Kind()
	if hasRole(p.Roles, "ramp") && kind != "source" && kind != "ramp" && !p.IsLand() {
		gaps = append(gaps, "ramp: no mana model")
	}
	if (hasRole(p.Roles, "land") || hasRole(p.Roles, "utility_land")) && !p.IsLand() {
		gaps = append(gaps, "land: no land model")
	}
	if hasRole(p.Roles, "draw") && !p.OnCast.draws() && !p.EachTurn.draws() && (p.Activate == nil || !p.Activate.Effect.draws()) {
		gaps = append(gaps, "draw: no draw effect")
	}
	return gaps
}
