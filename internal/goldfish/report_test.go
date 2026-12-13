package goldfish

import (
	"bytes"
	"strings"
	"testing"
)

func TestBinaryDiffCI95(t *testing.T) {
	// Hand-worked example: a_only = 120, b_only = 340, n = 10000.
	// diff = (340 - 120) / 10000 = 0.022
	// v    = 120 + 340 - 220^2 / 10000 = 460 - 4.84 = 455.16
	// se   = sqrt(455.16) / 10000 = 0.0021334479...
	// 1.96 * se = 0.0041815579...
	// ci95 = [0.017818..., 0.026181...] -> rounded to 4 decimals: [0.0178, 0.0262]
	got := binaryDiff(120, 340, 10000)
	want := BinaryDiff{
		AOnly: 120,
		BOnly: 340,
		Diff:  0.022,
		CI95:  [2]float64{0.0178, 0.0262},
	}
	if got != want {
		t.Fatalf("binaryDiff(120, 340, 10000) = %+v, want %+v", got, want)
	}

	// Symmetric negative difference.
	neg := binaryDiff(340, 120, 10000)
	wantNeg := BinaryDiff{
		AOnly: 340,
		BOnly: 120,
		Diff:  -0.022,
		CI95:  [2]float64{-0.0262, -0.0178},
	}
	if neg != wantNeg {
		t.Fatalf("binaryDiff(340, 120, 10000) = %+v, want %+v", neg, wantNeg)
	}

	// Zero discordant pairs.
	zero := binaryDiff(0, 0, 10000)
	if zero.Diff != 0 || zero.CI95 != [2]float64{0, 0} {
		t.Fatalf("binaryDiff(0, 0, 10000) = %+v, want zero diff and CI", zero)
	}

	// All pairs discordant in one direction: variance is 0, no NaN.
	allB := binaryDiff(0, 100, 100)
	if allB.Diff != 1 || allB.CI95 != [2]float64{1, 1} {
		t.Fatalf("binaryDiff(0, 100, 100) = %+v, want diff=1 ci95=[1,1]", allB)
	}

	// Empty sample.
	empty := binaryDiff(0, 0, 0)
	if empty != (BinaryDiff{}) {
		t.Fatalf("binaryDiff(0, 0, 0) = %+v, want zero struct", empty)
	}
}

func TestPairedBinaryCI95AndText(t *testing.T) {
	const n = 10000
	ra := make([]GameRecord, n)
	rb := make([]GameRecord, n)
	for i := 0; i < n; i++ {
		ra[i] = GameRecord{Turns: make([]TurnRecord, 10)}
		rb[i] = GameRecord{Turns: make([]TurnRecord, 10)}
	}
	// Make flood true for A only in 120 games, and B only in 340 games.
	for i := 0; i < 120; i++ {
		ra[i].Flood = true
	}
	for i := 120; i < 120+340; i++ {
		rb[i].Flood = true
	}
	// And true in both for another 500 games (concordant pairs should not affect diff or se).
	for i := 500; i < 1000; i++ {
		ra[i].Flood = true
		rb[i].Flood = true
	}

	a := deckOf("a", []*Profile{plains()})
	b := deckOf("b", []*Profile{island()})
	rep, _ := BuildReport([]*Deck{a, b}, [][]GameRecord{ra, rb}, RunInfo{Games: n, Seed: 1, Turns: 10}, CardData{})
	if rep.SchemaVersion != 1 {
		t.Fatalf("SchemaVersion = %d, want 1", rep.SchemaVersion)
	}
	flood := rep.Paired.Binary["flood"]
	want := BinaryDiff{AOnly: 120, BOnly: 340, Diff: 0.022, CI95: [2]float64{0.0178, 0.0262}}
	if flood != want {
		t.Fatalf("paired flood = %+v, want %+v", flood, want)
	}

	var buf bytes.Buffer
	rep.WriteText(&buf)
	text := buf.String()
	wantSub := "flood                    +2.20%  [+1.78%, +2.62%]  (A only 120, B only 340)"
	if !strings.Contains(text, wantSub) {
		t.Errorf("WriteText output missing binary CI95 line %q:\n%s", wantSub, text)
	}
}
