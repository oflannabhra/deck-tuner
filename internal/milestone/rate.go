package milestone

import (
	"fmt"

	"github.com/oflannabhra/deck-tuner/internal/board"
	"go.yaml.in/yaml/v3"
)

// ev is one counted event: how much (1, or damage or life amount), the
// source ref (`by` or `src`) and the card it concerns.
type ev struct {
	amount float64
	src    string
	card   string
}

// discoverReason explains the one approximated event.
const discoverReason = "approximation: a commander trigger followed by a free cast by the seat (schema 1 has no discover record)"

// eventNames lists the names docs/events-jsonl.md "Event names in the game
// plans" defines for rate checks.
var eventNames = map[string]bool{
	"draw": true, "draw_from_commander": true, "cast_free": true, "cast_from_exile": true,
	"combat_damage_dealt": true, "drain_dealt": true, "life_gained": true, "discard_at_cleanup": true,
	"graveyard_to_hand_or_battlefield": true, "sacrifice": true, "sacrifice_artifact": true,
	"token_created_by_commander": true, "token_created_treasure": true, "discover": true,
}

// eventsOf returns the seat's events named name in record r (after it was
// applied to st). discoverArmed is the discover approximation's state.
func (e *Evaluator) eventsOf(name string, st *board.State, r board.Rec, discoverArmed *bool) []ev {
	s := e.seat
	card := func(ref string) *board.Card { return st.Cards[ref] }
	one := func(src, c string) []ev { return []ev{{1, src, c}} }
	switch name {
	case "draw":
		if r.K == "draw" && r.Seat == s {
			return one(r.By, r.C)
		}
	case "draw_from_commander":
		if r.K == "draw" && r.Seat == s && e.cmdr[r.By] {
			return one(r.By, r.C)
		}
	case "cast_free":
		if r.K == "cast" && r.Seat == s && r.Free && !r.Copy {
			return one("", r.C)
		}
	case "cast_from_exile":
		if r.K == "cast" && r.Seat == s && r.From == board.Exile && !r.Copy {
			return one("", r.C)
		}
	case "combat_damage_dealt":
		if r.K == "damage" && r.Combat && r.DmgTo > 0 && r.DmgTo != s && st.ControllerOf(r.Src) == s {
			return []ev{{float64(r.N), r.Src, r.Src}}
		}
	case "drain_dealt":
		if r.K == "damage" && !r.Combat && r.DmgTo > 0 && r.DmgTo != s && st.ControllerOf(r.Src) == s {
			return []ev{{float64(r.N), r.Src, r.Src}}
		}
		if r.K == "life" && r.Seat != s && r.NTo < r.NFrom && r.By != "" && st.ControllerOf(r.By) == s {
			return []ev{{float64(r.NFrom - r.NTo), r.By, r.By}}
		}
	case "life_gained":
		if r.K == "life" && r.Seat == s && r.NTo > r.NFrom {
			return []ev{{float64(r.NTo - r.NFrom), r.By, ""}}
		}
	case "discard_at_cleanup":
		if r.K == "zone" && r.From == board.Hand && r.To == board.Graveyard && r.Ph == "cleanup" {
			if c := card(r.C); c != nil && c.Owner == s {
				return one("", r.C)
			}
		}
	case "graveyard_to_hand_or_battlefield":
		if r.K == "zone" && r.From == board.Graveyard {
			c := card(r.C)
			if c != nil && ((r.To == board.Hand && c.Owner == s) || (r.To == board.Battlefield && c.Controller == s)) {
				return one(r.By, r.C)
			}
		}
	case "sacrifice", "sacrifice_artifact":
		if r.K == "sacrifice" && r.Seat == s {
			if name == "sacrifice_artifact" {
				if c := card(r.C); c == nil || !c.Is("Artifact") {
					return nil
				}
			}
			return one("", r.C)
		}
	case "token_created_by_commander":
		if r.K == "token" && r.Seat == s && e.cmdr[r.By] {
			return one(r.By, r.C)
		}
	case "token_created_treasure":
		// Engines name the token "Treasure Token"; the type line is the test.
		if r.K == "token" && r.Seat == s && board.HasTypeWord(r.Types, "Treasure") {
			return one(r.By, r.C)
		}
	case "discover":
		switch {
		case r.K == "trigger" && r.Seat == s && e.cmdr[r.C]:
			*discoverArmed = true
		case r.K == "turn":
			*discoverArmed = false
		case r.K == "cast" && r.Seat == s && r.Free && *discoverArmed:
			*discoverArmed = false
			return one("", r.C)
		}
	}
	return nil
}

// rateEval: events per round of the seat (or per game), counted only while
// `while`/`while_not` hold and from `from_turn`. A round is one own-turn
// index; records before the seat's first turn count toward round 1. The
// denominator is the rounds in which the condition held at some record.
type rateEval struct {
	base
	e           *Evaluator
	s           *spec
	names       []string
	while       cond
	sources     func(src string, st *board.State) bool
	cards       func(*board.Card) bool
	split       func(st *board.State, x ev) string // "" when no split_by
	exposure    map[string]map[int]bool            // part -> rounds where it counted
	totals      map[string]float64
	armed       bool
	unsupported string
	reason      string
}

func (e *Evaluator) newRate(s *spec) (evaluator, error) {
	r := &rateEval{e: e, s: s, names: strs(s.Value), exposure: map[string]map[int]bool{}, totals: map[string]float64{}}
	if s.Per != "round" && s.Per != "game" {
		return nil, fmt.Errorf("rate needs per: round or game")
	}
	for _, n := range r.names {
		if !eventNames[n] {
			r.unsupported = fmt.Sprintf("event %q is not defined in docs/events-jsonl.md", n)
		}
		if n == "discover" {
			r.reason = discoverReason
		}
	}
	var err error
	if r.while, err = e.whileCond(s); err != nil {
		return nil, err
	}
	if r.cards, err = e.cardFilter(s.Cards); err != nil {
		return nil, err
	}
	r.sources = func(string, *board.State) bool { return true }
	if s.Sources != nil {
		if s.Sources.Kind == yaml.MappingNode {
			r.unsupported = "sources by keyword: deck.json carries no keywords"
		} else {
			t, err := e.rv.names(strs(s.Sources))
			if err != nil {
				return nil, fmt.Errorf("sources: %w", err)
			}
			r.sources = func(src string, st *board.State) bool {
				c := st.Cards[src]
				return c != nil && t.has(c)
			}
		}
	}
	switch s.SplitBy {
	case "":
	case "commander":
		r.split = func(_ *board.State, x ev) string {
			if e.cmdr[x.src] {
				return "commander"
			}
			return "other"
		}
	case "commander_on_battlefield":
		cmdrOn, _ := e.condFor("commander")
		r.split = func(st *board.State, _ ev) string {
			if cmdrOn(st) {
				return "with"
			}
			return "without"
		}
	default:
		return nil, fmt.Errorf("unknown split_by %q", s.SplitBy)
	}
	return r, nil
}

func (r *rateEval) mark(part string, round int) {
	if r.exposure[part] == nil {
		r.exposure[part] = map[int]bool{}
	}
	r.exposure[part][round] = true
}

func (r *rateEval) record(st *board.State, rec board.Rec) {
	if r.unsupported != "" {
		return
	}
	round := max(r.e.own(st), 1)
	if round < r.s.FromTurn || !st.Seats[r.e.seat].Alive && rec.K != "lose" {
		return
	}
	if !r.while(st) {
		// discover's state machine must still see every record.
		for _, n := range r.names {
			if n == "discover" {
				r.e.eventsOf(n, st, rec, &r.armed)
			}
		}
		return
	}
	r.mark("", round)
	if r.s.SplitBy == "commander_on_battlefield" {
		r.mark(r.split(st, ev{}), round)
	}
	for _, n := range r.names {
		for _, x := range r.e.eventsOf(n, st, rec, &r.armed) {
			if x.src != "" && !r.sources(x.src, st) || x.src == "" && r.s.Sources != nil {
				continue
			}
			if x.card != "" && !r.cards(st.Cards[x.card]) {
				continue
			}
			r.totals[""] += x.amount
			if len(r.names) > 1 {
				r.totals[n] += x.amount
			}
			if r.split != nil {
				r.totals[r.split(st, x)] += x.amount
			}
		}
	}
}

func (r *rateEval) holds(*board.State) bool { return len(r.exposure[""]) > 0 }
func (r *rateEval) reached() bool           { return len(r.exposure[""]) > 0 }

func (r *rateEval) rows(*board.State) []Row {
	if r.unsupported != "" {
		return []Row{{Status: Unsupported, Reason: r.unsupported}}
	}
	parts := []string{""}
	if len(r.names) > 1 {
		parts = append(parts, r.names...)
	}
	switch r.s.SplitBy {
	case "commander":
		parts = append(parts, "commander", "other")
	case "commander_on_battlefield":
		parts = append(parts, "with", "without")
	}
	var out []Row
	for _, p := range parts {
		row := Row{Part: p, Reason: r.reason}
		expPart := ""
		if r.s.SplitBy == "commander_on_battlefield" && p != "" {
			expPart = p
		}
		rounds := len(r.exposure[expPart])
		switch {
		case rounds == 0:
			row.Status = NotReached
			if row.Reason == "" {
				row.Reason = "condition never held"
			}
		case r.s.Per == "game":
			row.Status, row.Value = Value, floatp(r.totals[p])
		default:
			row.Status, row.Value = Value, floatp(r.totals[p]/float64(rounds))
		}
		out = append(out, row)
	}
	return out
}

// ---- also ----------------------------------------------------------------

func (e *Evaluator) compileAlso(s *spec) (evaluator, error) {
	switch s.Kind {
	case "mana_paid":
		t, err := e.rv.names(strs(s.Value))
		if err != nil {
			return nil, err
		}
		if s.CountStr != "" && s.CountStr != "per_cast" && s.CountStr != "casts_per_game" {
			return nil, fmt.Errorf("mana_paid count %q", s.CountStr)
		}
		return &manaPaidEval{e: e, t: t, withCount: s.CountStr == "casts_per_game"}, nil
	case "treasures_on_battlefield":
		n, err := atoi(s.Value)
		if err != nil {
			return nil, err
		}
		w, err := e.whileCond(s)
		if err != nil {
			return nil, err
		}
		cond := func(st *board.State) bool {
			if !w(st) {
				return false
			}
			k := 0
			for _, c := range st.Battlefield(e.seat) {
				if c.Token && c.Is("Treasure") {
					k++
				}
			}
			return k >= n
		}
		return &alsoState{stateEval: stateEval{e: e, s: s, cond: cond}}, nil
	}
	if !eventNames[s.Kind] {
		return nil, fmt.Errorf("unknown also %q", s.Kind)
	}
	// An event count per game (or per round), optionally split by card type.
	rs := *s
	rs.Value = &yaml.Node{Kind: yaml.ScalarNode, Value: s.Kind}
	if rs.Per == "" {
		rs.Per = "game"
		if s.Value.Value == "per_round" {
			rs.Per = "round"
		}
	}
	r, err := e.newRate(&rs)
	if err != nil {
		return nil, err
	}
	return &alsoRate{rateEval: r.(*rateEval), split: s.Split}, nil
}

// alsoRate is an event count reported under part "also", plus "also:<t>"
// for each `split:` type word (land, nonland, ...).
type alsoRate struct {
	*rateEval
	split  []string
	splits map[string]float64
}

func (a *alsoRate) record(st *board.State, rec board.Rec) {
	before := a.totals[""]
	a.rateEval.record(st, rec)
	if d := a.totals[""] - before; d > 0 && len(a.split) > 0 {
		c := st.Cards[rec.C]
		if a.splits == nil {
			a.splits = map[string]float64{}
		}
		for _, w := range a.split {
			isLand := c != nil && c.Is("Land")
			switch {
			case w == "land" && isLand, w == "nonland" && !isLand:
				a.splits[w] += d
			}
		}
	}
}

func (a *alsoRate) rows(st *board.State) []Row {
	rows := a.rateEval.rows(st)
	out := []Row{}
	for _, r := range rows {
		if r.Part != "" {
			continue
		}
		r.Part, r.Kind = "also", a.s.Kind
		out = append(out, r)
		for _, w := range a.split {
			sr := r
			sr.Part = "also:" + w
			if r.Value != nil {
				v := a.splits[w]
				if a.s.Per == "round" {
					v = v / float64(len(a.exposure[""]))
				}
				sr.Value = floatp(v)
			}
			out = append(out, sr)
		}
	}
	return out
}

// manaPaidEval: mean mana paid per cast of a target (part "also"), and with
// `count: casts_per_game` the number of casts (part "also:casts").
type manaPaidEval struct {
	base
	e         *Evaluator
	t         target
	withCount bool
	paid      int
	casts     int
}

func (m *manaPaidEval) record(st *board.State, r board.Rec) {
	if r.K == "cast" && r.Seat == m.e.seat && !r.Copy {
		if c := st.Cards[r.C]; c != nil && m.t.has(c) {
			m.paid += r.Paid
			m.casts++
		}
	}
}

func (m *manaPaidEval) holds(*board.State) bool { return m.casts > 0 }
func (m *manaPaidEval) reached() bool           { return m.casts > 0 }

func (m *manaPaidEval) rows(*board.State) []Row {
	r := Row{Kind: "mana_paid", Part: "also", Status: NotReached, Reason: "never cast"}
	if m.casts > 0 {
		r.Status, r.Reason, r.Value = Value, "", floatp(float64(m.paid)/float64(m.casts))
	}
	out := []Row{r}
	if m.withCount {
		out = append(out, Row{Kind: "mana_paid", Part: "also:casts", Status: Value, Value: floatp(float64(m.casts))})
	}
	return out
}

// alsoState is a battlefield condition reported under part "also".
type alsoState struct{ stateEval }

func (a *alsoState) rows(st *board.State) []Row {
	rows := a.stateEval.rows(st)
	for i := range rows {
		rows[i].Part, rows[i].Kind = "also", a.s.Kind
	}
	return rows
}
