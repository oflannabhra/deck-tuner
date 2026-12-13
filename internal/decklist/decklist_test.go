package decklist

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePartnerPairFixture(t *testing.T) {
	d, err := ParseFile(filepath.Join("testdata", "partner-pair.txt"))
	if err != nil {
		t.Fatalf("ParseFile partner-pair.txt: %v", err)
	}
	if d.Name != "partner-pair" {
		t.Errorf("Name = %q, want %q", d.Name, "partner-pair")
	}
	if d.CommanderCount() != 2 {
		t.Errorf("CommanderCount = %d, want 2", d.CommanderCount())
	}
	if d.MainCount() != 98 {
		t.Errorf("MainCount = %d, want 98", d.MainCount())
	}
	if d.TotalCount() != 100 {
		t.Errorf("TotalCount = %d, want 100", d.TotalCount())
	}
	if len(d.Commanders) != 2 ||
		d.Commanders[0].Name != "Thrasios, Triton Hero" ||
		d.Commanders[1].Name != "Tymna the Weaver" {
		t.Errorf("Commanders = %+v", d.Commanders)
	}
	for _, e := range d.Main {
		if e.Name == "Demonic Tutor" || e.Name == "Vampiric Tutor" {
			t.Errorf("sideboard card %q leaked into main deck", e.Name)
		}
	}
}

func TestParseNinetyNineCardsFails(t *testing.T) {
	path := filepath.Join("testdata", "ninety-nine-cards.txt")
	_, err := ParseFile(path)
	if err == nil {
		t.Fatal("expected error for 99-card deck")
	}
	msg := err.Error()
	if !strings.Contains(msg, "ninety-nine-cards.txt") || !strings.Contains(msg, "99") || !strings.Contains(msg, "100") {
		t.Errorf("error %q should mention filename, 99, and 100", msg)
	}
}

func TestParseErrorsIncludeFileAndLine(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantSub  string
		wantLine string
	}{
		{
			name:     "bad card line",
			input:    "1 Sol Ring\nnot a card\n97 Plains\n\n1 Giada, Font of Hope\n",
			wantSub:  "invalid card line",
			wantLine: "test.txt:2:",
		},
		{
			name:     "zero quantity",
			input:    "0 Sol Ring\n99 Plains\n\n1 Giada, Font of Hope\n",
			wantSub:  "quantity must be positive",
			wantLine: "test.txt:1:",
		},
		{
			name:     "trailing sideboard without commander",
			input:    "99 Plains\n\nSIDEBOARD:\n1 Sol Ring\n",
			wantSub:  "missing commander block",
			wantLine: "test.txt:3:",
		},
		{
			name:     "three commanders",
			input:    "97 Plains\n\n1 A\n1 B\n1 C\n",
			wantSub:  "expected 1 or 2 commanders",
			wantLine: "test.txt:3:",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.input, "test", "test.txt")
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			msg := err.Error()
			if !strings.Contains(msg, tc.wantLine) {
				t.Errorf("error %q missing file:line %q", msg, tc.wantLine)
			}
			if !strings.Contains(msg, tc.wantSub) {
				t.Errorf("error %q missing %q", msg, tc.wantSub)
			}
		})
	}
}

func TestParseAllRealDecks(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "decks", "*.txt"))
	if err != nil {
		t.Fatalf("glob decks: %v", err)
	}
	if len(paths) != 6 {
		t.Fatalf("expected 6 deck files, found %d", len(paths))
	}
	for _, p := range paths {
		d, err := ParseFile(p)
		if err != nil {
			t.Errorf("ParseFile(%s): %v", p, err)
			continue
		}
		if d.TotalCount() != 100 {
			t.Errorf("%s: TotalCount = %d, want 100", p, d.TotalCount())
		}
		if d.CommanderCount() != 1 {
			t.Errorf("%s: CommanderCount = %d, want 1", p, d.CommanderCount())
		}
	}
}
