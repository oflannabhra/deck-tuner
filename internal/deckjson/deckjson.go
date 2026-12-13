package deckjson

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/oflannabhra/deck-tuner/internal/cards"
	"github.com/oflannabhra/deck-tuner/internal/decklist"
	"github.com/oflannabhra/deck-tuner/internal/gameplan"
)

// SchemaVersion is the deck.json schema version emitted by this package.
const SchemaVersion = 1

// DeckJSON is the schema-1 representation of a normalised Commander deck.
type DeckJSON struct {
	SchemaVersion int          `json:"schema_version"`
	Name          string       `json:"name"`
	Source        SourceMeta   `json:"source"`
	CardData      CardDataMeta `json:"card_data"`
	Gameplan      *GameplanRef `json:"gameplan"`
	Commanders    []Card       `json:"commanders"`
	Cards         []Card       `json:"cards"`
	Unresolved    []string     `json:"unresolved"`
}

// SourceMeta records the source decklist file path and content hash.
type SourceMeta struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// CardDataMeta records the Scryfall bulk dataset used for resolution.
type CardDataMeta struct {
	Source    string `json:"source"`
	BulkType  string `json:"bulk_type"`
	UpdatedAt string `json:"updated_at"`
}

// GameplanRef links a deck.json to the validated game-plan file used for tags.
type GameplanRef struct {
	Path          string `json:"path"`
	SchemaVersion int    `json:"schema_version"`
}

// Card is a single resolved card in commanders (Slot == 0, omitted) or library cards (Slot 1..N).
type Card struct {
	Slot          int               `json:"slot,omitempty"`
	Name          string            `json:"name"`
	ScryfallID    string            `json:"scryfall_id"`
	OracleID      string            `json:"oracle_id"`
	Layout        string            `json:"layout"`
	Faces         []string          `json:"faces"`
	TypeLine      string            `json:"type_line"`
	ManaValue     float64           `json:"mana_value"`
	ColorIdentity []string          `json:"color_identity"`
	Basic         bool              `json:"basic"`
	Groups        []string          `json:"groups"`
	Roles         []string          `json:"roles"`
	RoleSource    map[string]string `json:"role_source"`
}

// BuildOptions configures building a DeckJSON from a parsed decklist.
type BuildOptions struct {
	SourcePath  string
	SourceBytes []byte
	CardData    CardDataMeta
	Plan        *gameplan.Plan
	PlanPath    string
	Base        *DeckJSON
}

// BuildResult holds the generated DeckJSON plus diagnostic details from building and validation.
type BuildResult struct {
	Deck             *DeckJSON
	UnresolvedDetail []string
	PlanValidation   *gameplan.ValidationResult
}

// Build resolves every card in dl against idx, assigns library slots (preserving surviving
// slots from opts.Base if provided), validates opts.Plan if provided, and annotates groups/roles.
func Build(dl *decklist.Deck, idx *cards.Index, opts BuildOptions) (*BuildResult, error) {
	if dl == nil {
		return nil, fmt.Errorf("decklist is nil")
	}
	if idx == nil {
		return nil, fmt.Errorf("card index is nil")
	}

	sourcePath := opts.SourcePath
	if sourcePath == "" {
		sourcePath = dl.Source
	}
	sum := sha256.Sum256(opts.SourceBytes)

	cardData := opts.CardData
	if cardData.Source == "" {
		cardData.Source = "scryfall"
	}
	if cardData.BulkType == "" {
		cardData.BulkType = "oracle_cards"
	}

	out := &DeckJSON{
		SchemaVersion: SchemaVersion,
		Name:          dl.Name,
		Source: SourceMeta{
			Path:   filepath.ToSlash(filepath.Clean(sourcePath)),
			SHA256: hex.EncodeToString(sum[:]),
		},
		CardData:   cardData,
		Commanders: make([]Card, 0, dl.CommanderCount()),
		Cards:      make([]Card, 0, dl.MainCount()),
		Unresolved: []string{},
	}

	res := &BuildResult{Deck: out}
	unresolvedSeen := map[string]bool{}
	recordUnresolved := func(name string, line int, err error) {
		if !unresolvedSeen[name] {
			unresolvedSeen[name] = true
			out.Unresolved = append(out.Unresolved, name)
		}
		res.UnresolvedDetail = append(res.UnresolvedDetail, fmt.Sprintf("%s:%d: %v", sourcePath, line, err))
	}

	// Resolve commanders (no slot).
	var cmdResolved []*cards.Card
	for _, entry := range dl.Commanders {
		c, err := idx.Resolve(entry.Name)
		if err != nil {
			recordUnresolved(entry.Name, entry.Line, err)
			continue
		}
		for i := 0; i < entry.Quantity; i++ {
			cmdResolved = append(cmdResolved, c)
		}
	}

	// Resolve library cards in list order, expanding quantities into physical slots.
	var mainResolved []*cards.Card
	for _, entry := range dl.Main {
		c, err := idx.Resolve(entry.Name)
		if err != nil {
			recordUnresolved(entry.Name, entry.Line, err)
			continue
		}
		for i := 0; i < entry.Quantity; i++ {
			mainResolved = append(mainResolved, c)
		}
	}

	// Assign slots for library cards (1..N), preserving base slots copy-by-copy by oracle_id.
	slots := assignSlots(mainResolved, opts.Base)

	for _, c := range cmdResolved {
		out.Commanders = append(out.Commanders, newCard(0, c))
	}
	for i, c := range mainResolved {
		out.Cards = append(out.Cards, newCard(slots[i], c))
	}
	slices.SortFunc(out.Cards, func(a, b Card) int {
		return a.Slot - b.Slot
	})

	// Validate gameplan against the resolved deck if provided and all cards resolved.
	if opts.Plan != nil {
		planPath := opts.PlanPath
		if planPath == "" {
			planPath = opts.Plan.Path
		}
		out.Gameplan = &GameplanRef{
			Path:          filepath.ToSlash(filepath.Clean(planPath)),
			SchemaVersion: opts.Plan.SchemaVersion,
		}
		if len(out.Unresolved) == 0 {
			deckCards := make([]gameplan.DeckCard, 0, len(out.Commanders)+len(out.Cards))
			for _, c := range out.Commanders {
				deckCards = append(deckCards, gameplan.DeckCard{
					Name:        c.Name,
					Faces:       c.Faces,
					OracleID:    c.OracleID,
					IsCommander: true,
				})
			}
			for _, c := range out.Cards {
				deckCards = append(deckCards, gameplan.DeckCard{
					Name:        c.Name,
					Faces:       c.Faces,
					OracleID:    c.OracleID,
					IsCommander: false,
				})
			}
			res.PlanValidation = opts.Plan.Validate(deckCards)
		}
	}

	// Annotate groups, roles, and role_source on commanders and library cards.
	annotateCards(out.Commanders, cmdResolved, opts.Plan, true)
	// Map slot -> *cards.Card for IsLand check after sorting out.Cards by slot.
	bySlot := make(map[int]*cards.Card, len(mainResolved))
	for i, c := range mainResolved {
		bySlot[slots[i]] = c
	}
	sortedResolved := make([]*cards.Card, len(out.Cards))
	for i, c := range out.Cards {
		sortedResolved[i] = bySlot[c.Slot]
	}
	annotateCards(out.Cards, sortedResolved, opts.Plan, false)

	return res, nil
}

func assignSlots(mainCards []*cards.Card, base *DeckJSON) []int {
	n := len(mainCards)
	slots := make([]int, n)
	if base == nil {
		for i := range slots {
			slots[i] = i + 1
		}
		return slots
	}

	// Build ascending slot queues per oracle_id from base.
	baseSorted := make([]Card, len(base.Cards))
	copy(baseSorted, base.Cards)
	slices.SortFunc(baseSorted, func(a, b Card) int {
		return a.Slot - b.Slot
	})

	queues := make(map[string][]int, len(baseSorted))
	for _, bc := range baseSorted {
		if bc.Slot >= 1 && bc.Slot <= n && bc.OracleID != "" {
			queues[bc.OracleID] = append(queues[bc.OracleID], bc.Slot)
		}
	}

	used := make([]bool, n+1)
	var unassigned []int
	for i, c := range mainCards {
		q := queues[c.OracleID]
		if len(q) > 0 {
			s := q[0]
			queues[c.OracleID] = q[1:]
			slots[i] = s
			used[s] = true
		} else {
			unassigned = append(unassigned, i)
		}
	}

	// Assign freed slots in ascending order to new cards in list order.
	nextFree := 1
	for _, idx := range unassigned {
		for nextFree <= n && used[nextFree] {
			nextFree++
		}
		slots[idx] = nextFree
		used[nextFree] = true
		nextFree++
	}
	return slots
}

func newCard(slot int, c *cards.Card) Card {
	faces := make([]string, len(c.Faces))
	copy(faces, c.Faces)
	ci := make([]string, len(c.ColorIdentity))
	copy(ci, c.ColorIdentity)
	return Card{
		Slot:          slot,
		Name:          c.Name,
		ScryfallID:    c.ScryfallID,
		OracleID:      c.OracleID,
		Layout:        c.Layout,
		Faces:         faces,
		TypeLine:      c.TypeLine,
		ManaValue:     c.ManaValue,
		ColorIdentity: ci,
		Basic:         c.Basic,
		Groups:        []string{},
		Roles:         []string{},
		RoleSource:    map[string]string{},
	}
}

func annotateCards(dst []Card, src []*cards.Card, plan *gameplan.Plan, isCommander bool) {
	for i := range dst {
		c := &dst[i]
		sc := src[i]
		roleSource := map[string]string{}
		if plan != nil {
			groups, roles := plan.CardAnnotations(gameplan.DeckCard{
				Name:        c.Name,
				Faces:       c.Faces,
				OracleID:    c.OracleID,
				IsCommander: isCommander,
			})
			c.Groups = groups
			for _, r := range roles {
				if r == "utility_land" && !sc.IsLand() {
					continue
				}
				roleSource[r] = "gameplan"
			}
		}
		if sc.IsLand() {
			if _, exists := roleSource["land"]; !exists {
				roleSource["land"] = "type_line"
			}
		}
		roles := make([]string, 0, len(roleSource))
		for r := range roleSource {
			roles = append(roles, r)
		}
		slices.Sort(roles)
		c.Roles = roles
		c.RoleSource = roleSource
	}
}

// Marshal encodes DeckJSON as deterministic 2-space indented UTF-8 JSON with a trailing newline.
func (d *DeckJSON) Marshal() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(d); err != nil {
		return nil, fmt.Errorf("marshal deck.json: %w", err)
	}
	return buf.Bytes(), nil
}

// WriteFile writes DeckJSON to path, creating parent directories as needed.
func (d *DeckJSON) WriteFile(path string) error {
	data, err := d.Marshal()
	if err != nil {
		return err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create output dir %s: %w", dir, err)
		}
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// LoadFile reads and decodes a schema-1 deck.json file.
func LoadFile(path string) (*DeckJSON, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var d DeckJSON
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	if d.SchemaVersion != SchemaVersion {
		return nil, fmt.Errorf("%s: unsupported schema_version %d (want %d)", path, d.SchemaVersion, SchemaVersion)
	}
	return &d, nil
}
