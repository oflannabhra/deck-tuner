package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
