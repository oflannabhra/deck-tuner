package goldfish

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"go.yaml.in/yaml/v3"
)

// Overrides is a decks/goldfish/<deck>.yaml file (docs/goldfish-overrides.md).
type Overrides struct {
	Path  string
	Deck  string
	Cards map[string]*CardOverride
}

// CardOverride is one card's entry. Nil fields were not given.
type CardOverride struct {
	Land      *landYAML       `yaml:"land"`
	Source    *sourceYAML     `yaml:"source"`
	OnCast    *effectYAML     `yaml:"on_cast"`
	EachTurn  *effectYAML     `yaml:"each_turn"`
	Activate  *activationYAML `yaml:"activate"`
	NoMaxHand *bool           `yaml:"no_max_hand"`
	ExtraLand *int            `yaml:"extra_land_drops"`
	Assume    *bool           `yaml:"assume"`
	None      *string         `yaml:"none"`
	Note      *string         `yaml:"note"`
}

type landYAML struct {
	Produces *string     `yaml:"produces"`
	Enters   yaml.Node   `yaml:"enters"`
	Types    []string    `yaml:"types"`
	Bounce   *bool       `yaml:"bounce"`
	Fetch    []fetchYAML `yaml:"fetch"`
	Cost     *int        `yaml:"cost"`
}

type sourceYAML struct {
	Produces     string `yaml:"produces"`
	Cost         int    `yaml:"cost"`
	Sick         bool   `yaml:"sick"`
	Sacrifice    bool   `yaml:"sacrifice"`
	EntersTapped bool   `yaml:"enters_tapped"`
}

type effectYAML struct {
	Fetch      []fetchYAML `yaml:"fetch"`
	Draw       int         `yaml:"draw"`
	UntapLands int         `yaml:"untap_lands"`
	Treasures  int         `yaml:"treasures"`
}

type activationYAML struct {
	Cost       int  `yaml:"cost"`
	Sacrifice  bool `yaml:"sacrifice"`
	effectYAML `yaml:",inline"`
}

type fetchYAML struct {
	Basic bool     `yaml:"basic"`
	Types []string `yaml:"types"`
	Count int      `yaml:"count"`
	To    string   `yaml:"to"`
}

type overridesFile struct {
	SchemaVersion int                      `yaml:"schema_version"`
	Deck          string                   `yaml:"deck"`
	Cards         map[string]*CardOverride `yaml:"cards"`
}

// LoadOverrides reads dir/<deck>.yaml. A missing file returns (nil, nil).
func LoadOverrides(dir, deck string) (*Overrides, error) {
	path := filepath.Join(dir, deck+".yaml")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseOverrides(path, data)
}

// ParseOverrides decodes and checks an overrides file.
func ParseOverrides(path string, data []byte) (*Overrides, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var f overridesFile
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if f.SchemaVersion != 1 {
		return nil, fmt.Errorf("%s: schema_version %d, want 1", path, f.SchemaVersion)
	}
	if f.Deck == "" {
		return nil, fmt.Errorf("%s: deck is required", path)
	}
	o := &Overrides{Path: path, Deck: f.Deck, Cards: f.Cards}
	if o.Cards == nil {
		o.Cards = map[string]*CardOverride{}
	}
	// Check every entry now, so errors name the file even for cards never applied.
	names := make([]string, 0, len(o.Cards))
	for n := range o.Cards {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if o.Cards[n] == nil {
			return nil, fmt.Errorf("%s: %s: empty entry", path, n)
		}
		probe := &Profile{Name: n, Lands: []*Land{{Face: n, Produces: Mana{C}}}}
		if err := o.Cards[n].apply(probe, C); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", path, n, err)
		}
	}
	return o, nil
}

// Apply merges the card's entry, if any, over an inferred profile.
func (o *Overrides) Apply(p *Profile, identity Colours) (bool, error) {
	if o == nil {
		return false, nil
	}
	co, ok := o.Cards[p.Name]
	if !ok {
		return false, nil
	}
	if err := co.apply(p, identity); err != nil {
		return false, fmt.Errorf("%s: %s: %w", o.Path, p.Name, err)
	}
	return true, nil
}

func (co *CardOverride) apply(p *Profile, identity Colours) error {
	if co.None != nil {
		if *co.None == "" {
			return errors.New("none needs a reason")
		}
		p.Lands, p.Source, p.OnCast, p.EachTurn, p.Activate = nil, nil, nil, nil, nil
		p.NoMaxHand, p.Assume, p.ExtraLandDrops = false, false, 0
		p.Plain = *co.None
		p.From = "override"
		return nil
	}
	if co.Land != nil {
		if len(p.Lands) == 0 {
			p.Lands = []*Land{{Face: p.Name}}
		}
		for _, l := range p.Lands {
			if err := co.Land.merge(l, identity); err != nil {
				return fmt.Errorf("land: %w", err)
			}
		}
	}
	if co.Source != nil {
		m, err := ParseMana(co.Source.Produces)
		if err != nil {
			return fmt.Errorf("source: %w", err)
		}
		p.Source = &Source{
			Produces:     m.resolve(identity),
			Cost:         co.Source.Cost,
			Sick:         co.Source.Sick,
			Sacrifice:    co.Source.Sacrifice,
			EntersTapped: co.Source.EntersTapped,
		}
	}
	var err error
	if co.OnCast != nil {
		if p.OnCast, err = co.OnCast.effect(); err != nil {
			return fmt.Errorf("on_cast: %w", err)
		}
	}
	if co.EachTurn != nil {
		if p.EachTurn, err = co.EachTurn.effect(); err != nil {
			return fmt.Errorf("each_turn: %w", err)
		}
	}
	if co.Activate != nil {
		e, err := co.Activate.effectYAML.effect()
		if err != nil {
			return fmt.Errorf("activate: %w", err)
		}
		p.Activate = &Activation{Cost: co.Activate.Cost, Sacrifice: co.Activate.Sacrifice, Effect: *e}
	}
	if co.NoMaxHand != nil {
		p.NoMaxHand = *co.NoMaxHand
	}
	if co.Assume != nil {
		p.Assume = *co.Assume
	}
	if co.Note != nil {
		if *co.Note == "" {
			return errors.New("note needs a reason")
		}
		p.Note = *co.Note
	}
	if co.ExtraLand != nil {
		p.ExtraLandDrops = *co.ExtraLand
	}
	p.From = "override"
	return nil
}

func (ly *landYAML) merge(l *Land, identity Colours) error {
	if ly.Produces != nil {
		m, err := ParseMana(*ly.Produces)
		if err != nil {
			return err
		}
		l.Produces = m.resolve(identity)
	}
	if ly.Enters.Kind != 0 {
		e, err := parseEnters(&ly.Enters)
		if err != nil {
			return err
		}
		l.Enters = e
	}
	if ly.Types != nil {
		t, err := parseLandTypes(ly.Types)
		if err != nil {
			return err
		}
		l.Types = t
	}
	if ly.Bounce != nil {
		l.Bounce = *ly.Bounce
	}
	if ly.Fetch != nil {
		fs, err := parseFetches(ly.Fetch)
		if err != nil {
			return err
		}
		l.Fetch = fs
	}
	if ly.Cost != nil {
		l.Cost = *ly.Cost
	}
	if l.Produces == nil && len(l.Fetch) == 0 {
		return errors.New("a land needs produces or fetch")
	}
	return nil
}

func parseEnters(n *yaml.Node) (Enters, error) {
	if n.Kind == yaml.ScalarNode {
		switch n.Value {
		case "untapped":
			return Enters{Kind: EntersUntapped}, nil
		case "tapped":
			return Enters{Kind: EntersTapped}, nil
		}
		return Enters{}, fmt.Errorf("enters %q: want untapped, tapped or a condition map", n.Value)
	}
	var m map[string]yaml.Node
	if err := n.Decode(&m); err != nil {
		return Enters{}, fmt.Errorf("enters: %w", err)
	}
	if len(m) != 1 {
		return Enters{}, errors.New("enters: give exactly one condition")
	}
	for k, v := range m {
		switch k {
		case "untapped_if_types", "untapped_if_reveal":
			var names []string
			if err := v.Decode(&names); err != nil {
				return Enters{}, fmt.Errorf("enters %s: %w", k, err)
			}
			t, err := parseLandTypes(names)
			if err != nil {
				return Enters{}, err
			}
			kind := IfTypes
			if k == "untapped_if_reveal" {
				kind = IfReveal
			}
			return Enters{Kind: kind, Types: t}, nil
		case "untapped_if_lands_at_most", "untapped_if_lands_at_least", "untapped_if_basic_lands_at_least":
			var n int
			if err := v.Decode(&n); err != nil {
				return Enters{}, fmt.Errorf("enters %s: %w", k, err)
			}
			kind := map[string]EntersKind{
				"untapped_if_lands_at_most":        IfLandsAtMost,
				"untapped_if_lands_at_least":       IfLandsAtLeast,
				"untapped_if_basic_lands_at_least": IfBasicLandsAtLeast,
			}[k]
			return Enters{Kind: kind, N: n}, nil
		case "untapped_if_legendary_creature":
			return Enters{Kind: IfLegendaryCreature}, nil
		}
		return Enters{}, fmt.Errorf("enters: unknown condition %q", k)
	}
	panic("unreachable")
}

func parseLandTypes(names []string) (LandTypes, error) {
	var t LandTypes
	for _, n := range names {
		lt, ok := landTypeOf(n)
		if !ok {
			return 0, fmt.Errorf("unknown basic land type %q", n)
		}
		t |= lt
	}
	return t, nil
}

func parseFetches(fs []fetchYAML) ([]Fetch, error) {
	out := make([]Fetch, 0, len(fs))
	for _, f := range fs {
		t, err := parseLandTypes(f.Types)
		if err != nil {
			return nil, err
		}
		count := f.Count
		if count == 0 {
			count = 1
		}
		var to Dest
		switch f.To {
		case "battlefield":
			to = ToBattlefield
		case "battlefield_tapped":
			to = ToBattlefieldTapped
		case "hand":
			to = ToHand
		default:
			return nil, fmt.Errorf("fetch to %q: want battlefield, battlefield_tapped or hand", f.To)
		}
		out = append(out, Fetch{Basic: f.Basic, Types: t, Count: count, To: to})
	}
	return out, nil
}

func (ey *effectYAML) effect() (*Effect, error) {
	fs, err := parseFetches(ey.Fetch)
	if err != nil {
		return nil, err
	}
	e := &Effect{Fetch: fs, Draw: ey.Draw, UntapLands: ey.UntapLands, Treasures: ey.Treasures}
	if len(e.Fetch) == 0 && e.Draw == 0 && e.UntapLands == 0 && e.Treasures == 0 {
		return nil, errors.New("empty effect")
	}
	return e, nil
}
