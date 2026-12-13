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

	"github.com/oflannabhra/deck-tuner/internal/deckjson"
	"github.com/oflannabhra/deck-tuner/internal/events"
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
