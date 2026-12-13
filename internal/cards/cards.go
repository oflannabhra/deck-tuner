package cards

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
)

// Card holds the Scryfall metadata needed by deck-tuner.
type Card struct {
	Name          string
	ScryfallID    string
	OracleID      string
	Layout        string
	Faces         []string
	TypeLine      string
	ManaValue     float64
	ColorIdentity []string
	Basic         bool

	// Rules text, for simulators that read card behaviour (goldfish). deck
	// output does not use these.
	ManaCost     string   // top-level mana_cost ("" on most double-faced cards)
	OracleText   string   // top-level oracle_text ("" on most double-faced cards)
	ProducedMana []string // Scryfall produced_mana (W U B R G C), any face
	FaceDetails  []Face   // per-face rules text; empty for single-face cards
}

// Face is one face of a multi-face card.
type Face struct {
	Name       string
	TypeLine   string
	ManaCost   string
	OracleText string
}

// FrontFace returns the name of the card's front face (or Name for single-face cards).
func (c *Card) FrontFace() string {
	if len(c.Faces) > 0 {
		return c.Faces[0]
	}
	return c.Name
}

// IsLand reports whether the card can be played as a land (its front face is a Land,
// or it is a modal double-faced card with a Land face).
func (c *Card) IsLand() bool {
	faces := strings.Split(c.TypeLine, "//")
	if len(faces) == 0 {
		return false
	}
	if typeLineHasWord(faces[0], "Land") {
		return true
	}
	if c.Layout == "modal_dfc" {
		for _, f := range faces[1:] {
			if typeLineHasWord(f, "Land") {
				return true
			}
		}
	}
	return false
}

// NotFoundError is returned when a card name cannot be resolved against the index.
type NotFoundError struct {
	Query string
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("card not found: %q", e.Query)
}

// AmbiguousError is returned when a face or case-folded name matches multiple oracle cards.
type AmbiguousError struct {
	Query      string
	Candidates []string
}

func (e *AmbiguousError) Error() string {
	return fmt.Sprintf("ambiguous card name %q: matches %s", e.Query, strings.Join(e.Candidates, "; "))
}

// Index holds indexed Scryfall oracle cards for fast name resolution.
type Index struct {
	cards     []*Card
	exact     map[string]*Card
	exactFold map[string][]*Card
	faceFold  map[string][]*Card
}

// Len returns the number of paper-legal oracle cards indexed.
func (idx *Index) Len() int {
	return len(idx.cards)
}

// All returns the indexed cards in file order. Callers must not modify them.
func (idx *Index) All() []*Card {
	return idx.cards
}

var skipLayouts = map[string]bool{
	"art_series":         true,
	"token":              true,
	"double_faced_token": true,
	"emblem":             true,
	"planar":             true,
	"scheme":             true,
	"vanguard":           true,
	"front_card":         true,
	"reversible_card":    true,
}

var paperFormats = []string{
	"vintage",
	"legacy",
	"commander",
	"modern",
	"pioneer",
	"standard",
	"pauper",
	"oathbreaker",
	"duel",
	"premodern",
	"oldschool",
	"predh",
}

type rawCard struct {
	Name          string            `json:"name"`
	ID            string            `json:"id"`
	OracleID      string            `json:"oracle_id"`
	Layout        string            `json:"layout"`
	TypeLine      string            `json:"type_line"`
	CMC           float64           `json:"cmc"`
	ColorIdentity []string          `json:"color_identity"`
	ManaCost      string            `json:"mana_cost"`
	OracleText    string            `json:"oracle_text"`
	ProducedMana  []string          `json:"produced_mana"`
	Games         []string          `json:"games"`
	Legalities    map[string]string `json:"legalities"`
	CardFaces     []rawCardFace     `json:"card_faces"`
}

type rawCardFace struct {
	Name       string `json:"name"`
	TypeLine   string `json:"type_line"`
	ManaCost   string `json:"mana_cost"`
	OracleText string `json:"oracle_text"`
}

// Load stream-decodes a Scryfall oracle-cards bulk file (gzipped .jsonl.gz or plain .jsonl)
// and builds a name resolution index.
func Load(path string) (*Index, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open card data %s: %w", path, err)
	}
	defer f.Close()
	return LoadReader(f)
}

// LoadReader stream-decodes Scryfall JSON lines (plain or gzipped) from r.
func LoadReader(r io.Reader) (*Index, error) {
	br := bufio.NewReaderSize(r, 256*1024)
	magic, err := br.Peek(2)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return nil, fmt.Errorf("peek card data: %w", err)
	}

	var stream io.Reader = br
	if len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, fmt.Errorf("open gzip stream: %w", err)
		}
		defer gz.Close()
		stream = gz
	}

	idx := &Index{
		exact:     make(map[string]*Card, 32768),
		exactFold: make(map[string][]*Card, 32768),
		faceFold:  make(map[string][]*Card, 4096),
	}

	lr := bufio.NewReaderSize(stream, 256*1024)
	lineNum := 0
	for {
		line, readErr := lr.ReadBytes('\n')
		lineNum++
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var rc rawCard
			if err := json.Unmarshal(trimmed, &rc); err != nil {
				return nil, fmt.Errorf("decode card JSON line %d: %w", lineNum, err)
			}
			if shouldIndex(&rc) {
				idx.add(toCard(&rc))
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, fmt.Errorf("read card data line %d: %w", lineNum, readErr)
		}
	}

	return idx, nil
}

func shouldIndex(rc *rawCard) bool {
	if rc.Name == "" || skipLayouts[rc.Layout] {
		return false
	}
	if !slices.Contains(rc.Games, "paper") {
		return false
	}
	for _, format := range paperFormats {
		switch rc.Legalities[format] {
		case "legal", "restricted", "banned":
			return true
		}
	}
	return false
}

func toCard(rc *rawCard) *Card {
	var faces []string
	var details []Face
	if len(rc.CardFaces) > 0 {
		faces = make([]string, 0, len(rc.CardFaces))
		details = make([]Face, 0, len(rc.CardFaces))
		for _, f := range rc.CardFaces {
			if f.Name != "" {
				faces = append(faces, f.Name)
			}
			details = append(details, Face{Name: f.Name, TypeLine: f.TypeLine, ManaCost: f.ManaCost, OracleText: f.OracleText})
		}
	}
	if len(faces) == 0 {
		faces = []string{rc.Name}
	}

	typeLine := rc.TypeLine
	if typeLine == "" && len(rc.CardFaces) > 0 {
		parts := make([]string, 0, len(rc.CardFaces))
		for _, f := range rc.CardFaces {
			if f.TypeLine != "" {
				parts = append(parts, f.TypeLine)
			}
		}
		typeLine = strings.Join(parts, " // ")
	}

	ci := make([]string, len(rc.ColorIdentity))
	copy(ci, rc.ColorIdentity)

	frontType := strings.Split(typeLine, "//")[0]
	basic := typeLineHasWord(frontType, "Basic") && typeLineHasWord(frontType, "Land")

	return &Card{
		Name:          rc.Name,
		ScryfallID:    rc.ID,
		OracleID:      rc.OracleID,
		Layout:        rc.Layout,
		Faces:         faces,
		TypeLine:      typeLine,
		ManaValue:     rc.CMC,
		ColorIdentity: ci,
		Basic:         basic,
		ManaCost:      rc.ManaCost,
		OracleText:    rc.OracleText,
		ProducedMana:  slices.Clone(rc.ProducedMana),
		FaceDetails:   details,
	}
}

func typeLineHasWord(faceTypeLine, word string) bool {
	mainTypes := strings.Split(faceTypeLine, "—")[0]
	for _, tok := range strings.Fields(mainTypes) {
		if tok == word {
			return true
		}
	}
	return false
}

func (idx *Index) add(c *Card) {
	idx.cards = append(idx.cards, c)
	if _, exists := idx.exact[c.Name]; !exists {
		idx.exact[c.Name] = c
	}
	foldName := foldKey(c.Name)
	idx.exactFold[foldName] = appendUniqueCard(idx.exactFold[foldName], c)

	if len(c.Faces) > 1 {
		for _, face := range c.Faces {
			fk := foldKey(face)
			idx.faceFold[fk] = appendUniqueCard(idx.faceFold[fk], c)
		}
	}
}

func appendUniqueCard(list []*Card, c *Card) []*Card {
	for _, existing := range list {
		if existing.OracleID != "" && existing.OracleID == c.OracleID {
			return list
		}
		if existing.Name == c.Name {
			return list
		}
	}
	return append(list, c)
}

func foldKey(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

var singleSlashRE = regexp.MustCompile(`\s*/\s*`)

// NormalizeSlashes rewrites Moxfield single-slash split syntax (A/B or A / B)
// into Scryfall's "A // B", leaving names that already contain " // " untouched.
func NormalizeSlashes(name string) string {
	if strings.Contains(name, " // ") || !strings.Contains(name, "/") {
		return name
	}
	return singleSlashRE.ReplaceAllString(name, " // ")
}

// Resolve looks up a card name in Moxfield or Scryfall form:
// full name (exact or case-folded), single-slash A/B form, or single face name.
// Exact full-name matches take precedence over face-name matches.
// Returns *AmbiguousError if multiple oracle cards share the matched name,
// or *NotFoundError if no oracle card matches.
func (idx *Index) Resolve(name string) (*Card, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, &NotFoundError{Query: name}
	}

	if c, err := idx.lookupExact(trimmed, name); c != nil || err != nil {
		return c, err
	}

	if norm := NormalizeSlashes(trimmed); norm != trimmed {
		if c, err := idx.lookupExact(norm, name); c != nil || err != nil {
			return c, err
		}
	}

	matches := idx.faceFold[foldKey(trimmed)]
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return nil, &NotFoundError{Query: name}
	default:
		return nil, newAmbiguousError(name, matches)
	}
}

func (idx *Index) lookupExact(query, orig string) (*Card, error) {
	if c, ok := idx.exact[query]; ok {
		matches := idx.exactFold[foldKey(query)]
		if len(matches) > 1 {
			return nil, newAmbiguousError(orig, matches)
		}
		return c, nil
	}
	matches := idx.exactFold[foldKey(query)]
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return nil, nil
	default:
		return nil, newAmbiguousError(orig, matches)
	}
}

func newAmbiguousError(query string, matches []*Card) *AmbiguousError {
	names := make([]string, len(matches))
	for i, c := range matches {
		names[i] = c.Name
	}
	slices.Sort(names)
	return &AmbiguousError{Query: query, Candidates: names}
}
