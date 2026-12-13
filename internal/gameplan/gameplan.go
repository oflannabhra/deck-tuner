package gameplan

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/oflannabhra/deck-tuner/internal/cards"
	"go.yaml.in/yaml/v3"
)

// SchemaVersion is the supported game-plan schema version.
const SchemaVersion = 1

// Fixed role vocabulary (schema 1).
var ValidRoles = []string{
	"counter",
	"defence",
	"draw",
	"engine",
	"land",
	"protection",
	"ramp",
	"removal",
	"threat",
	"utility_land",
	"wipe",
}

var validRoleSet = func() map[string]bool {
	m := make(map[string]bool, len(ValidRoles))
	for _, r := range ValidRoles {
		m[r] = true
	}
	return m
}()

// Fixed milestone check kinds (schema 1).
var ValidCheckKinds = []string{
	"cast",
	"counters_on_battlefield",
	"creatures_on_battlefield",
	"on_battlefield",
	"rate",
	"recovery_rounds",
	"spells_cast_in_one_own_turn",
	"survives",
	"together",
}

var validCheckKindSet = func() map[string]bool {
	m := make(map[string]bool, len(ValidCheckKinds))
	for _, k := range ValidCheckKinds {
		m[k] = true
	}
	return m
}()

// Plan represents a parsed game-plan YAML file.
type Plan struct {
	Path          string
	SchemaVersion int
	Deck          string
	Commanders    []string
	Faces         map[string]string
	Summary       string
	Variants      string
	Groups        map[string][]string
	GroupOrder    []string
	Roles         map[string][]string
	RoleOrder     []string
	Milestones    []Milestone
	WinRoutes     *WinRoutes
	Weaknesses    []Weakness
	PilotLimits   *PilotLimits
}

// Milestone represents a single game-plan milestone.
type Milestone struct {
	ID          string
	What        string
	CheckKind   string
	Check       *yaml.Node
	Opportunity string
	Also        *yaml.Node
}

// WinRoutes holds intended and fallback win-route labels.
type WinRoutes struct {
	Intended []string `yaml:"intended"`
	Fallback []string `yaml:"fallback"`
}

// Weakness holds a deck weakness and its diagnostic signal.
type Weakness struct {
	ID     string `yaml:"id"`
	Signal string `yaml:"signal"`
}

// PilotLimits holds known pilot-audit card lists.
type PilotLimits struct {
	Flagged       []string `yaml:"flagged"`
	FlaggedRandom []string `yaml:"flagged_random"`
	NeverCast     []string `yaml:"never_cast"`
	Note          string   `yaml:"note"`
}

// DeckCard is the minimal card metadata needed to validate a game plan against a deck.
type DeckCard struct {
	Name        string
	Faces       []string
	OracleID    string
	IsCommander bool
}

// ValidationResult collects validation errors, warnings, and discovered event names.
type ValidationResult struct {
	Errors   []string
	Warnings []string
	Events   []string
}

// Valid reports whether validation found zero errors.
func (r *ValidationResult) Valid() bool {
	return len(r.Errors) == 0
}

// LoadFile reads and parses a game-plan YAML file.
func LoadFile(path string) (*Plan, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read game plan %s: %w", path, err)
	}
	return Parse(raw, path)
}

// Parse parses game-plan YAML bytes into a Plan.
func Parse(data []byte, path string) (*Plan, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse YAML %s: %w", path, err)
	}
	if doc.Kind == 0 || len(doc.Content) == 0 {
		return nil, fmt.Errorf("%s: empty game plan", path)
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: top-level YAML value must be a mapping", path)
	}

	p := &Plan{
		Path:   path,
		Faces:  map[string]string{},
		Groups: map[string][]string{},
		Roles:  map[string][]string{},
	}

	for i := 0; i+1 < len(root.Content); i += 2 {
		key := root.Content[i].Value
		val := root.Content[i+1]

		switch key {
		case "schema_version":
			if err := val.Decode(&p.SchemaVersion); err != nil {
				return nil, fmt.Errorf("%s: schema_version: %w", path, err)
			}
		case "deck":
			if err := val.Decode(&p.Deck); err != nil {
				return nil, fmt.Errorf("%s: deck: %w", path, err)
			}
		case "commander":
			cmds, err := decodeStringOrSlice(val)
			if err != nil {
				return nil, fmt.Errorf("%s: commander: %w", path, err)
			}
			p.Commanders = cmds
		case "faces":
			if err := val.Decode(&p.Faces); err != nil {
				return nil, fmt.Errorf("%s: faces: %w", path, err)
			}
		case "summary":
			if err := val.Decode(&p.Summary); err != nil {
				return nil, fmt.Errorf("%s: summary: %w", path, err)
			}
		case "variants":
			if err := val.Decode(&p.Variants); err != nil {
				return nil, fmt.Errorf("%s: variants: %w", path, err)
			}
		case "groups":
			if val.Kind != yaml.MappingNode {
				return nil, fmt.Errorf("%s: groups must be a mapping", path)
			}
			for j := 0; j+1 < len(val.Content); j += 2 {
				gName := val.Content[j].Value
				gVal := val.Content[j+1]
				var members []string
				if err := gVal.Decode(&members); err != nil {
					return nil, fmt.Errorf("%s: groups.%s: %w", path, gName, err)
				}
				p.GroupOrder = append(p.GroupOrder, gName)
				p.Groups[gName] = members
			}
		case "roles":
			if val.Kind != yaml.MappingNode {
				return nil, fmt.Errorf("%s: roles must be a mapping", path)
			}
			for j := 0; j+1 < len(val.Content); j += 2 {
				gName := val.Content[j].Value
				rVal := val.Content[j+1]
				tags, err := decodeStringOrSlice(rVal)
				if err != nil {
					return nil, fmt.Errorf("%s: roles.%s: %w", path, gName, err)
				}
				p.RoleOrder = append(p.RoleOrder, gName)
				p.Roles[gName] = tags
			}
		case "milestones":
			if val.Kind != yaml.SequenceNode {
				return nil, fmt.Errorf("%s: milestones must be a sequence", path)
			}
			for idx, item := range val.Content {
				m, err := decodeMilestone(item)
				if err != nil {
					return nil, fmt.Errorf("%s: milestones[%d]: %w", path, idx, err)
				}
				p.Milestones = append(p.Milestones, m)
			}
		case "win_routes":
			var wr WinRoutes
			if err := val.Decode(&wr); err != nil {
				return nil, fmt.Errorf("%s: win_routes: %w", path, err)
			}
			p.WinRoutes = &wr
		case "weaknesses":
			if err := val.Decode(&p.Weaknesses); err != nil {
				return nil, fmt.Errorf("%s: weaknesses: %w", path, err)
			}
		case "pilot_limits":
			var pl PilotLimits
			if err := val.Decode(&pl); err != nil {
				return nil, fmt.Errorf("%s: pilot_limits: %w", path, err)
			}
			p.PilotLimits = &pl
		}
	}

	return p, nil
}

func decodeStringOrSlice(n *yaml.Node) ([]string, error) {
	switch n.Kind {
	case yaml.ScalarNode:
		var s string
		if err := n.Decode(&s); err != nil {
			return nil, err
		}
		if strings.TrimSpace(s) == "" {
			return nil, nil
		}
		return []string{s}, nil
	case yaml.SequenceNode:
		var out []string
		if err := n.Decode(&out); err != nil {
			return nil, err
		}
		return out, nil
	default:
		return nil, fmt.Errorf("expected string or list of strings")
	}
}

func decodeMilestone(n *yaml.Node) (Milestone, error) {
	if n.Kind != yaml.MappingNode {
		return Milestone{}, fmt.Errorf("milestone must be a mapping")
	}
	var m Milestone
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i].Value
		v := n.Content[i+1]
		switch k {
		case "id":
			if err := v.Decode(&m.ID); err != nil {
				return Milestone{}, fmt.Errorf("id: %w", err)
			}
		case "what":
			if err := v.Decode(&m.What); err != nil {
				return Milestone{}, fmt.Errorf("what: %w", err)
			}
		case "opportunity":
			if err := v.Decode(&m.Opportunity); err != nil {
				return Milestone{}, fmt.Errorf("opportunity: %w", err)
			}
		case "check":
			cp := *v
			m.Check = &cp
			if v.Kind == yaml.MappingNode && len(v.Content) >= 2 {
				m.CheckKind = v.Content[0].Value
			}
		case "also":
			cp := *v
			m.Also = &cp
		}
	}
	return m, nil
}

// deckIndex resolves card names strictly against a single deck's cards.
type deckIndex struct {
	allByExact map[string][]*DeckCard
	allByFace  map[string][]*DeckCard
	cmdByExact map[string][]*DeckCard
	cmdByFace  map[string][]*DeckCard
}

func newDeckIndex(deck []DeckCard) *deckIndex {
	di := &deckIndex{
		allByExact: make(map[string][]*DeckCard, len(deck)),
		allByFace:  make(map[string][]*DeckCard, len(deck)),
		cmdByExact: make(map[string][]*DeckCard, 2),
		cmdByFace:  make(map[string][]*DeckCard, 4),
	}
	for i := range deck {
		c := &deck[i]
		ek := fold(c.Name)
		di.allByExact[ek] = appendUniqueDeckCard(di.allByExact[ek], c)
		if c.IsCommander {
			di.cmdByExact[ek] = appendUniqueDeckCard(di.cmdByExact[ek], c)
		}
		for _, f := range c.Faces {
			fk := fold(f)
			di.allByFace[fk] = appendUniqueDeckCard(di.allByFace[fk], c)
			if c.IsCommander {
				di.cmdByFace[fk] = appendUniqueDeckCard(di.cmdByFace[fk], c)
			}
		}
	}
	return di
}

func appendUniqueDeckCard(list []*DeckCard, c *DeckCard) []*DeckCard {
	for _, x := range list {
		if (c.OracleID != "" && x.OracleID == c.OracleID) || x.Name == c.Name {
			return list
		}
	}
	return append(list, c)
}

func (di *deckIndex) resolve(name string, commandersOnly bool) (*DeckCard, string) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, "empty card name"
	}
	exactMap := di.allByExact
	faceMap := di.allByFace
	if commandersOnly {
		exactMap = di.cmdByExact
		faceMap = di.cmdByFace
	}

	if m := exactMap[fold(trimmed)]; len(m) == 1 {
		return m[0], ""
	} else if len(m) > 1 {
		return nil, fmt.Sprintf("ambiguous card name %q", name)
	}

	if norm := cards.NormalizeSlashes(trimmed); norm != trimmed {
		if m := exactMap[fold(norm)]; len(m) == 1 {
			return m[0], ""
		} else if len(m) > 1 {
			return nil, fmt.Sprintf("ambiguous card name %q", name)
		}
	}

	if m := faceMap[fold(trimmed)]; len(m) == 1 {
		return m[0], ""
	} else if len(m) > 1 {
		names := make([]string, len(m))
		for i, c := range m {
			names[i] = c.Name
		}
		slices.Sort(names)
		return nil, fmt.Sprintf("ambiguous card name %q (matches %s)", name, strings.Join(names, "; "))
	}
	return nil, ""
}

func fold(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// Validate checks a Plan against schema 1 rules and against deck (if non-nil).
func (p *Plan) Validate(deck []DeckCard) *ValidationResult {
	res := &ValidationResult{}
	eventsSet := map[string]bool{}

	if p.SchemaVersion != SchemaVersion {
		res.Errors = append(res.Errors, fmt.Sprintf("schema_version must be %d, got %d", SchemaVersion, p.SchemaVersion))
	}
	if strings.TrimSpace(p.Deck) == "" {
		res.Errors = append(res.Errors, "missing required field: deck")
	}
	if len(p.Commanders) == 0 {
		res.Errors = append(res.Errors, "missing required field: commander")
	}
	if strings.TrimSpace(p.Summary) == "" {
		res.Errors = append(res.Errors, "missing required field: summary")
	}
	if len(p.Groups) == 0 {
		res.Errors = append(res.Errors, "missing required field: groups")
	}
	if len(p.Milestones) == 0 {
		res.Errors = append(res.Errors, "missing required field: milestones")
	}

	var di *deckIndex
	if len(deck) > 0 {
		di = newDeckIndex(deck)
	}

	// Validate commander names against deck commanders.
	if di != nil {
		for _, cmd := range p.Commanders {
			c, errMsg := di.resolve(cmd, true)
			if errMsg != "" {
				res.Errors = append(res.Errors, fmt.Sprintf("commander: %s", errMsg))
			} else if c == nil {
				res.Errors = append(res.Errors, fmt.Sprintf("commander %q does not match deck commander", cmd))
			}
		}
		for faceKey, faceName := range p.Faces {
			c, errMsg := di.resolve(faceName, true)
			if errMsg != "" {
				res.Errors = append(res.Errors, fmt.Sprintf("faces.%s: %s", faceKey, errMsg))
			} else if c == nil {
				res.Errors = append(res.Errors, fmt.Sprintf("faces.%s: %q does not match deck commander face", faceKey, faceName))
			}
		}
	}

	// Validate groups against deck cards.
	for _, gName := range p.GroupOrder {
		members := p.Groups[gName]
		if len(members) == 0 {
			res.Warnings = append(res.Warnings, fmt.Sprintf("group %q is empty", gName))
		}
		if di != nil {
			for _, cardName := range members {
				c, errMsg := di.resolve(cardName, false)
				if errMsg != "" {
					res.Errors = append(res.Errors, fmt.Sprintf("group %q: %s", gName, errMsg))
				} else if c == nil {
					res.Errors = append(res.Errors, fmt.Sprintf("group %q: unresolved card %q", gName, cardName))
				}
			}
		}
	}

	// Validate roles map: keys must exist in groups, tags must be in fixed vocabulary.
	for _, gName := range p.RoleOrder {
		tags := p.Roles[gName]
		if _, ok := p.Groups[gName]; !ok {
			res.Errors = append(res.Errors, fmt.Sprintf("roles: unknown group %q", gName))
		}
		if len(tags) == 0 {
			res.Errors = append(res.Errors, fmt.Sprintf("roles.%s: must list at least one role tag", gName))
		}
		for _, tag := range tags {
			if !validRoleSet[tag] {
				res.Errors = append(res.Errors, fmt.Sprintf("roles.%s: unknown role tag %q", gName, tag))
			}
		}
	}
	for _, gName := range p.GroupOrder {
		if _, mapped := p.Roles[gName]; !mapped {
			res.Warnings = append(res.Warnings, fmt.Sprintf("group %q missing from roles: (kept deck-specific)", gName))
		}
	}

	// Collect milestone IDs first so while/while_not can reference any milestone ID.
	milestoneIDs := make(map[string]bool, len(p.Milestones))
	for _, m := range p.Milestones {
		if m.ID != "" {
			if milestoneIDs[m.ID] {
				res.Errors = append(res.Errors, fmt.Sprintf("duplicate milestone id %q", m.ID))
			}
			milestoneIDs[m.ID] = true
		}
	}

	// Validate milestones.
	for i, m := range p.Milestones {
		label := m.ID
		if label == "" {
			label = fmt.Sprintf("#%d", i+1)
			res.Errors = append(res.Errors, fmt.Sprintf("milestone %s: missing required field: id", label))
		}
		if strings.TrimSpace(m.What) == "" {
			res.Errors = append(res.Errors, fmt.Sprintf("milestone %q: missing required field: what", label))
		}
		if m.Check == nil || m.Check.Kind != yaml.MappingNode || len(m.Check.Content) < 2 {
			res.Errors = append(res.Errors, fmt.Sprintf("milestone %q: missing required mapping field: check", label))
			continue
		}
		if !validCheckKindSet[m.CheckKind] {
			res.Errors = append(res.Errors, fmt.Sprintf("milestone %q: unknown check kind %q", label, m.CheckKind))
			continue
		}

		firstVal := m.Check.Content[1]
		switch m.CheckKind {
		case "cast", "survives":
			p.validateRefs(firstVal, label, m.CheckKind, di, nil, res)
		case "on_battlefield":
			// May be a card/group ref (scalar/sequence) or an attribute filter mapping like {type: Angel}.
			if firstVal.Kind != yaml.MappingNode {
				p.validateRefs(firstVal, label, m.CheckKind, di, nil, res)
			}
		case "together":
			if firstVal.Kind != yaml.SequenceNode || len(firstVal.Content) < 2 {
				res.Errors = append(res.Errors, fmt.Sprintf("milestone %q: together must be a list of at least two items", label))
			} else {
				p.validateRefs(firstVal, label, m.CheckKind, di, nil, res)
			}
		case "rate":
			collectEvents(firstVal, eventsSet)
		}

		// Validate while / while_not modifiers in check.
		p.validateModifiers(m.Check, label, "check", di, milestoneIDs, res)

		// Collect event name from also: (first key) and validate any while / while_not modifiers.
		if m.Also != nil && m.Also.Kind == yaml.MappingNode && len(m.Also.Content) >= 2 {
			eventsSet[m.Also.Content[0].Value] = true
			p.validateModifiers(m.Also, label, "also", di, milestoneIDs, res)
		}
	}

	// Validate pilot_limits card names against deck.
	if p.PilotLimits != nil && di != nil {
		checkPilotList := func(field string, list []string) {
			for _, name := range list {
				c, errMsg := di.resolve(name, false)
				if errMsg != "" {
					res.Errors = append(res.Errors, fmt.Sprintf("pilot_limits.%s: %s", field, errMsg))
				} else if c == nil {
					res.Errors = append(res.Errors, fmt.Sprintf("pilot_limits.%s: unresolved card %q", field, name))
				}
			}
		}
		checkPilotList("flagged", p.PilotLimits.Flagged)
		checkPilotList("flagged_random", p.PilotLimits.FlaggedRandom)
		checkPilotList("never_cast", p.PilotLimits.NeverCast)
	}

	res.Events = make([]string, 0, len(eventsSet))
	for ev := range eventsSet {
		res.Events = append(res.Events, ev)
	}
	slices.Sort(res.Events)
	return res
}

func (p *Plan) validateModifiers(mapping *yaml.Node, milestoneLabel, section string, di *deckIndex, milestoneIDs map[string]bool, res *ValidationResult) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		k := mapping.Content[i].Value
		v := mapping.Content[i+1]
		if k == "while" || k == "while_not" {
			p.validateRefs(v, milestoneLabel, section+"."+k, di, milestoneIDs, res)
		}
	}
}

func (p *Plan) validateRefs(node *yaml.Node, milestoneLabel, field string, di *deckIndex, milestoneIDs map[string]bool, res *ValidationResult) {
	switch node.Kind {
	case yaml.ScalarNode:
		ref := strings.TrimSpace(node.Value)
		if ref == "" {
			res.Errors = append(res.Errors, fmt.Sprintf("milestone %q (%s): empty reference", milestoneLabel, field))
			return
		}
		if p.isKnownRef(ref, di, milestoneIDs) {
			return
		}
		res.Errors = append(res.Errors, fmt.Sprintf("milestone %q (%s): unknown group or unresolved card %q", milestoneLabel, field, ref))
	case yaml.SequenceNode:
		for _, child := range node.Content {
			p.validateRefs(child, milestoneLabel, field, di, milestoneIDs, res)
		}
	default:
		res.Errors = append(res.Errors, fmt.Sprintf("milestone %q (%s): expected card/group name or list", milestoneLabel, field))
	}
}

func (p *Plan) isKnownRef(ref string, di *deckIndex, milestoneIDs map[string]bool) bool {
	if ref == "commander" {
		return true
	}
	if _, ok := p.Faces[ref]; ok {
		return true
	}
	if _, ok := p.Groups[ref]; ok {
		return true
	}
	if milestoneIDs != nil && milestoneIDs[ref] {
		return true
	}
	if di != nil {
		c, errMsg := di.resolve(ref, false)
		if errMsg == "" && c != nil {
			return true
		}
	}
	return false
}

func collectEvents(node *yaml.Node, dst map[string]bool) {
	switch node.Kind {
	case yaml.ScalarNode:
		if s := strings.TrimSpace(node.Value); s != "" {
			dst[s] = true
		}
	case yaml.SequenceNode:
		for _, child := range node.Content {
			collectEvents(child, dst)
		}
	}
}

// CardAnnotations returns the sorted groups and sorted roles (from roles:)
// that apply to the given deck card according to this plan.
func (p *Plan) CardAnnotations(card DeckCard) (groups []string, roles []string) {
	if p == nil {
		return []string{}, []string{}
	}
	single := newDeckIndex([]DeckCard{card})
	groupSet := map[string]bool{}
	roleSet := map[string]bool{}

	for _, gName := range p.GroupOrder {
		for _, member := range p.Groups[gName] {
			if c, errMsg := single.resolve(member, false); errMsg == "" && c != nil {
				groupSet[gName] = true
				for _, tag := range p.Roles[gName] {
					roleSet[tag] = true
				}
				break
			}
		}
	}

	groups = make([]string, 0, len(groupSet))
	for g := range groupSet {
		groups = append(groups, g)
	}
	slices.Sort(groups)

	roles = make([]string, 0, len(roleSet))
	for r := range roleSet {
		roles = append(roles, r)
	}
	slices.Sort(roles)
	return groups, roles
}
