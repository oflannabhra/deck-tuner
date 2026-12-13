package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oflannabhra/deck-tuner/internal/events"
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
