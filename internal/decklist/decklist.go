package decklist

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Entry is a single card line in a Moxfield text export.
type Entry struct {
	Quantity int
	Name     string
	Line     int
}

// Deck is a parsed, validated 100-card Commander decklist.
type Deck struct {
	Name       string
	Source     string
	Commanders []Entry
	Main       []Entry
}

// MainCount returns the total number of cards in the library (main deck).
func (d *Deck) MainCount() int {
	total := 0
	for _, e := range d.Main {
		total += e.Quantity
	}
	return total
}

// CommanderCount returns the total number of cards in the command zone.
func (d *Deck) CommanderCount() int {
	total := 0
	for _, e := range d.Commanders {
		total += e.Quantity
	}
	return total
}

// TotalCount returns MainCount() + CommanderCount().
func (d *Deck) TotalCount() int {
	return d.MainCount() + d.CommanderCount()
}

type numberedLine struct {
	line int
	text string
}

var cardLineRE = regexp.MustCompile(`^(\d+)\s+(.+)$`)

// ParseFile reads and parses a Moxfield text decklist file.
func ParseFile(path string) (*Deck, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read decklist %s: %w", path, err)
	}
	base := filepath.Base(path)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	return Parse(string(raw), name, path)
}

// Parse parses a Moxfield text export into a validated 100-card Commander Deck.
// Rules:
//   - Blank lines separate blocks; the trailing block is the command zone (1 or 2 commanders).
//   - Blocks starting with "SIDEBOARD:" (case-insensitive) are dropped.
//   - Total card count (main + commanders) must equal 100.
func Parse(text, name, source string) (*Deck, error) {
	if source == "" {
		source = "<input>"
	}
	blocks := splitBlocks(text)
	if len(blocks) < 2 {
		return nil, fmt.Errorf("%s: expected main deck and commander blocks separated by blank lines", source)
	}

	cmdBlock := blocks[len(blocks)-1]
	if isSideboardHeader(cmdBlock[0].text) {
		return nil, fmt.Errorf("%s:%d: missing commander block after SIDEBOARD:", source, cmdBlock[0].line)
	}

	var mainLines []numberedLine
	for _, b := range blocks[:len(blocks)-1] {
		if isSideboardHeader(b[0].text) {
			continue
		}
		mainLines = append(mainLines, b...)
	}
	if len(mainLines) == 0 {
		return nil, fmt.Errorf("%s: empty main deck", source)
	}

	mainEntries, err := parseBlock(mainLines, source)
	if err != nil {
		return nil, err
	}
	cmdEntries, err := parseBlock(cmdBlock, source)
	if err != nil {
		return nil, err
	}

	d := &Deck{
		Name:       name,
		Source:     source,
		Commanders: cmdEntries,
		Main:       mainEntries,
	}

	if cc := d.CommanderCount(); cc < 1 || cc > 2 {
		return nil, fmt.Errorf("%s:%d: expected 1 or 2 commanders, got %d", source, cmdBlock[0].line, cc)
	}
	if d.TotalCount() != 100 {
		return nil, fmt.Errorf("%s: expected 100 cards total, got %d (main=%d, commander=%d)",
			source, d.TotalCount(), d.MainCount(), d.CommanderCount())
	}

	return d, nil
}

func splitBlocks(text string) [][]numberedLine {
	var blocks [][]numberedLine
	var current []numberedLine

	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed != "" {
			current = append(current, numberedLine{line: i + 1, text: trimmed})
		} else if len(current) > 0 {
			blocks = append(blocks, current)
			current = nil
		}
	}
	if len(current) > 0 {
		blocks = append(blocks, current)
	}
	return blocks
}

func isSideboardHeader(line string) bool {
	return strings.EqualFold(line, "SIDEBOARD:")
}

func parseBlock(lines []numberedLine, source string) ([]Entry, error) {
	entries := make([]Entry, 0, len(lines))
	for _, nl := range lines {
		m := cardLineRE.FindStringSubmatch(nl.text)
		if m == nil {
			return nil, fmt.Errorf("%s:%d: invalid card line: %q", source, nl.line, nl.text)
		}
		qty, err := strconv.Atoi(m[1])
		if err != nil || qty <= 0 {
			return nil, fmt.Errorf("%s:%d: quantity must be positive: %q", source, nl.line, nl.text)
		}
		cardName := strings.TrimSpace(m[2])
		entries = append(entries, Entry{
			Quantity: qty,
			Name:     cardName,
			Line:     nl.line,
		})
	}
	return entries, nil
}
