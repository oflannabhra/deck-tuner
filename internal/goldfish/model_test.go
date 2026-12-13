package goldfish

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/oflannabhra/deck-tuner/internal/cards"
)

var (
	fixtureOnce sync.Once
	fixtureIdx  *cards.Index
	fixtureErr  error
)

// fixture loads testdata/cards.jsonl: the six decks' commanders and their land,
// ramp and utility-land cards, copied from the Scryfall oracle bulk.
func fixture(t *testing.T) *cards.Index {
	t.Helper()
	fixtureOnce.Do(func() {
		fixtureIdx, fixtureErr = cards.Load(filepath.Join("testdata", "cards.jsonl"))
	})
	if fixtureErr != nil {
		t.Fatal(fixtureErr)
	}
	return fixtureIdx
}

func infer(t *testing.T, name string, identity Colours) *Profile {
	t.Helper()
	c, err := fixture(t).Resolve(name)
	if err != nil {
		t.Fatal(err)
	}
	return Infer(c, 1, false, nil, identity)
}

func TestInferFamilies(t *testing.T) {
	wu := W | U
	cases := []struct {
		name   string
		ident  Colours
		kind   string
		detail string
	}{
		// Lands.
		{"Plains", wu, "land", "land {W}, untapped, types Plains"},
		{"Azorius Chancery", wu, "land", "land {W}{U}, tapped, bounce"},
		{"Glacial Fortress", wu, "land", "land {W/U}, untapped if Plains/Island"},
		{"Deserted Beach", wu, "land", "land {W/U}, untapped if >=2 other lands"},
		{"Prairie Stream", wu, "land", "land {W/U}, untapped if >=2 basics, types Plains/Island"},
		{"Spectator Seating", R | W, "land", "land {W/R}, untapped"},
		{"Hallowed Fountain", wu, "land", "land {W/U}, untapped, types Plains/Island"},
		{"Game Trail", R | G | U, "land", "land {R/G}, untapped if reveal Mountain/Forest"},
		{"Minas Tirith", wu, "land", "land {W}, untapped if legendary creature"},
		{"Savai Triome", R | W | B, "land", "land {W/B/R}, tapped, types Plains/Swamp/Mountain"},
		{"Flooded Strand", wu, "land", "land fetch 1x land Plains/Island -> battlefield, untapped"},
		{"Evolving Wilds", wu, "land", "land fetch 1x basic -> battlefield_tapped, untapped"},
		{"Command Tower", wu, "land", "land {W/U}, untapped"},
		{"Exotic Orchard", R | G | W, "land", "land {W/R/G}, untapped"},
		{"Path of Ancestry", wu, "land", "land {W/U}, tapped"},
		{"Shadowblood Ridge", B | R, "land", "land {1}->{B}{R}, untapped"},
		{"Talisman of Progress", wu, "source", "cost {2}; source {W/U/C}"},
		{"Phyrexian Tower", B | R | W, "land", "land {C}, untapped"},
		{"Unclaimed Territory", R | G | W, "land", "land {C}, untapped"},
		{"Bleachbone Verge", R | W | B, "land", "land {W/B}, untapped"},
		{"Hengegate Pathway // Mistgate Pathway", wu, "land", "land Hengegate Pathway {W}, untapped; land Mistgate Pathway {U}, untapped"},
		{"Glasspool Mimic // Glasspool Shore", wu, "land", "cost {2}{U}; land Glasspool Shore {U}, tapped"},
		{"Agadeem's Awakening // Agadeem, the Undercrypt", R | W | B, "land", "cost {B}{B}{B}; land Agadeem, the Undercrypt {B}, untapped"},
		{"Citadel Gate", wu, "land", "land {W/U}, tapped"},
		// Rocks and dorks.
		{"Sol Ring", wu, "source", "cost {1}; source {C}{C}"},
		{"Azorius Signet", wu, "source", "cost {2}; source {1}->{W}{U}"},
		{"Arcane Signet", wu, "source", "cost {2}; source {W/U}"},
		{"Fellwar Stone", B | R, "source", "cost {2}; source {B/R}"},
		{"Mind Stone", wu, "source", "cost {2}; source {C}"},
		{"Llanowar Elves", G, "source", "cost {G}; source {G}, sick"},
		{"Rattleclaw Mystic", G | U | R, "source", "cost {1}{G}; source {U/R/G}, sick"},
		// Restricted or non-tap mana is not a source.
		{"Gwenna, Eyes of Gaea", G, "plain", "cost {2}{G}"},
		{"Ixalli's Lorekeeper", G, "plain", "cost {G}"},
		{"Elven Chorus", G, "plain", "cost {3}{G}"},
		{"Hulking Raptor", G, "plain", "cost {2}{G}{G}"},
		{"Giada, Font of Hope", W, "plain", "cost {1}{W}"},
		{"Cultivate", G, "plain", "cost {2}{G}"},
		// Transform: the front face only.
		{"Extus, Oriq Overlord // Awaken the Blood Avatar", W | B | R, "plain", "cost {1}{W}{B}{B}"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := infer(t, tc.name, tc.ident)
			if p.Kind() != tc.kind || p.Detail() != tc.detail {
				t.Errorf("got %s %q, want %s %q", p.Kind(), p.Detail(), tc.kind, tc.detail)
			}
		})
	}
}

// Every land in the fixture gets mana or a fetch, and only Yavimaya (whose mana
// comes from its own type-changing text) falls back to produced_mana.
func TestEveryFixtureLandIsModelled(t *testing.T) {
	idx := fixture(t)
	n := 0
	for _, c := range idx.All() {
		if !c.IsLand() {
			continue
		}
		p := Infer(c, 1, false, nil, W|U|B|R|G)
		if !p.IsLand() {
			t.Errorf("%s: no land model", c.Name)
			continue
		}
		n++
		for _, l := range p.Lands {
			if len(l.Produces) == 0 && len(l.Fetch) == 0 {
				t.Errorf("%s: land %s makes nothing", c.Name, l.Face)
			}
		}
		for _, g := range p.Gaps {
			t.Errorf("%s: gap %s", c.Name, g)
		}
	}
	if n < 100 {
		t.Errorf("only %d lands in the fixture", n)
	}
}

func TestParseCost(t *testing.T) {
	cases := map[string]string{
		"{3}{W}{U}":     "{3}{W}{U}",
		"{X}{B}{B}{B}":  "{B}{B}{B}",
		"{W/U}{2}":      "{2}{W/U}",
		"{2/W}{G/P}":    "{W}",
		"{1}{U} // {2}": "{1}{U}",
		"":              "{0}",
		"{S}{C}":        "{1}{C}",
	}
	for in, want := range cases {
		c, err := ParseCost(in)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if c.String() != want {
			t.Errorf("%q: got %s want %s", in, c, want)
		}
	}
}

func TestParseOverridesRejects(t *testing.T) {
	bad := map[string]string{
		"unknown key":    "schema_version: 1\ndeck: x\ncards:\n  A: {draws: 1}\n",
		"bad schema":     "schema_version: 2\ndeck: x\n",
		"empty none":     "schema_version: 1\ndeck: x\ncards:\n  A: {none: \"\"}\n",
		"bad mana":       "schema_version: 1\ndeck: x\ncards:\n  A: {source: {produces: \"{Q}\"}}\n",
		"bad dest":       "schema_version: 1\ndeck: x\ncards:\n  A: {on_cast: {fetch: [{basic: true, to: library}]}}\n",
		"empty effect":   "schema_version: 1\ndeck: x\ncards:\n  A: {on_cast: {}}\n",
		"two conditions": "schema_version: 1\ndeck: x\ncards:\n  A: {land: {enters: {untapped_if_lands_at_most: 2, untapped_if_lands_at_least: 2}}}\n",
	}
	for name, y := range bad {
		if _, err := ParseOverrides(name, []byte(y)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestOverridesMerge(t *testing.T) {
	y := `schema_version: 1
deck: x
cards:
  Navigation Orb:
    activate: {cost: 2, sacrifice: true,
               fetch: [{basic: true, to: battlefield_tapped}, {basic: true, to: hand}]}
  Thought Vessel:
    no_max_hand: true
  Exotic Orchard:
    land: {produces: "{W/U}", enters: tapped}
  Mystic Remora:
    none: "draws only off opponents' noncreature spells"
`
	ov, err := ParseOverrides("x.yaml", []byte(y))
	if err != nil {
		t.Fatal(err)
	}
	vessel := &Profile{Name: "Thought Vessel", Source: &Source{Produces: Mana{C}}}
	if _, err := ov.Apply(vessel, W|U); err != nil {
		t.Fatal(err)
	}
	if vessel.Source == nil || !vessel.NoMaxHand || vessel.From != "override" {
		t.Errorf("Thought Vessel: %s", vessel.Detail())
	}
	orchard := infer(t, "Exotic Orchard", W|U|B)
	if _, err := ov.Apply(orchard, W|U|B); err != nil {
		t.Fatal(err)
	}
	if got := orchard.Detail(); got != "land {W/U}, tapped" {
		t.Errorf("Exotic Orchard: %s", got)
	}
	orb := &Profile{Name: "Navigation Orb", Spell: &Spell{Cost: Cost{Generic: 3}, Permanent: true}}
	if _, err := ov.Apply(orb, W|U); err != nil {
		t.Fatal(err)
	}
	if orb.Kind() != "ramp" || !strings.Contains(orb.Detail(), "activate {2} sac: fetch 1x basic -> battlefield_tapped, fetch 1x basic -> hand") {
		t.Errorf("Navigation Orb: %s %s", orb.Kind(), orb.Detail())
	}
	remora := &Profile{Name: "Mystic Remora", Roles: []string{"draw"}, OnCast: &Effect{Draw: 1}}
	if _, err := ov.Apply(remora, W|U); err != nil {
		t.Fatal(err)
	}
	if remora.Kind() != "plain" || len(roleGaps(remora)) != 0 {
		t.Errorf("Mystic Remora: %s %v", remora.Kind(), roleGaps(remora))
	}
}
