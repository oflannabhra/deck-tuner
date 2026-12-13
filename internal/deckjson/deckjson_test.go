package deckjson

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/oflannabhra/deck-tuner/internal/cards"
	"github.com/oflannabhra/deck-tuner/internal/decklist"
	"github.com/oflannabhra/deck-tuner/internal/gameplan"
)

func loadTestCards(t *testing.T) *cards.Index {
	t.Helper()
	idx, err := cards.Load(filepath.Join("..", "cards", "testdata", "oracle-cards-fixture.jsonl.gz"))
	if err != nil {
		t.Fatalf("load fixture cards: %v", err)
	}
	return idx
}

func TestBuildGoldenPartnerPair(t *testing.T) {
	idx := loadTestCards(t)
	srcPath := filepath.Join("..", "decklist", "testdata", "partner-pair.txt")
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatalf("read partner-pair.txt: %v", err)
	}
	dl, err := decklist.Parse(string(raw), "partner-pair", "partner-pair.txt")
	if err != nil {
		t.Fatalf("parse decklist: %v", err)
	}

	opts := BuildOptions{
		SourcePath:  "fixtures/partner-pair.txt",
		SourceBytes: raw,
		CardData: CardDataMeta{
			Source:    "scryfall",
			BulkType:  "oracle_cards",
			UpdatedAt: "2026-12-12T22:02:43.775+00:00",
		},
	}

	res1, err := Build(dl, idx, opts)
	if err != nil {
		t.Fatalf("Build 1: %v", err)
	}
	res2, err := Build(dl, idx, opts)
	if err != nil {
		t.Fatalf("Build 2: %v", err)
	}

	b1, err := res1.Deck.Marshal()
	if err != nil {
		t.Fatalf("Marshal 1: %v", err)
	}
	b2, err := res2.Deck.Marshal()
	if err != nil {
		t.Fatalf("Marshal 2: %v", err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatal("Marshal output is not byte-identical across runs")
	}
	if !bytes.HasSuffix(b1, []byte("\n")) {
		t.Error("expected trailing newline in JSON output")
	}

	goldenPath := filepath.Join("testdata", "partner-pair.deck.json")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
			t.Fatalf("mkdir testdata: %v", err)
		}
		if err := os.WriteFile(goldenPath, b1, 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
	}
	golden, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden %s: %v", goldenPath, err)
	}
	if !bytes.Equal(b1, golden) {
		t.Fatalf("generated deck.json differs from golden %s", goldenPath)
	}

	// Verify commander omits slot and library slots are 1..98.
	if len(res1.Deck.Commanders) != 2 {
		t.Errorf("Commanders = %d, want 2", len(res1.Deck.Commanders))
	}
	if len(res1.Deck.Cards) != 98 {
		t.Errorf("Cards = %d, want 98", len(res1.Deck.Cards))
	}
	for i, c := range res1.Deck.Cards {
		if c.Slot != i+1 {
			t.Fatalf("Cards[%d].Slot = %d, want %d", i, c.Slot, i+1)
		}
	}
}

func TestBasePreservesSlotsAndDiff(t *testing.T) {
	idx := loadTestCards(t)

	origText := strings.Join([]string{
		"1 Sol Ring",
		"1 Arcane Signet",
		"1 Propaganda",
		"1 Howling Mine",
		"1 Mind Stone",
		"1 Swords to Plowshares",
		"1 Path to Exile",
		"1 Reliquary Tower",
		"1 Sea Gate Restoration",
		"45 Island",
		"45 Plains",
		"",
		"1 The Council of Four",
	}, "\n") + "\n"

	// Drop Arcane Signet (slot 2) and Mind Stone (slot 5); add Thought Vessel and Cultivate.
	// Also reorder lines to confirm surviving cards keep their base slots regardless of list order.
	swappedText := strings.Join([]string{
		"45 Plains",
		"1 Cultivate",
		"1 Sol Ring",
		"1 Propaganda",
		"1 Howling Mine",
		"1 Thought Vessel",
		"1 Swords to Plowshares",
		"1 Path to Exile",
		"1 Reliquary Tower",
		"1 Sea Gate Restoration",
		"45 Island",
		"",
		"1 The Council of Four",
	}, "\n") + "\n"

	dlA, err := decklist.Parse(origText, "council-a", "a.txt")
	if err != nil {
		t.Fatalf("parse A: %v", err)
	}
	resA, err := Build(dlA, idx, BuildOptions{SourcePath: "a.txt", SourceBytes: []byte(origText)})
	if err != nil {
		t.Fatalf("build A: %v", err)
	}

	dlB, err := decklist.Parse(swappedText, "council-b", "b.txt")
	if err != nil {
		t.Fatalf("parse B: %v", err)
	}
	resB, err := Build(dlB, idx, BuildOptions{SourcePath: "b.txt", SourceBytes: []byte(swappedText), Base: resA.Deck})
	if err != nil {
		t.Fatalf("build B: %v", err)
	}

	diff := Diff(resA.Deck, resB.Deck)
	if len(diff.Slots) != 2 {
		t.Fatalf("expected exactly 2 changed slots, got %d:\n%s", len(diff.Slots), diff.Format())
	}

	// Freed slots are 2 and 5 in ascending order; new cards in B's list order are Cultivate, Thought Vessel.
	if diff.Slots[0].Slot != 2 || diff.Slots[0].Out.Name != "Arcane Signet" || diff.Slots[0].In.Name != "Cultivate" {
		t.Errorf("slot diff[0] = %+v, want slot 2 (-Arcane Signet +Cultivate)", diff.Slots[0])
	}
	if diff.Slots[1].Slot != 5 || diff.Slots[1].Out.Name != "Mind Stone" || diff.Slots[1].In.Name != "Thought Vessel" {
		t.Errorf("slot diff[1] = %+v, want slot 5 (-Mind Stone +Thought Vessel)", diff.Slots[1])
	}

	formatted := diff.Format()
	if !strings.Contains(formatted, "slot  2: - Arcane Signet  + Cultivate") ||
		!strings.Contains(formatted, "slot  5: - Mind Stone  + Thought Vessel") {
		t.Errorf("unexpected diff formatting:\n%s", formatted)
	}
}

func TestBasePreservesBasicLandCopyByCopy(t *testing.T) {
	idx := loadTestCards(t)

	origText := "1 Sol Ring\n50 Island\n48 Plains\n\n1 The Council of Four\n"
	// Drop 2 Islands (slots 50 and 51) and add Arcane Signet and Mind Stone.
	newText := "1 Sol Ring\n48 Island\n48 Plains\n1 Arcane Signet\n1 Mind Stone\n\n1 The Council of Four\n"

	dlA, err := decklist.Parse(origText, "a", "a.txt")
	if err != nil {
		t.Fatalf("parse A: %v", err)
	}
	resA, err := Build(dlA, idx, BuildOptions{SourcePath: "a.txt", SourceBytes: []byte(origText)})
	if err != nil {
		t.Fatalf("build A: %v", err)
	}

	dlB, err := decklist.Parse(newText, "b", "b.txt")
	if err != nil {
		t.Fatalf("parse B: %v", err)
	}
	resB, err := Build(dlB, idx, BuildOptions{SourcePath: "b.txt", SourceBytes: []byte(newText), Base: resA.Deck})
	if err != nil {
		t.Fatalf("build B: %v", err)
	}

	diff := Diff(resA.Deck, resB.Deck)
	if len(diff.Slots) != 2 {
		t.Fatalf("expected 2 changed slots, got %d:\n%s", len(diff.Slots), diff.Format())
	}
	if diff.Slots[0].Slot != 50 || diff.Slots[0].Out.Name != "Island" || diff.Slots[0].In.Name != "Arcane Signet" {
		t.Errorf("diff[0] = %+v, want slot 50 (-Island +Arcane Signet)", diff.Slots[0])
	}
	if diff.Slots[1].Slot != 51 || diff.Slots[1].Out.Name != "Island" || diff.Slots[1].In.Name != "Mind Stone" {
		t.Errorf("diff[1] = %+v, want slot 51 (-Island +Mind Stone)", diff.Slots[1])
	}
}

func TestRoleInferenceAndUtilityLand(t *testing.T) {
	idx := loadTestCards(t)
	deckText := strings.Join([]string{
		"1 Sol Ring",
		"1 Reliquary Tower",
		"1 Sea Gate Restoration",
		"48 Island",
		"48 Plains",
		"",
		"1 The Council of Four",
	}, "\n") + "\n"

	planYAML := `
schema_version: 1
deck: test
commander: The Council of Four
summary: test plan
groups:
  ramp: [Sol Ring]
  utility: [Reliquary Tower, Sol Ring]
  draw: [Sea Gate Restoration]
roles:
  ramp: [ramp]
  utility: [utility_land]
  draw: [draw]
milestones:
  - id: cmd
    what: cast commander
    check: {cast: commander, by_turn: 5}
`
	dl, err := decklist.Parse(deckText, "test", "test.txt")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	plan, err := gameplan.Parse([]byte(planYAML), "test.yaml")
	if err != nil {
		t.Fatalf("parse plan: %v", err)
	}
	res, err := Build(dl, idx, BuildOptions{
		SourcePath:  "test.txt",
		SourceBytes: []byte(deckText),
		Plan:        plan,
		PlanPath:    "test.yaml",
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if !res.PlanValidation.Valid() {
		t.Fatalf("plan errors: %v", res.PlanValidation.Errors)
	}

	byName := map[string]Card{}
	for _, c := range res.Deck.Cards {
		byName[c.Name] = c
	}

	// Sol Ring is NOT a land so utility_land must not apply to it.
	sr := byName["Sol Ring"]
	if !slices.Equal(sr.Roles, []string{"ramp"}) || sr.RoleSource["ramp"] != "gameplan" {
		t.Errorf("Sol Ring roles=%v role_source=%v, want [ramp] from gameplan", sr.Roles, sr.RoleSource)
	}

	// Reliquary Tower is a land in utility -> both land (type_line) and utility_land (gameplan).
	rt := byName["Reliquary Tower"]
	if !slices.Equal(rt.Roles, []string{"land", "utility_land"}) ||
		rt.RoleSource["land"] != "type_line" ||
		rt.RoleSource["utility_land"] != "gameplan" {
		t.Errorf("Reliquary Tower roles=%v role_source=%v", rt.Roles, rt.RoleSource)
	}

	// Sea Gate Restoration (modal_dfc with Land back) -> both draw (gameplan) and land (type_line).
	sgr := byName["Sea Gate Restoration // Sea Gate, Reborn"]
	if !slices.Equal(sgr.Roles, []string{"draw", "land"}) ||
		sgr.RoleSource["draw"] != "gameplan" ||
		sgr.RoleSource["land"] != "type_line" {
		t.Errorf("Sea Gate Restoration roles=%v role_source=%v", sgr.Roles, sgr.RoleSource)
	}
}

func TestBuildRecordsUnresolved(t *testing.T) {
	idx := loadTestCards(t)
	text := "1 Fake Card Name\n98 Island\n\n1 The Council of Four\n"
	dl, err := decklist.Parse(text, "bad", "bad.txt")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	res, err := Build(dl, idx, BuildOptions{SourcePath: "bad.txt", SourceBytes: []byte(text)})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if !slices.Equal(res.Deck.Unresolved, []string{"Fake Card Name"}) {
		t.Errorf("Unresolved = %v, want [Fake Card Name]", res.Deck.Unresolved)
	}
}
