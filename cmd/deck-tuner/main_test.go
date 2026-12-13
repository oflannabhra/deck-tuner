package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/oflannabhra/deck-tuner/internal/cards"
	"github.com/oflannabhra/deck-tuner/internal/deckjson"
	"github.com/oflannabhra/deck-tuner/internal/events"
	"github.com/oflannabhra/deck-tuner/internal/goldfish"
	"github.com/oflannabhra/deck-tuner/internal/jobs"
)

func TestCLIDeckDeterminismBaseAndDiff(t *testing.T) {
	bulk := filepath.Join("..", "..", "internal", "cards", "testdata", "oracle-cards-fixture.jsonl.gz")
	tmp := t.TempDir()

	deckA := filepath.Join(tmp, "deck-a.txt")
	deckAText := strings.Join([]string{
		"1 Sol Ring",
		"1 Arcane Signet",
		"1 Propaganda",
		"1 Mind Stone",
		"47 Island",
		"48 Plains",
		"",
		"1 The Council of Four",
	}, "\n") + "\n"
	if err := os.WriteFile(deckA, []byte(deckAText), 0o644); err != nil {
		t.Fatalf("write deckA: %v", err)
	}

	outJSON1 := filepath.Join(tmp, "a1.deck.json")
	outDCK1 := filepath.Join(tmp, "a1.dck")
	var stdout, stderr bytes.Buffer
	rc := run([]string{"deck", deckA, "--bulk", bulk, "--out-json", outJSON1, "--out-dck", outDCK1}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("run 1 rc=%d stderr=%s stdout=%s", rc, stderr.String(), stdout.String())
	}

	outJSON2 := filepath.Join(tmp, "a2.deck.json")
	outDCK2 := filepath.Join(tmp, "a2.dck")
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"deck", deckA, "--bulk", bulk, "--out-json", outJSON2, "--out-dck", outDCK2}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("run 2 rc=%d stderr=%s", rc, stderr.String())
	}

	j1, _ := os.ReadFile(outJSON1)
	j2, _ := os.ReadFile(outJSON2)
	if !bytes.Equal(j1, j2) {
		t.Error("deck.json outputs are not byte-identical across runs")
	}
	d1, _ := os.ReadFile(outDCK1)
	d2, _ := os.ReadFile(outDCK2)
	if !bytes.Equal(d1, d2) {
		t.Error(".dck outputs are not byte-identical across runs")
	}

	// Swap Arcane Signet and Mind Stone -> Thought Vessel and Cultivate, using --base.
	deckB := filepath.Join(tmp, "deck-b.txt")
	deckBText := strings.Join([]string{
		"1 Sol Ring",
		"1 Propaganda",
		"1 Thought Vessel",
		"1 Cultivate",
		"47 Island",
		"48 Plains",
		"",
		"1 The Council of Four",
	}, "\n") + "\n"
	if err := os.WriteFile(deckB, []byte(deckBText), 0o644); err != nil {
		t.Fatalf("write deckB: %v", err)
	}

	outJSONB := filepath.Join(tmp, "b.deck.json")
	outDCKB := filepath.Join(tmp, "b.dck")
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"deck", deckB, "--bulk", bulk, "--base", outJSON1, "--out-json", outJSONB, "--out-dck", outDCKB}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("run B rc=%d stderr=%s", rc, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"deck", "diff", outJSON1, outJSONB}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("deck diff rc=%d stderr=%s", rc, stderr.String())
	}
	diffOut := stdout.String()
	if !strings.Contains(diffOut, "2 slot(s) changed") ||
		!strings.Contains(diffOut, "slot  2: - Arcane Signet  + Thought Vessel") ||
		!strings.Contains(diffOut, "slot  4: - Mind Stone  + Cultivate") {
		t.Errorf("unexpected diff output:\n%s", diffOut)
	}
}

func TestCLIDeckExitsOneOnUnresolved(t *testing.T) {
	bulk := filepath.Join("..", "..", "internal", "cards", "testdata", "oracle-cards-fixture.jsonl.gz")
	tmp := t.TempDir()

	badDeck := filepath.Join(tmp, "bad.txt")
	if err := os.WriteFile(badDeck, []byte("1 Totally Made Up Card\n98 Island\n\n1 The Council of Four\n"), 0o644); err != nil {
		t.Fatalf("write badDeck: %v", err)
	}
	outJSON := filepath.Join(tmp, "bad.deck.json")
	outDCK := filepath.Join(tmp, "bad.dck")

	var stdout, stderr bytes.Buffer
	rc := run([]string{"deck", badDeck, "--bulk", bulk, "--out-json", outJSON, "--out-dck", outDCK}, &stdout, &stderr)
	if rc != 1 {
		t.Fatalf("rc = %d, want 1", rc)
	}
	if !strings.Contains(stdout.String(), "Totally Made Up Card") {
		t.Errorf("report should list unresolved card:\n%s", stdout.String())
	}
	if _, err := os.Stat(outJSON); !os.IsNotExist(err) {
		t.Error("expected deck.json not to be written when unresolved cards exist")
	}
}

func TestCLIEventsCheckHashAndDiff(t *testing.T) {
	testdata := filepath.Join("..", "..", "internal", "events", "testdata")
	aaA := filepath.Join(testdata, "aa_a.events.jsonl")
	aaB := filepath.Join(testdata, "aa_b.events.jsonl")
	aaBGz := filepath.Join(testdata, "aa_b.events.jsonl.gz")
	abA := filepath.Join(testdata, "ab_a.events.jsonl")
	abB := filepath.Join(testdata, "ab_b.events.jsonl")
	bad := filepath.Join(testdata, "bad.events.jsonl")

	// events check on valid plain and gz files -> exit 0.
	var stdout, stderr bytes.Buffer
	rc := run([]string{"events", "check", aaA, aaBGz}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("events check valid rc=%d stderr=%s", rc, stderr.String())
	}
	if !strings.Contains(stdout.String(), "games=2") || !strings.Contains(stdout.String(), "over_budget=0") {
		t.Errorf("unexpected check output:\n%s", stdout.String())
	}

	// events check on bad file -> exit 1 with errors on stderr.
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"events", "check", bad}, &stdout, &stderr)
	if rc != 1 {
		t.Fatalf("events check bad rc=%d, want 1", rc)
	}
	if !strings.Contains(stderr.String(), "unknown record kind") || !strings.Contains(stderr.String(), "missing game_end") {
		t.Errorf("expected validation errors on stderr, got:\n%s", stderr.String())
	}

	// events hash on plain and gz -> exit 0, identical output, 5 columns per line.
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"events", "hash", aaA}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("events hash aa_a rc=%d stderr=%s", rc, stderr.String())
	}
	hashA := stdout.String()
	lines := strings.Split(strings.TrimSpace(hashA), "\n")
	if len(lines) != 2 {
		t.Fatalf("hash lines = %d, want 2:\n%s", len(lines), hashA)
	}
	if fields := strings.Fields(lines[0]); len(fields) != 5 || fields[0] != "phase3-aa-0001" || fields[1] != "1" || len(fields[2]) != 64 {
		t.Errorf("unexpected hash line format: %q", lines[0])
	}

	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"events", "hash", aaBGz}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("events hash aa_b.gz rc=%d stderr=%s", rc, stderr.String())
	}
	if stdout.String() != hashA {
		t.Errorf("hash mismatch between aa_a and aa_b.gz:\nA:\n%s\nB:\n%s", hashA, stdout.String())
	}

	// events diff on identical aa files -> exit 0.
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"events", "diff", aaA, aaB}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("events diff aa rc=%d stderr=%s stdout=%s", rc, stderr.String(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "pairs 2 identical 2 differ 0 pass 2 fail 0 unpaired 0") {
		t.Errorf("unexpected aa diff output:\n%s", stdout.String())
	}

	// events diff on ab without --slot -> exit 1 (3 differ).
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"events", "diff", abA, abB}, &stdout, &stderr)
	if rc != 1 {
		t.Fatalf("events diff ab no-slot rc=%d, want 1", rc)
	}

	// events diff on ab with --slot 1.12 -> exit 1 (seed 2 fails).
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"events", "diff", "--slot", "1.12", abA, abB}, &stdout, &stderr)
	if rc != 1 {
		t.Fatalf("events diff ab --slot rc=%d, want 1", rc)
	}
	if !strings.Contains(stdout.String(), "pairs 4 identical 1 differ 3 pass 3 fail 1 unpaired 0") ||
		!strings.Contains(stdout.String(), "FAIL") {
		t.Errorf("unexpected ab diff output:\n%s", stdout.String())
	}

	// events diff --slot 1.12 --json -> exit 1, 4 JSON lines.
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"events", "diff", "--slot", "1.12", "--json", abA, abB}, &stdout, &stderr)
	if rc != 1 {
		t.Fatalf("events diff --json rc=%d, want 1", rc)
	}
	jsonLines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(jsonLines) != 4 {
		t.Fatalf("json lines = %d, want 4:\n%s", len(jsonLines), stdout.String())
	}
	var pairs []events.PairDiff
	for _, jl := range jsonLines {
		var p events.PairDiff
		if err := json.Unmarshal([]byte(jl), &p); err != nil {
			t.Fatalf("unmarshal json line %q: %v", jl, err)
		}
		pairs = append(pairs, p)
	}
	if !pairs[0].Pass || pairs[1].Pass || !pairs[2].Pass || !pairs[3].Pass {
		t.Errorf("unexpected JSON verdicts: %+v", pairs)
	}

	// events diff --slot 1.12 on passing-only subset -> exit 0.
	gamesA, err := events.ReadFile(abA)
	if err != nil {
		t.Fatalf("ReadFile abA: %v", err)
	}
	gamesB, err := events.ReadFile(abB)
	if err != nil {
		t.Fatalf("ReadFile abB: %v", err)
	}
	tmp := t.TempDir()
	passA := filepath.Join(tmp, "pass_a.events.jsonl")
	passB := filepath.Join(tmp, "pass_b.events.jsonl")
	writeGames := func(path string, gs []*events.Game) {
		var b bytes.Buffer
		for _, g := range gs {
			if g.Seed == 2 {
				continue
			}
			for _, rec := range g.Records {
				b.Write(rec.Raw)
			}
		}
		if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	writeGames(passA, gamesA)
	writeGames(passB, gamesB)

	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"events", "diff", "--slot", "1.12", passA, passB}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("events diff passing-only rc=%d stderr=%s stdout=%s", rc, stderr.String(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "pairs 3 identical 1 differ 2 pass 3 fail 0 unpaired 0") {
		t.Errorf("unexpected passing-only diff output:\n%s", stdout.String())
	}
}

func writeTestDeck(t *testing.T, path, name, cmdrName, cmdrOID string, cards []deckjson.Card) {
	t.Helper()
	d := &deckjson.DeckJSON{
		SchemaVersion: deckjson.SchemaVersion,
		Name:          name,
		Commanders:    []deckjson.Card{{Name: cmdrName, OracleID: cmdrOID}},
		Cards:         cards,
		Unresolved:    []string{},
	}
	if err := d.WriteFile(path); err != nil {
		t.Fatalf("write deck %s: %v", path, err)
	}
}

func TestCLIPlanBaselineAndPackage(t *testing.T) {
	tmp := t.TempDir()
	baseCards := []deckjson.Card{
		{Slot: 1, Name: "Card One", OracleID: "oid-1"},
		{Slot: 2, Name: "Card Two", OracleID: "oid-2"},
		{Slot: 3, Name: "Card Three", OracleID: "oid-3"},
	}
	pkgCards := []deckjson.Card{
		{Slot: 1, Name: "Card One", OracleID: "oid-1"},
		{Slot: 2, Name: "Card Swapped", OracleID: "oid-swap"},
		{Slot: 3, Name: "Card Three", OracleID: "oid-3"},
	}
	oppCards := []deckjson.Card{{Slot: 1, Name: "Opp Card", OracleID: "oid-opp"}}

	baseDeck := filepath.Join(tmp, "base.deck.json")
	pkgDeck := filepath.Join(tmp, "pkg.deck.json")
	opp1 := filepath.Join(tmp, "opp1.deck.json")
	opp2 := filepath.Join(tmp, "opp2.deck.json")
	opp3 := filepath.Join(tmp, "opp3.deck.json")

	writeTestDeck(t, baseDeck, "base", "Council", "oid-council", baseCards)
	writeTestDeck(t, pkgDeck, "pkg", "Council", "oid-council", pkgCards)
	writeTestDeck(t, opp1, "opp1", "Opp1", "oid-o1", oppCards)
	writeTestDeck(t, opp2, "opp2", "Opp2", "oid-o2", oppCards)
	writeTestDeck(t, opp3, "opp3", "Opp3", "oid-o3", oppCards)

	baseExpPath := filepath.Join(tmp, "baseline.yaml")
	baseExpYAML := fmt.Sprintf(`schema_version: 1
experiment: test-base
mode: baseline
test_deck: %s
pods:
  - id: p1
    opponents:
      - %s
      - %s
      - %s
seeds:
  start: 10
  count: 8
turn_limit_rounds: 30
`, baseDeck, opp1, opp2, opp3)
	if err := os.WriteFile(baseExpPath, []byte(baseExpYAML), 0o644); err != nil {
		t.Fatalf("write baseline.yaml: %v", err)
	}

	// Baseline mode writing to -o file (flag after positional).
	baseJobsPath := filepath.Join(tmp, "out", "baseline.jobs.jsonl")
	var stdout, stderr bytes.Buffer
	rc := run([]string{"plan", baseExpPath, "-o", baseJobsPath}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("plan baseline rc=%d stderr=%s", rc, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("expected empty stdout with -o, got: %s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "mode=baseline") ||
		!strings.Contains(stderr.String(), "jobs: 8") ||
		!strings.Contains(stderr.String(), "seeds: 10..17") ||
		!strings.Contains(stderr.String(), "p1") {
		t.Errorf("unexpected baseline summary:\n%s", stderr.String())
	}
	readBase, err := jobs.ReadJobs(baseJobsPath)
	if err != nil {
		t.Fatalf("ReadJobs baseline: %v", err)
	}
	if len(readBase) != 8 || readBase[0].JobID != "test-base-A-000000" || readBase[7].Seed != 17 {
		t.Errorf("unexpected baseline jobs: len=%d first=%+v last=%+v", len(readBase), readBase[0], readBase[7])
	}

	// Baseline mode writing to stdout must be byte-identical to -o file.
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"plan", baseExpPath}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("plan baseline stdout rc=%d stderr=%s", rc, stderr.String())
	}
	fileBytes, err := os.ReadFile(baseJobsPath)
	if err != nil {
		t.Fatalf("read baseline jobs file: %v", err)
	}
	if !bytes.Equal(stdout.Bytes(), fileBytes) {
		t.Errorf("stdout and -o baseline output differ")
	}

	// Package mode writing to -o file (flag before positional).
	pkgExpPath := filepath.Join(tmp, "package.yaml")
	pkgExpYAML := fmt.Sprintf(`schema_version: 1
experiment: test-pkg
mode: package
arm: B
test_deck: %s
baseline_jobs: %s
canary_every: 4
goldfish_screen: off
`, pkgDeck, baseJobsPath)
	if err := os.WriteFile(pkgExpPath, []byte(pkgExpYAML), 0o644); err != nil {
		t.Fatalf("write package.yaml: %v", err)
	}

	pkgJobsPath := filepath.Join(tmp, "pkg.jobs.jsonl")
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"plan", "-o", pkgJobsPath, pkgExpPath}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("plan package rc=%d stderr=%s", rc, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("expected empty stdout with -o, got: %s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "mode=package") ||
		!strings.Contains(stderr.String(), "jobs: 10") ||
		!strings.Contains(stderr.String(), "2 canaries") ||
		!strings.Contains(stderr.String(), "seeds: 10..17") {
		t.Errorf("unexpected package summary:\n%s", stderr.String())
	}

	readPkg, err := jobs.ReadJobs(pkgJobsPath)
	if err != nil {
		t.Fatalf("ReadJobs package: %v", err)
	}
	if len(readPkg) != 10 {
		t.Fatalf("len(readPkg) = %d, want 10 (8 arm-B + 2 canaries)", len(readPkg))
	}
	if readPkg[0].JobID != "test-pkg-B-000000" || readPkg[8].JobID != "test-base-A-000000-canary" || readPkg[9].JobID != "test-base-A-000004-canary" {
		t.Errorf("unexpected package job IDs: [0]=%q [8]=%q [9]=%q", readPkg[0].JobID, readPkg[8].JobID, readPkg[9].JobID)
	}

	// Usage error returns exit code 2.
	stdout.Reset()
	stderr.Reset()
	if rc := run([]string{"plan"}, &stdout, &stderr); rc != 2 {
		t.Errorf("plan no args rc = %d, want 2", rc)
	}
}

func TestCLIReduceHandFixtures(t *testing.T) {
	reduceDir := filepath.Join("..", "..", "internal", "reduce")
	tmp := t.TempDir()

	// Rewrite job deck paths so they resolve from cmd/deck-tuner.
	origJobs, err := jobs.ReadJobs(filepath.Join(reduceDir, "testdata", "hand.jobs.jsonl"))
	if err != nil {
		t.Fatalf("ReadJobs: %v", err)
	}
	for i := range origJobs {
		for s := range origJobs[i].Seats {
			origJobs[i].Seats[s].Deck = filepath.Join(reduceDir, origJobs[i].Seats[s].Deck)
		}
	}
	jobsPath := filepath.Join(tmp, "hand.jobs.jsonl")
	jf, err := os.Create(jobsPath)
	if err != nil {
		t.Fatalf("create jobs: %v", err)
	}
	if err := jobs.WriteJobs(jf, origJobs); err != nil {
		t.Fatalf("WriteJobs: %v", err)
	}
	_ = jf.Close()

	resultsPath := filepath.Join(reduceDir, "testdata", "hand.results.jsonl")
	gameplanDir := filepath.Join(reduceDir, "testdata", "gameplans")
	outDB := filepath.Join(tmp, "hand.sqlite")

	// Mix flags before and after positional event files.
	ev1 := filepath.Join(reduceDir, "testdata", "hand-countered.events.jsonl")
	ev2 := filepath.Join(reduceDir, "testdata", "hand-token.events.jsonl")
	ev3 := filepath.Join(reduceDir, "testdata", "hand-lose.events.jsonl")
	ev4 := filepath.Join(reduceDir, "testdata", "hand-dup.events.jsonl")

	var stdout, stderr bytes.Buffer
	rc := run([]string{
		"reduce",
		"--jobs", jobsPath,
		ev1, ev2,
		"--results", resultsPath,
		"--out", outDB,
		"--gameplan-dir", gameplanDir,
		ev3, ev4,
	}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("reduce rc=%d stderr=%s stdout=%s", rc, stderr.String(), stdout.String())
	}
	if !strings.Contains(stderr.String(), "added=4") || !strings.Contains(stderr.String(), "duplicates_dropped=1") {
		t.Errorf("unexpected reduce summary on stderr:\n%s", stderr.String())
	}

	db, err := sql.Open("sqlite", outDB)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer db.Close()

	var gameCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM games`).Scan(&gameCount); err != nil {
		t.Fatalf("count games: %v", err)
	}
	if gameCount != 4 {
		t.Errorf("games count = %d, want 4", gameCount)
	}

	// Incremental rerun skips all 4 games.
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{
		"reduce",
		"--jobs", jobsPath,
		"--results", resultsPath,
		"--out", outDB,
		ev1, ev2, ev3, ev4,
	}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("reduce rerun rc=%d stderr=%s", rc, stderr.String())
	}
	if !strings.Contains(stderr.String(), "added=0 skipped=4") {
		t.Errorf("expected rerun to skip 4 games, got:\n%s", stderr.String())
	}

	// Missing required args returns exit 2.
	stdout.Reset()
	stderr.Reset()
	if rc := run([]string{"reduce", "--jobs", jobsPath}, &stdout, &stderr); rc != 2 {
		t.Errorf("reduce missing flags rc = %d, want 2", rc)
	}
}

func writeScreenFixtureDeck(t *testing.T, path, name string, idx *cards.Index, swaps map[int]string) {
	t.Helper()
	cmdr, err := idx.Resolve("The Council of Four")
	if err != nil {
		t.Fatalf("resolve commander: %v", err)
	}
	slotNames := make([]string, 99)
	for i := 0; i < 19; i++ {
		slotNames[i] = "Island"
	}
	for i := 19; i < 37; i++ {
		slotNames[i] = "Plains"
	}
	slotNames[37] = "Thought Vessel"
	slotNames[38] = "Arcane Signet"
	slotNames[39] = "Sol Ring"
	for i := 40; i < 69; i++ {
		slotNames[i] = "Swords to Plowshares"
	}
	for i := 69; i < 99; i++ {
		slotNames[i] = "Propaganda"
	}
	for slot, cn := range swaps {
		slotNames[slot-1] = cn
	}

	djCards := make([]deckjson.Card, 99)
	for i, cn := range slotNames {
		c, err := idx.Resolve(cn)
		if err != nil {
			t.Fatalf("resolve %s: %v", cn, err)
		}
		djCards[i] = deckjson.Card{
			Slot:          i + 1,
			Name:          c.Name,
			OracleID:      c.OracleID,
			ColorIdentity: c.ColorIdentity,
		}
	}
	d := &deckjson.DeckJSON{
		SchemaVersion: deckjson.SchemaVersion,
		Name:          name,
		Commanders: []deckjson.Card{{
			Name:          cmdr.Name,
			OracleID:      cmdr.OracleID,
			ColorIdentity: cmdr.ColorIdentity,
		}},
		Cards:      djCards,
		Unresolved: []string{},
	}
	if err := d.WriteFile(path); err != nil {
		t.Fatalf("write deck %s: %v", path, err)
	}
}

func TestCLIPlanGoldfishScreen(t *testing.T) {
	bulk := filepath.Join("..", "..", "internal", "cards", "testdata", "oracle-cards-fixture.jsonl.gz")
	idx, err := cards.Load(bulk)
	if err != nil {
		t.Fatalf("load fixture bulk: %v", err)
	}
	tmp := t.TempDir()

	baseDeck := filepath.Join(tmp, "base.deck.json")
	movesDeck := filepath.Join(tmp, "moves.deck.json")
	nothingDeck := filepath.Join(tmp, "nothing.deck.json")
	outsideDeck := filepath.Join(tmp, "outside.deck.json")
	opp1 := filepath.Join(tmp, "opp1.deck.json")
	opp2 := filepath.Join(tmp, "opp2.deck.json")
	opp3 := filepath.Join(tmp, "opp3.deck.json")

	writeScreenFixtureDeck(t, baseDeck, "base", idx, nil)
	writeScreenFixtureDeck(t, movesDeck, "moves", idx, map[int]string{19: "Propaganda"})
	writeScreenFixtureDeck(t, nothingDeck, "nothing", idx, map[int]string{38: "Mind Stone"})
	writeScreenFixtureDeck(t, outsideDeck, "outside", idx, map[int]string{41: "Path to Exile"})
	writeScreenFixtureDeck(t, opp1, "opp1", idx, nil)
	writeScreenFixtureDeck(t, opp2, "opp2", idx, nil)
	writeScreenFixtureDeck(t, opp3, "opp3", idx, nil)

	// Baseline experiment: ignores --force and missing bulk, never screens.
	baseExp := filepath.Join(tmp, "baseline.yaml")
	baseYAML := fmt.Sprintf(`schema_version: 1
experiment: screen-base
mode: baseline
test_deck: %s
pods:
  - id: p1
    opponents: [%s, %s, %s]
seeds:
  start: 1
  count: 8
`, baseDeck, opp1, opp2, opp3)
	if err := os.WriteFile(baseExp, []byte(baseYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	baseJobsPath := filepath.Join(tmp, "base.jobs.jsonl")
	missingBulk := filepath.Join(tmp, "does-not-exist.jsonl.gz")
	var stdout, stderr bytes.Buffer
	rc := run([]string{"plan", baseExp, "-o", baseJobsPath, "--force", "--bulk", missingBulk}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("baseline with --force and missing bulk rc=%d stderr=%s", rc, stderr.String())
	}
	if strings.Contains(stderr.String(), "goldfish:") {
		t.Errorf("baseline mode should never screen, stderr:\n%s", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(tmp, "base.jobs.goldfish.json")); !os.IsNotExist(err) {
		t.Errorf("baseline mode should not write goldfish.json")
	}

	writePkgExp := func(name, deck, screen string) string {
		p := filepath.Join(tmp, name+".yaml")
		body := fmt.Sprintf(`schema_version: 1
experiment: %s
mode: package
arm: B
test_deck: %s
baseline_jobs: %s
canary_every: 4
`, name, deck, baseJobsPath)
		if screen != "" {
			body += "goldfish_screen: " + screen + "\n"
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 1. goldfish_screen: off needs no bulk and writes no goldfish.json.
	offNothingExp := writePkgExp("pkg-nothing", nothingDeck, "off")
	offNothingJobs := filepath.Join(tmp, "off-nothing.jobs.jsonl")
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"plan", offNothingExp, "-o", offNothingJobs, "--bulk", missingBulk}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("off rc=%d stderr=%s", rc, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(tmp, "off-nothing.jobs.goldfish.json")); !os.IsNotExist(err) {
		t.Errorf("goldfish_screen: off should not write goldfish.json")
	}
	offNothingBytes, err := os.ReadFile(offNothingJobs)
	if err != nil {
		t.Fatal(err)
	}

	// 2. Missing bulk when screen is on -> exit 1, names bulk fetch and goldfish_screen: off, no jobs written.
	refuseNothingExp := writePkgExp("pkg-nothing", nothingDeck, "")
	missingBulkJobs := filepath.Join(tmp, "missing-bulk.jobs.jsonl")
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"plan", refuseNothingExp, "-o", missingBulkJobs, "--bulk", missingBulk}, &stdout, &stderr)
	if rc != 1 {
		t.Fatalf("missing bulk rc=%d, want 1", rc)
	}
	if !strings.Contains(stderr.String(), "deck-tuner bulk fetch") || !strings.Contains(stderr.String(), "goldfish_screen: off") {
		t.Errorf("missing bulk error should mention bulk fetch and goldfish_screen: off, got:\n%s", stderr.String())
	}
	if _, err := os.Stat(missingBulkJobs); !os.IsNotExist(err) {
		t.Errorf("missing bulk should not write jobs file")
	}

	// 3. moves nothing under default refuse (no --force) -> exit 1, neither jobs nor goldfish.json written.
	refusedJobs := filepath.Join(tmp, "refused.jobs.jsonl")
	refusedGF := filepath.Join(tmp, "refused.jobs.goldfish.json")
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"plan", refuseNothingExp, "-o", refusedJobs, "--bulk", bulk, "--overrides-dir", ""}, &stdout, &stderr)
	if rc != 1 {
		t.Fatalf("refuse moves-nothing rc=%d, want 1; stderr=%s", rc, stderr.String())
	}
	if _, err := os.Stat(refusedJobs); !os.IsNotExist(err) {
		t.Errorf("refused run should not write jobs file")
	}
	if _, err := os.Stat(refusedGF); !os.IsNotExist(err) {
		t.Errorf("refused run should not write goldfish.json")
	}
	if !strings.Contains(stderr.String(), "goldfish: moves nothing") ||
		!strings.Contains(stderr.String(), "slot 38: Thought Vessel -> Mind Stone (source -> source)") ||
		!strings.Contains(stderr.String(), "closest misses:") ||
		!strings.Contains(stderr.String(), "refused:") ||
		!strings.Contains(stderr.String(), "--force") ||
		!strings.Contains(stderr.String(), "goldfish_screen: warn") {
		t.Errorf("unexpected refusal stderr:\n%s", stderr.String())
	}

	// 4. moves nothing with --force -> exit 0, jobs byte-identical to off, writes goldfish.json, prints warning.
	forcedJobs := filepath.Join(tmp, "forced.jobs.jsonl")
	forcedGF := filepath.Join(tmp, "forced.jobs.goldfish.json")
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"plan", refuseNothingExp, "-o", forcedJobs, "--bulk", bulk, "--overrides-dir", "", "--force"}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("--force rc=%d stderr=%s", rc, stderr.String())
	}
	forcedBytes, err := os.ReadFile(forcedJobs)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(forcedBytes, offNothingBytes) {
		t.Errorf("--force jobs differ from goldfish_screen: off jobs")
	}
	if _, err := os.Stat(forcedGF); err != nil {
		t.Errorf("--force should write %s: %v", forcedGF, err)
	}
	if !strings.Contains(stderr.String(), "warning:") || !strings.Contains(stderr.String(), "goldfish: moves nothing") {
		t.Errorf("expected warning and goldfish summary on --force stderr:\n%s", stderr.String())
	}

	// 5. moves nothing with goldfish_screen: warn -> exit 0, jobs byte-identical to off, writes goldfish.json.
	warnNothingExp := writePkgExp("pkg-nothing", nothingDeck, "warn")
	warnJobs := filepath.Join(tmp, "warn.jobs.jsonl")
	warnGF := filepath.Join(tmp, "warn.jobs.goldfish.json")
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"plan", warnNothingExp, "-o", warnJobs, "--bulk", bulk, "--overrides-dir", ""}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("warn rc=%d stderr=%s", rc, stderr.String())
	}
	warnBytes, err := os.ReadFile(warnJobs)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(warnBytes, offNothingBytes) {
		t.Errorf("warn jobs differ from goldfish_screen: off jobs")
	}
	if _, err := os.Stat(warnGF); err != nil {
		t.Errorf("warn should write %s: %v", warnGF, err)
	}
	if !strings.Contains(stderr.String(), "warning:") || !strings.Contains(stderr.String(), "goldfish: moves nothing") {
		t.Errorf("expected warning and goldfish summary on warn stderr:\n%s", stderr.String())
	}

	// 6. moves under default refuse -> exit 0, writes jobs & goldfish.json with schema_version 1 and binary ci95.
	movesExp := writePkgExp("pkg-moves", movesDeck, "")
	movesJobs := filepath.Join(tmp, "moves.jobs.jsonl")
	movesGF := filepath.Join(tmp, "moves.jobs.goldfish.json")
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"plan", movesExp, "-o", movesJobs, "--bulk", bulk, "--overrides-dir", ""}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("moves rc=%d stderr=%s", rc, stderr.String())
	}
	if !strings.Contains(stderr.String(), "goldfish: moves") ||
		!strings.Contains(stderr.String(), "slot 19: Island -> Propaganda (land -> plain)") ||
		!strings.Contains(stderr.String(), movesGF) {
		t.Errorf("unexpected moves stderr:\n%s", stderr.String())
	}
	gfBytes, err := os.ReadFile(movesGF)
	if err != nil {
		t.Fatalf("read %s: %v", movesGF, err)
	}
	var rep goldfish.Report
	if err := json.Unmarshal(gfBytes, &rep); err != nil {
		t.Fatalf("unmarshal goldfish.json: %v", err)
	}
	if rep.SchemaVersion != 1 || rep.Run.Games != 20000 || rep.Run.Seed != 1 || rep.Paired == nil {
		t.Errorf("unexpected goldfish.json header: schema=%d run=%+v paired=%v", rep.SchemaVersion, rep.Run, rep.Paired != nil)
	}
	if rep.Paired.SlotsDiffering != 1 || len(rep.Variants) != 2 {
		t.Errorf("unexpected paired/variants: slots_differing=%d variants=%d", rep.Paired.SlotsDiffering, len(rep.Variants))
	}
	if ci := rep.Paired.Binary["commander_by_5"].CI95; ci == [2]float64{} {
		t.Errorf("expected non-zero binary ci95 in goldfish.json, got %v", ci)
	}

	// 7. outside goldfish's view -> exit 0 (never refused), one-line goldfish summary, custom --goldfish-out works.
	outsideExp := writePkgExp("pkg-outside", outsideDeck, "")
	outsideJobs := filepath.Join(tmp, "outside.jobs.jsonl")
	customGF := filepath.Join(tmp, "custom", "report.json")
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"plan", outsideExp, "-o", outsideJobs, "--bulk", bulk, "--overrides-dir", "", "--goldfish-out", customGF}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("outside rc=%d stderr=%s", rc, stderr.String())
	}
	if !strings.Contains(stderr.String(), "goldfish: outside goldfish's view (report: "+customGF+")") {
		t.Errorf("expected one-line outside summary with custom path, got:\n%s", stderr.String())
	}
	if _, err := os.Stat(customGF); err != nil {
		t.Errorf("expected custom goldfish report at %s: %v", customGF, err)
	}
	if _, err := os.Stat(filepath.Join(tmp, "outside.jobs.goldfish.json")); !os.IsNotExist(err) {
		t.Errorf("default goldfish path should not be written when --goldfish-out is set")
	}

	// 8. jobs to stdout without --goldfish-out skips writing goldfish.json.
	stdout.Reset()
	stderr.Reset()
	rc = run([]string{"plan", outsideExp, "--bulk", bulk, "--overrides-dir", ""}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("stdout outside rc=%d stderr=%s", rc, stderr.String())
	}
	outsideFileBytes, err := os.ReadFile(outsideJobs)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stdout.Bytes(), outsideFileBytes) {
		t.Errorf("stdout jobs differ from -o jobs")
	}
	if strings.Contains(stderr.String(), "report:") {
		t.Errorf("stdout run without --goldfish-out should not report a goldfish.json file:\n%s", stderr.String())
	}
}
