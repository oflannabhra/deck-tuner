package goldfish

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/oflannabhra/deck-tuner/internal/cards"
)

// LandTypes is a set of basic land types.
type LandTypes uint8

const (
	Plains LandTypes = 1 << iota
	Island
	Swamp
	Mountain
	Forest
)

var landTypeNames = []struct {
	t LandTypes
	s string
}{{Plains, "Plains"}, {Island, "Island"}, {Swamp, "Swamp"}, {Mountain, "Mountain"}, {Forest, "Forest"}}

func landTypeOf(s string) (LandTypes, bool) {
	for _, lt := range landTypeNames {
		if strings.EqualFold(lt.s, s) {
			return lt.t, true
		}
	}
	return 0, false
}

func (t LandTypes) String() string {
	var parts []string
	for _, lt := range landTypeNames {
		if t&lt.t != 0 {
			parts = append(parts, lt.s)
		}
	}
	return strings.Join(parts, "/")
}

// EntersKind says when a land (or source) enters untapped.
type EntersKind int

const (
	EntersUntapped EntersKind = iota
	EntersTapped
	IfTypes             // you control a land with one of Types
	IfLandsAtMost       // you control at most N other lands
	IfLandsAtLeast      // you control at least N other lands
	IfBasicLandsAtLeast // you control at least N basic lands
	IfReveal            // a land card with one of Types is in hand
	IfLegendaryCreature // a commander that is a creature is on the battlefield
)

// Enters is a land's enters-tapped rule.
type Enters struct {
	Kind  EntersKind
	Types LandTypes
	N     int
}

func (e Enters) String() string {
	switch e.Kind {
	case EntersUntapped:
		return "untapped"
	case EntersTapped:
		return "tapped"
	case IfTypes:
		return "untapped if " + e.Types.String()
	case IfLandsAtMost:
		return fmt.Sprintf("untapped if <=%d other lands", e.N)
	case IfLandsAtLeast:
		return fmt.Sprintf("untapped if >=%d other lands", e.N)
	case IfBasicLandsAtLeast:
		return fmt.Sprintf("untapped if >=%d basics", e.N)
	case IfReveal:
		return "untapped if reveal " + e.Types.String()
	case IfLegendaryCreature:
		return "untapped if legendary creature"
	}
	return "?"
}

// Dest is where a fetched card goes.
type Dest int

const (
	ToBattlefield Dest = iota
	ToBattlefieldTapped
	ToHand
)

func (d Dest) String() string {
	return [...]string{"battlefield", "battlefield_tapped", "hand"}[d]
}

// Fetch is one search of the library.
type Fetch struct {
	Basic bool
	Types LandTypes // 0: any type
	Count int
	To    Dest
}

func (f Fetch) String() string {
	what := "land"
	if f.Basic {
		what = "basic"
	}
	if f.Types != 0 {
		what += " " + f.Types.String()
	}
	return fmt.Sprintf("%dx %s -> %s", f.Count, what, f.To)
}

// Land is one land face.
type Land struct {
	Face     string
	Produces Mana // nil for a fetch land
	Cost     int  // generic mana to tap it (filter lands)
	Enters   Enters
	Types    LandTypes
	Basic    bool
	Bounce   bool
	Fetch    []Fetch
}

func (l *Land) String() string {
	s := l.Produces.String()
	if l.Cost > 0 {
		s = fmt.Sprintf("{%d}->%s", l.Cost, s)
	}
	if len(l.Fetch) > 0 {
		parts := make([]string, len(l.Fetch))
		for i, f := range l.Fetch {
			parts[i] = f.String()
		}
		s = "fetch " + strings.Join(parts, ", ")
	}
	s += ", " + l.Enters.String()
	if l.Bounce {
		s += ", bounce"
	}
	if l.Types != 0 {
		s += ", types " + l.Types.String()
	}
	return s
}

// Source is a non-land permanent that makes mana.
type Source struct {
	Produces     Mana
	Cost         int
	Sick         bool
	Sacrifice    bool
	EntersTapped bool
}

func (s *Source) String() string {
	out := s.Produces.String()
	if s.Cost > 0 {
		out = fmt.Sprintf("{%d}->%s", s.Cost, out)
	}
	if s.Sick {
		out += ", sick"
	}
	if s.Sacrifice {
		out += ", one use"
	}
	if s.EntersTapped {
		out += ", enters tapped"
	}
	return out
}

// Effect is what a card does when cast, each upkeep, or when activated.
type Effect struct {
	Fetch      []Fetch
	Draw       int
	UntapLands int
	Treasures  int
}

func (e *Effect) ramps() bool {
	return e != nil && (len(e.Fetch) > 0 || e.UntapLands > 0 || e.Treasures > 0)
}

func (e *Effect) draws() bool { return e != nil && e.Draw > 0 }

func (e *Effect) String() string {
	var parts []string
	for _, f := range e.Fetch {
		parts = append(parts, "fetch "+f.String())
	}
	if e.Draw > 0 {
		parts = append(parts, fmt.Sprintf("draw %d", e.Draw))
	}
	if e.UntapLands > 0 {
		parts = append(parts, fmt.Sprintf("untap %d lands", e.UntapLands))
	}
	if e.Treasures > 0 {
		parts = append(parts, fmt.Sprintf("%d treasures", e.Treasures))
	}
	return strings.Join(parts, ", ")
}

// Activation is an ability used with leftover mana at the end of the turn.
type Activation struct {
	Cost      int
	Sacrifice bool
	Effect
}

// Spell is a card's castable face.
type Spell struct {
	Face      string
	Cost      Cost
	Permanent bool
	Creature  bool
	Legendary bool
}

// Profile is everything the simulator knows about one card.
type Profile struct {
	Name      string
	Slot      int // 0 for a commander
	Commander bool
	Roles     []string

	Spell          *Spell
	Lands          []*Land // one per land face; two for a pathway
	Source         *Source
	OnCast         *Effect
	EachTurn       *Effect
	Activate       *Activation
	NoMaxHand      bool
	ExtraLandDrops int
	Assume         bool
	Plain          string // reason given with `none`
	Note           string // reason given with `note`

	From string // inferred, override, plain
	Gaps []string
}

// IsLand reports whether the card can be played as a land.
func (p *Profile) IsLand() bool { return len(p.Lands) > 0 }

// Kind names the first of land, source, ramp, draw that applies, else plain.
func (p *Profile) Kind() string {
	switch {
	case p.IsLand():
		return "land"
	case p.Source != nil:
		return "source"
	case p.OnCast.ramps() || p.EachTurn.ramps() || (p.Activate != nil && p.Activate.Effect.ramps()) || p.ExtraLandDrops > 0:
		return "ramp"
	case p.OnCast.draws() || p.EachTurn.draws() || (p.Activate != nil && p.Activate.Effect.draws()):
		return "draw"
	}
	return "plain"
}

// Detail is a one-line description for `goldfish cards` and the report.
func (p *Profile) Detail() string {
	var parts []string
	if p.Spell != nil {
		parts = append(parts, "cost "+p.Spell.Cost.String())
	}
	for _, l := range p.Lands {
		name := "land"
		if len(p.Lands) > 1 || p.Spell != nil {
			name = "land " + l.Face
		}
		parts = append(parts, name+" "+l.String())
	}
	if p.Source != nil {
		parts = append(parts, "source "+p.Source.String())
	}
	if p.OnCast != nil {
		parts = append(parts, "on cast: "+p.OnCast.String())
	}
	if p.EachTurn != nil {
		parts = append(parts, "each turn: "+p.EachTurn.String())
	}
	if p.Activate != nil {
		a := fmt.Sprintf("activate {%d}", p.Activate.Cost)
		if p.Activate.Sacrifice {
			a += " sac"
		}
		parts = append(parts, a+": "+p.Activate.Effect.String())
	}
	if p.NoMaxHand {
		parts = append(parts, "no max hand")
	}
	if p.ExtraLandDrops > 0 {
		parts = append(parts, fmt.Sprintf("+%d land drops", p.ExtraLandDrops))
	}
	if p.Assume {
		parts = append(parts, "assume")
	}
	if p.Plain != "" {
		parts = append(parts, "none: "+p.Plain)
	}
	if p.Note != "" {
		parts = append(parts, "note: "+p.Note)
	}
	return strings.Join(parts, "; ")
}

func hasRole(roles []string, r string) bool { return slices.Contains(roles, r) }

// face is one face of a card as inference sees it.
type face struct {
	name, typeLine, manaCost, oracle string
}

func facesOf(c *cards.Card) []face {
	if len(c.FaceDetails) == 0 {
		return []face{{c.Name, c.TypeLine, c.ManaCost, c.OracleText}}
	}
	var out []face
	for _, f := range c.FaceDetails {
		out = append(out, face{f.Name, f.TypeLine, f.ManaCost, f.OracleText})
	}
	switch c.Layout {
	case "modal_dfc":
		return out // every face can be played
	default:
		// transform, adventure, split, flip: the front face is what is cast or played.
		if out[0].manaCost == "" {
			out[0].manaCost = c.ManaCost
		}
		return out[:1:1]
	}
}

func typeWords(typeLine string) (super, sub []string) {
	main, rest, _ := strings.Cut(typeLine, "—")
	return strings.Fields(main), strings.Fields(rest)
}

// Infer builds a card's profile from its Scryfall record. identity resolves {*}.
func Infer(c *cards.Card, slot int, commander bool, roles []string, identity Colours) *Profile {
	p := &Profile{Name: c.Name, Slot: slot, Commander: commander, Roles: roles, From: "plain"}
	for _, f := range facesOf(c) {
		super, sub := typeWords(f.typeLine)
		if slices.Contains(super, "Land") {
			l, gaps := inferLand(f, super, sub, c.ProducedMana)
			p.Lands = append(p.Lands, l)
			p.Gaps = append(p.Gaps, gaps...)
			continue
		}
		if p.Spell != nil {
			continue
		}
		cost, err := ParseCost(f.manaCost)
		if err != nil {
			p.Gaps = append(p.Gaps, "cost: "+err.Error())
		}
		permanent := slices.ContainsFunc(super, func(w string) bool {
			return w == "Artifact" || w == "Creature" || w == "Enchantment" || w == "Planeswalker" || w == "Battle"
		})
		p.Spell = &Spell{
			Face:      f.name,
			Cost:      cost,
			Permanent: permanent,
			Creature:  slices.Contains(super, "Creature"),
			Legendary: slices.Contains(super, "Legendary"),
		}
		if permanent {
			if m, cost, ok := sourceMana(f.oracle); ok {
				p.Source = &Source{Produces: m, Cost: cost, Sick: p.Spell.Creature}
			}
		}
	}
	if p.IsLand() || p.Source != nil {
		p.From = "inferred"
	}
	p.resolve(identity)
	return p
}

func (p *Profile) resolve(identity Colours) {
	for _, l := range p.Lands {
		l.Produces = l.Produces.resolve(identity)
	}
	if p.Source != nil {
		p.Source.Produces = p.Source.Produces.resolve(identity)
	}
}

var (
	reTypesCond    = regexp.MustCompile(`enters tapped unless you control an? (\w+) or an? (\w+)\b`)
	reFewerLands   = regexp.MustCompile(`enters tapped unless you control (two|three) or fewer other lands`)
	reMoreLands    = regexp.MustCompile(`enters tapped unless you control (two|three) or more other lands`)
	reMoreBasics   = regexp.MustCompile(`enters tapped unless you control (two|three) or more basic lands`)
	reOpponents    = regexp.MustCompile(`enters tapped unless you have two or more opponents`)
	reLegendary    = regexp.MustCompile(`enters tapped unless you control a legendary creature`)
	rePayLife      = regexp.MustCompile(`you may pay \d+ life\. if you don't, it enters tapped`)
	reReveal       = regexp.MustCompile(`you may reveal an? (\w+) or (\w+) card from your hand\. if you don't, this land enters tapped`)
	reUnless       = regexp.MustCompile(`enters tapped unless`)
	reTapped       = regexp.MustCompile(`enters tapped\.`)
	reFetch        = regexp.MustCompile(`sacrifice this land: search your library for an? (basic land|(\w+) or (\w+)) card, put it onto the battlefield( tapped)?`)
	reBounce       = regexp.MustCompile(`when this land enters, return a land you control to its owner's hand`)
	reAddAbility   = regexp.MustCompile(`^(.*?): add (.+?)\.(.*)$`)
	reManaSymbols  = regexp.MustCompile(`^(\{[wubrgc]\})+$`)
	reManaChoice   = regexp.MustCompile(`^\{([wubrgc])\}(?:, \{([wubrgc])\})*,? or \{([wubrgc])\}$`)
	reAnyColour    = regexp.MustCompile(`^(one|two|three|four) mana (?:of any (?:one )?colou?r|in any combination of colou?rs)`)
	reChosenColour = regexp.MustCompile(`^\{([wubrgc])\} or one mana of the chosen colou?r$`)
	reOneChosen    = regexp.MustCompile(`^one mana of the chosen colou?r$`)
	reGenericCost  = regexp.MustCompile(`^\{(\d+)\}$`)
	rePayLifeCost  = regexp.MustCompile(`^pay \d+ life$`)
	reSymbol       = regexp.MustCompile(`\{([wubrgc])\}`)
)

var numberWords = map[string]int{"one": 1, "two": 2, "three": 3, "four": 4}

func inferLand(f face, super, sub []string, produced []string) (*Land, []string) {
	l := &Land{Face: f.name, Basic: slices.Contains(super, "Basic")}
	for _, w := range sub {
		if t, ok := landTypeOf(w); ok {
			l.Types |= t
		}
	}
	text := strings.ToLower(f.oracle)
	var gaps []string

	switch {
	case reOpponents.MatchString(text), rePayLife.MatchString(text):
		l.Enters = Enters{Kind: EntersUntapped}
	case reTypesCond.MatchString(text):
		m := reTypesCond.FindStringSubmatch(text)
		var ts LandTypes
		for _, w := range m[1:] {
			if t, ok := landTypeOf(w); ok {
				ts |= t
			}
		}
		l.Enters = Enters{Kind: IfTypes, Types: ts}
	case reFewerLands.MatchString(text):
		l.Enters = Enters{Kind: IfLandsAtMost, N: numberWords[reFewerLands.FindStringSubmatch(text)[1]]}
	case reMoreLands.MatchString(text):
		l.Enters = Enters{Kind: IfLandsAtLeast, N: numberWords[reMoreLands.FindStringSubmatch(text)[1]]}
	case reMoreBasics.MatchString(text):
		l.Enters = Enters{Kind: IfBasicLandsAtLeast, N: numberWords[reMoreBasics.FindStringSubmatch(text)[1]]}
	case reLegendary.MatchString(text):
		l.Enters = Enters{Kind: IfLegendaryCreature}
	case reReveal.MatchString(text):
		m := reReveal.FindStringSubmatch(text)
		var ts LandTypes
		for _, w := range m[1:] {
			if t, ok := landTypeOf(w); ok {
				ts |= t
			}
		}
		l.Enters = Enters{Kind: IfReveal, Types: ts}
	case reUnless.MatchString(text):
		l.Enters = Enters{Kind: EntersTapped}
		gaps = append(gaps, fmt.Sprintf("enters: unreadable condition on %s, taken as tapped", f.name))
	case reTapped.MatchString(text):
		l.Enters = Enters{Kind: EntersTapped}
	}

	if m := reFetch.FindStringSubmatch(text); m != nil {
		ft := Fetch{Count: 1, To: ToBattlefield}
		if m[1] == "basic land" {
			ft.Basic = true
		} else {
			for _, w := range m[2:4] {
				if t, ok := landTypeOf(w); ok {
					ft.Types |= t
				}
			}
		}
		if m[4] != "" {
			ft.To = ToBattlefieldTapped
		}
		l.Fetch = []Fetch{ft}
		return l, gaps
	}
	l.Bounce = reBounce.MatchString(text)

	if m, cost, ok := sourceMana(f.oracle); ok {
		l.Produces, l.Cost = m, cost
		return l, gaps
	}
	if len(produced) > 0 {
		var u Colours
		for _, s := range produced {
			if c, ok := colourOf(s); ok {
				u |= c
			}
		}
		l.Produces = Mana{u}
		return l, gaps
	}
	return l, append(gaps, fmt.Sprintf("land: %s makes no mana the model can read", f.name))
}

type ability struct {
	mana Mana
	cost int
}

// sourceMana reads a permanent's mana abilities (docs/goldfish-overrides.md, "What
// inference covers") and returns what one activation makes and its generic cost.
func sourceMana(oracle string) (Mana, int, bool) {
	var free, filters []ability
	for _, line := range strings.Split(oracle, "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "(")
		line = strings.TrimSuffix(line, ")")
		a, ok := parseAbility(strings.ToLower(line))
		if !ok {
			continue
		}
		if a.cost == 0 {
			free = append(free, a)
		} else {
			filters = append(filters, a)
		}
	}
	if len(free) > 0 {
		best := free[0]
		for _, a := range free[1:] {
			if len(a.mana) > len(best.mana) {
				best = a
			}
		}
		if len(best.mana) > 1 {
			return best.mana, 0, true
		}
		ms := make([]Mana, len(free))
		for i, a := range free {
			ms[i] = a.mana
		}
		return union(ms), 0, true
	}
	if len(filters) > 0 {
		best := filters[0]
		for _, a := range filters[1:] {
			if len(a.mana)-a.cost > len(best.mana)-best.cost {
				best = a
			}
		}
		return best.mana, best.cost, true
	}
	return nil, 0, false
}

func parseAbility(line string) (ability, bool) {
	m := reAddAbility.FindStringSubmatch(line)
	if m == nil {
		return ability{}, false
	}
	costText, prod, rest := m[1], m[2], m[3]
	if strings.Contains(rest, "spend this mana only") || strings.Contains(prod, "for each") {
		return ability{}, false
	}
	tapped := false
	generic := 0
	for _, part := range strings.Split(costText, ", ") {
		part = strings.TrimSpace(part)
		switch {
		case part == "{t}":
			tapped = true
		case reGenericCost.MatchString(part):
			n, _ := strconv.Atoi(reGenericCost.FindStringSubmatch(part)[1])
			generic += n
		case rePayLifeCost.MatchString(part):
		default:
			return ability{}, false
		}
	}
	if !tapped {
		return ability{}, false
	}
	mana, ok := parseProduction(prod)
	if !ok {
		return ability{}, false
	}
	return ability{mana: mana, cost: generic}, true
}

func letterColour(s string) Colours {
	c, _ := colourOf(strings.ToUpper(s))
	return c
}

func parseProduction(prod string) (Mana, bool) {
	prod = strings.TrimSpace(prod)
	switch {
	case reManaSymbols.MatchString(prod):
		m, err := ParseMana(strings.ToUpper(prod))
		return m, err == nil
	case reManaChoice.MatchString(prod):
		var u Colours
		for _, sym := range reSymbol.FindAllStringSubmatch(prod, -1) {
			u |= letterColour(sym[1])
		}
		return Mana{u}, true
	case reAnyColour.MatchString(prod):
		n := numberWords[reAnyColour.FindStringSubmatch(prod)[1]]
		m := make(Mana, n)
		for i := range m {
			m[i] = anyIdentity
		}
		return m, true
	case reChosenColour.MatchString(prod):
		return Mana{letterColour(reChosenColour.FindStringSubmatch(prod)[1]) | anyIdentity}, true
	case reOneChosen.MatchString(prod):
		return Mana{anyIdentity}, true
	}
	return nil, false
}
