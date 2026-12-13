package dck

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/oflannabhra/deck-tuner/internal/deckjson"
)

// frontFaceLayouts are Scryfall layouts for which .dck files use the front face name only.
var frontFaceLayouts = map[string]bool{
	"transform": true,
	"modal_dfc": true,
	"adventure": true,
	"flip":      true,
	"meld":      true,
}

// CardName returns the card name formatted for .dck files:
// front face for transform, modal_dfc, adventure, flip, and meld layouts;
// full Scryfall name ("A // B" for split/aftermath/rooms) for all other layouts.
func CardName(c deckjson.Card) string {
	if frontFaceLayouts[c.Layout] && len(c.Faces) > 0 {
		return c.Faces[0]
	}
	return c.Name
}

// Format renders a DeckJSON into .dck text.
// Duplicate cards (such as basic lands) are aggregated in first-appearance order.
func Format(d *deckjson.DeckJSON) string {
	var b strings.Builder
	b.WriteString("[metadata]\n")
	fmt.Fprintf(&b, "Name=%s\n", d.Name)
	b.WriteString("[Commander]\n")
	writeAggregated(&b, d.Commanders)
	b.WriteString("[Main]\n")
	writeAggregated(&b, d.Cards)
	return b.String()
}

// WriteFile writes the formatted .dck file to path, creating parent directories as needed.
func WriteFile(path string, d *deckjson.DeckJSON) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create output dir %s: %w", dir, err)
		}
	}
	if err := os.WriteFile(path, []byte(Format(d)), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func writeAggregated(b *strings.Builder, list []deckjson.Card) {
	type entry struct {
		name  string
		count int
	}
	var order []entry
	pos := make(map[string]int, len(list))
	for _, c := range list {
		name := CardName(c)
		if i, ok := pos[name]; ok {
			order[i].count++
		} else {
			pos[name] = len(order)
			order = append(order, entry{name: name, count: 1})
		}
	}
	for _, e := range order {
		fmt.Fprintf(b, "%d %s\n", e.count, e.name)
	}
}
