package gameplan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func sampleDeck() []DeckCard {
	return []DeckCard{
		{
			Name:        "Extus, Oriq Overlord // Awaken the Blood Avatar",
			Faces:       []string{"Extus, Oriq Overlord", "Awaken the Blood Avatar"},
			OracleID:    "o-extus",
			IsCommander: true,
		},
		{Name: "Sol Ring", Faces: []string{"Sol Ring"}, OracleID: "o-sol"},
		{Name: "Arcane Signet", Faces: []string{"Arcane Signet"}, OracleID: "o-signet"},
		{Name: "Funeral Room // Awakening Hall", Faces: []string{"Funeral Room", "Awakening Hall"}, OracleID: "o-room"},
		{Name: "Cut // Ribbons", Faces: []string{"Cut", "Ribbons"}, OracleID: "o-cut"},
		{Name: "Phyrexian Tower", Faces: []string{"Phyrexian Tower"}, OracleID: "o-tower"},
	}
}

func TestParseAndValidateValidPlan(t *testing.T) {
	yamlSrc := `
schema_version: 1
deck: test-extus
commander: Extus, Oriq Overlord
faces:
  front: Extus, Oriq Overlord
  back: Awaken the Blood Avatar
summary: |
  Test aristocrats plan.
groups:
  ramp: [Sol Ring, Arcane Signet]
  outlets: [Phyrexian Tower]
  payoffs: [Funeral Room, Cut]
  deck_only: [Sol Ring]
roles:
  ramp: [ramp]
  outlets: [engine, utility_land]
  payoffs: [engine, threat, defence]
milestones:
  - id: commander-front
    what: cast front face
    check: {cast: front, by_turn: 4}
  - id: engine-online
    what: outlet and payoff together
    check: {together: [outlets, payoffs], by_turn: 5}
  - id: sac-rate
    what: sacrifices per round
    check: {rate: [sacrifice, drain_dealt], per: round, while: engine-online}
    also: {mana_paid: back}
  - id: finish
    what: cast Ribbons
    check: {cast: [payoffs, Ribbons], when: {opponents_left_at_most: 2}}
pilot_limits:
  never_cast: [Funeral Room]
`
	p, err := Parse([]byte(yamlSrc), "test.yaml")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	res := p.Validate(sampleDeck())
	if !res.Valid() {
		t.Fatalf("expected valid plan, got errors: %v", res.Errors)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "deck_only") {
		t.Errorf("Warnings = %v, want single warning for deck_only", res.Warnings)
	}
	wantEvents := []string{"drain_dealt", "mana_paid", "sacrifice"}
	if !slices.Equal(res.Events, wantEvents) {
		t.Errorf("Events = %v, want %v", res.Events, wantEvents)
	}

	// Verify CardAnnotations on multi-face card matched by front face.
	groups, roles := p.CardAnnotations(sampleDeck()[3]) // Funeral Room // Awakening Hall
	if !slices.Equal(groups, []string{"payoffs"}) {
		t.Errorf("groups = %v, want [payoffs]", groups)
	}
	if !slices.Equal(roles, []string{"defence", "engine", "threat"}) {
		t.Errorf("roles = %v, want [defence engine threat]", roles)
	}
}

func TestValidateReportsErrors(t *testing.T) {
	yamlSrc := `
schema_version: 0
deck: broken
commander: Wrong Commander
summary: broken plan
groups:
  ramp: [Sol Ring, Nonexistent Card]
roles:
  ramp: [ramp, bogus_role]
  missing_group: [draw]
milestones:
  - id: m1
    what: unknown check kind
    check: {unknown_kind: ramp}
  - id: m2
    what: unknown group in milestone
    check: {on_battlefield: nonexistent_group, by_turn: 4}
  - id: m3
    what: bad while reference
    check: {rate: draw, per: round, while: nonexistent_ref}
pilot_limits:
  never_cast: [Also Not In Deck]
`
	p, err := Parse([]byte(yamlSrc), "broken.yaml")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	res := p.Validate(sampleDeck())
	if res.Valid() {
		t.Fatal("expected validation errors, got none")
	}

	joined := strings.Join(res.Errors, "\n")
	wantSubstrings := []string{
		"schema_version must be 1",
		`commander "Wrong Commander"`,
		`group "ramp": unresolved card "Nonexistent Card"`,
		`roles.ramp: unknown role tag "bogus_role"`,
		`roles: unknown group "missing_group"`,
		`unknown check kind "unknown_kind"`,
		`unknown group or unresolved card "nonexistent_group"`,
		`unknown group or unresolved card "nonexistent_ref"`,
		`pilot_limits.never_cast: unresolved card "Also Not In Deck"`,
	}
	for _, sub := range wantSubstrings {
		if !strings.Contains(joined, sub) {
			t.Errorf("errors missing %q:\n%s", sub, joined)
		}
	}
}

func TestValidateTypeFilterAndAllCheckKinds(t *testing.T) {
	yamlSrc := `
schema_version: 1
deck: all-kinds
commander: Extus, Oriq Overlord
summary: checks all 9 kinds
groups:
  ramp: [Sol Ring]
roles:
  ramp: [ramp]
milestones:
  - id: k1
    what: cast
    check: {cast: commander, by_turn: 4}
  - id: k2
    what: on_battlefield filter
    check: {on_battlefield: {type: Angel}, count: 3, by_turn: 6}
  - id: k3
    what: together
    check: {together: [commander, [Sol Ring, Arcane Signet]], by_turn: 5}
  - id: k4
    what: survives
    check: {survives: commander, rounds: 2}
  - id: k5
    what: rate
    check: {rate: draw, per: round}
  - id: k6
    what: creatures_on_battlefield
    check: {creatures_on_battlefield: 3, by_turn: 6}
  - id: k7
    what: counters_on_battlefield
    check: {counters_on_battlefield: p1p1, by_turn: 6}
  - id: k8
    what: recovery_rounds
    check: {recovery_rounds: {loss_at_least: 3, back_to: 0.5}}
  - id: k9
    what: spells_cast_in_one_own_turn
    check: {spells_cast_in_one_own_turn: 4}
`
	p, err := Parse([]byte(yamlSrc), "kinds.yaml")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	res := p.Validate(sampleDeck())
	if !res.Valid() {
		t.Fatalf("unexpected errors: %v", res.Errors)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("unexpected warnings: %v", res.Warnings)
	}
}

func TestValidateAllCommittedGameplansAgainstDeckJSON(t *testing.T) {
	plans, err := filepath.Glob(filepath.Join("..", "..", "decks", "gameplans", "*.yaml"))
	if err != nil {
		t.Fatalf("glob gameplans: %v", err)
	}
	if len(plans) == 0 {
		t.Fatal("no gameplan files found")
	}

	type rawCard struct {
		Name     string   `json:"name"`
		Faces    []string `json:"faces"`
		OracleID string   `json:"oracle_id"`
	}
	type rawDeck struct {
		Commanders []rawCard `json:"commanders"`
		Cards      []rawCard `json:"cards"`
	}

	for _, planPath := range plans {
		stem := strings.TrimSuffix(filepath.Base(planPath), filepath.Ext(planPath))
		t.Run(stem, func(t *testing.T) {
			p, err := LoadFile(planPath)
			if err != nil {
				t.Fatalf("LoadFile(%s): %v", planPath, err)
			}
			jsonPath := filepath.Join("..", "..", "decks", "json", stem+".deck.json")
			raw, err := os.ReadFile(jsonPath)
			if err != nil {
				t.Fatalf("ReadFile(%s): %v", jsonPath, err)
			}
			var rd rawDeck
			if err := json.Unmarshal(raw, &rd); err != nil {
				t.Fatalf("Unmarshal(%s): %v", jsonPath, err)
			}
			deckCards := make([]DeckCard, 0, len(rd.Commanders)+len(rd.Cards))
			for _, c := range rd.Commanders {
				deckCards = append(deckCards, DeckCard{
					Name:        c.Name,
					Faces:       c.Faces,
					OracleID:    c.OracleID,
					IsCommander: true,
				})
			}
			for _, c := range rd.Cards {
				deckCards = append(deckCards, DeckCard{
					Name:        c.Name,
					Faces:       c.Faces,
					OracleID:    c.OracleID,
					IsCommander: false,
				})
			}
			res := p.Validate(deckCards)
			if !res.Valid() {
				t.Errorf("%s failed validation against %s:\n%s", planPath, jsonPath, strings.Join(res.Errors, "\n"))
			}
		})
	}
}
