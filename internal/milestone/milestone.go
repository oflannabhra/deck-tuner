// Package milestone evaluates a deck's game-plan milestones
// (docs/gameplan-schema.md) over one replayed game.
//
// Turns are the seat's own turns (board Seat.Own). Battlefield checks read
// the replayed battlefield (internal/board), which reconstructs it from
// events; rates are per round of the seat (one own turn to the next).
package milestone

import (
	"fmt"
	"strings"

	"github.com/oflannabhra/deck-tuner/internal/board"
	"github.com/oflannabhra/deck-tuner/internal/deckjson"
	"github.com/oflannabhra/deck-tuner/internal/gameplan"
)

// Row is one milestone result for one seat (a row of the milestones table
// without job_id).
type Row struct {
	Seat        int
	Deck        string
	MilestoneID string
	Kind        string
	Status      string // reached, not_reached, value, unsupported
	OwnTurn     *int
	Value       *float64
	Part        string // "", a split key or event name, "also" or "also:<key>"
	Reason      string // "" when none
}

// Statuses.
const (
	Reached     = "reached"
	NotReached  = "not_reached"
	Value       = "value"
	Unsupported = "unsupported"
)

// Evaluator tracks one seat's milestones during a replay.
type Evaluator struct {
	seat  int
	deck  string
	rv    *resolver
	cmdr  map[string]bool
	evals []*mstate
	byID  map[string]*mstate
}

// mstate is one milestone: its check, an optional `also`, and the state
// both keep.
type mstate struct {
	id    string
	kind  string
	check evaluator
	also  evaluator
}

// evaluator is one compiled check.
type evaluator interface {
	record(st *board.State, r board.Rec)
	enter(st *board.State, c *board.Card, r board.Rec)
	leave(st *board.State, c *board.Card, to string, r board.Rec)
	resolve(st *board.State, c *board.Card, countered bool, r board.Rec)
	// holds reports whether the milestone's condition holds now (for
	// `while: <milestone id>`); reached reports whether it was ever met.
	holds(st *board.State) bool
	reached() bool
	rows(st *board.State) []Row
}

// base gives evaluators no-op hooks.
type base struct{}

func (base) record(*board.State, board.Rec)                     {}
func (base) enter(*board.State, *board.Card, board.Rec)         {}
func (base) leave(*board.State, *board.Card, string, board.Rec) {}
func (base) resolve(*board.State, *board.Card, bool, board.Rec) {}

// New prepares an evaluator for the deck in seat. It fails when a milestone
// names something the deck does not hold or uses an unknown check.
func New(plan *gameplan.Plan, seat int, deck *deckjson.DeckJSON) (*Evaluator, error) {
	e := &Evaluator{seat: seat, deck: deck.Name, rv: &resolver{plan: plan, seat: seat, deck: deck},
		cmdr: map[string]bool{}, byID: map[string]*mstate{}}
	for i := range deck.Commanders {
		e.cmdr[fmt.Sprintf("%d.c%d", seat, i+1)] = true
	}
	for _, m := range plan.Milestones {
		s, err := parseSpec(m.Check)
		if err != nil {
			return nil, fmt.Errorf("%s: milestone %s: %w", plan.Deck, m.ID, err)
		}
		ms := &mstate{id: m.ID, kind: s.Kind}
		if ms.check, err = e.compile(s, false); err != nil {
			return nil, fmt.Errorf("%s: milestone %s: %w", plan.Deck, m.ID, err)
		}
		if m.Also != nil {
			as, err := parseSpec(m.Also)
			if err != nil {
				return nil, fmt.Errorf("%s: milestone %s also: %w", plan.Deck, m.ID, err)
			}
			if ms.also, err = e.compile(as, true); err != nil {
				return nil, fmt.Errorf("%s: milestone %s also: %w", plan.Deck, m.ID, err)
			}
		}
		e.evals = append(e.evals, ms)
		e.byID[m.ID] = ms
	}
	return e, nil
}

// Hooks returns the board hooks the evaluator needs. Callers combine them
// with their own.
func (e *Evaluator) Hooks() board.Hooks {
	each := func(f func(ev evaluator)) {
		for _, ms := range e.evals {
			f(ms.check)
			if ms.also != nil {
				f(ms.also)
			}
		}
	}
	return board.Hooks{
		Record: func(st *board.State, r board.Rec) { each(func(ev evaluator) { ev.record(st, r) }) },
		Enter:  func(st *board.State, c *board.Card, r board.Rec) { each(func(ev evaluator) { ev.enter(st, c, r) }) },
		Leave: func(st *board.State, c *board.Card, to string, r board.Rec) {
			each(func(ev evaluator) { ev.leave(st, c, to, r) })
		},
		Resolve: func(st *board.State, c *board.Card, countered bool, r board.Rec) {
			each(func(ev evaluator) { ev.resolve(st, c, countered, r) })
		},
	}
}

// Rows returns the results once the replay has ended (st is the final
// state).
func (e *Evaluator) Rows(st *board.State) []Row {
	var out []Row
	for _, ms := range e.evals {
		for _, r := range ms.check.rows(st) {
			r.Seat, r.Deck, r.MilestoneID = e.seat, e.deck, ms.id
			if r.Kind == "" {
				r.Kind = ms.kind
			}
			out = append(out, r)
		}
		if ms.also != nil {
			for _, r := range ms.also.rows(st) {
				r.Seat, r.Deck, r.MilestoneID = e.seat, e.deck, ms.id
				out = append(out, r)
			}
		}
	}
	return out
}

func (e *Evaluator) own(st *board.State) int { return st.Seats[e.seat].Own }

func intp(n int) *int           { return &n }
func floatp(f float64) *float64 { return &f }

// cond is a condition on the game state at one moment.
type cond func(st *board.State) bool

// onBattlefield is true while the seat controls a permanent in t.
func (e *Evaluator) onBattlefield(t target) cond {
	return func(st *board.State) bool {
		for _, c := range st.Battlefield(e.seat) {
			if t.has(c) {
				return true
			}
		}
		return false
	}
}

// condFor resolves a `while`/`while_not` name: a milestone id means "after
// that milestone was reached and while its condition still holds";
// anything else is a card, face, group or the commander on the
// battlefield.
func (e *Evaluator) condFor(name string) (cond, error) {
	if ms, ok := e.byID[name]; ok {
		return func(st *board.State) bool { return ms.check.reached() && ms.check.holds(st) }, nil
	}
	t, err := e.rv.names([]string{name})
	if err != nil {
		return nil, err
	}
	return e.onBattlefield(t), nil
}

func (e *Evaluator) whileCond(s *spec) (cond, error) {
	var conds []cond
	if s.While != "" {
		c, err := e.condFor(s.While)
		if err != nil {
			return nil, fmt.Errorf("while: %w", err)
		}
		conds = append(conds, c)
	}
	if s.WhileNot != "" {
		c, err := e.condFor(s.WhileNot)
		if err != nil {
			return nil, fmt.Errorf("while_not: %w", err)
		}
		conds = append(conds, func(st *board.State) bool { return !c(st) })
	}
	return func(st *board.State) bool {
		for _, c := range conds {
			if !c(st) {
				return false
			}
		}
		return true
	}, nil
}

// cardFilter is `cards:`: a type word (creature, artifact, land) or a plan
// name; "" matches everything.
func (e *Evaluator) cardFilter(name string) (func(*board.Card) bool, error) {
	if name == "" {
		return func(*board.Card) bool { return true }, nil
	}
	if e.rv.known(name) {
		t, err := e.rv.names([]string{name})
		if err != nil {
			return nil, err
		}
		return t.has, nil
	}
	w := strings.ToUpper(name[:1]) + name[1:]
	return func(c *board.Card) bool { return c != nil && c.Is(w) }, nil
}

func (e *Evaluator) compile(s *spec, also bool) (evaluator, error) {
	if also {
		return e.compileAlso(s)
	}
	switch s.Kind {
	case "cast":
		return e.newCast(s)
	case "on_battlefield", "together", "creatures_on_battlefield", "counters_on_battlefield":
		return e.newState(s)
	case "survives":
		return e.newSurvives(s)
	case "rate":
		return e.newRate(s)
	case "spells_cast_in_one_own_turn":
		return e.newSpells(s)
	case "recovery_rounds":
		return e.newRecovery(s)
	}
	return nil, fmt.Errorf("unknown check kind %q", s.Kind)
}

// ---- cast ----------------------------------------------------------------

// castEval: the first cast of a target that resolves, by the seat, meeting
// `when` and `with`; reached when that happens by `by_turn`.
type castEval struct {
	base
	e       *Evaluator
	s       *spec
	t       target
	pending map[string]int // ref on the stack -> own turn of its cast
	sacRun  int            // creatures just sacrificed as a cost by the seat
	first   *int
}

func (e *Evaluator) newCast(s *spec) (evaluator, error) {
	t, err := e.rv.names(strs(s.Value))
	if err != nil {
		return nil, err
	}
	return &castEval{e: e, s: s, t: t, pending: map[string]int{}}, nil
}

func (c *castEval) record(st *board.State, r board.Rec) {
	switch r.K {
	case "sacrifice":
		if r.Cost && r.Seat == c.e.seat {
			if card := st.Cards[r.C]; card != nil && card.Is("Creature") {
				c.sacRun++
			}
		}
		return
	case "zone":
		return // a sacrifice's own zone move
	case "cast":
	default:
		c.sacRun = 0
		return
	}
	sac := c.sacRun
	c.sacRun = 0
	card := st.Cards[r.C]
	if r.Seat != c.e.seat || r.Copy || card == nil || !c.t.has(card) {
		return
	}
	if c.s.OppsLeft >= 0 {
		opps := 0
		for s := 1; s <= 4; s++ {
			if s != c.e.seat && st.Seats[s].Alive {
				opps++
			}
		}
		if opps > c.s.OppsLeft {
			return
		}
	}
	if c.s.XAtLeast >= 0 && (!r.HasX || r.X < c.s.XAtLeast) {
		return
	}
	if c.s.SacCost >= 0 && sac < c.s.SacCost {
		return
	}
	c.pending[r.C] = c.e.own(st)
}

func (c *castEval) resolve(st *board.State, card *board.Card, countered bool, r board.Rec) {
	own, ok := c.pending[card.Ref]
	if !ok {
		return
	}
	delete(c.pending, card.Ref)
	if !countered && c.first == nil {
		c.first = intp(own)
	}
}

func (c *castEval) holds(*board.State) bool { return c.first != nil }
func (c *castEval) reached() bool           { return c.first != nil }

func (c *castEval) rows(*board.State) []Row {
	r := Row{Status: NotReached, OwnTurn: c.first}
	if c.first != nil && (c.s.ByTurn == 0 || *c.first <= c.s.ByTurn) {
		r.Status = Reached
	}
	if c.s.SacCost >= 0 {
		r.Reason = "sacrifices counted: creatures sacrificed as a cost by the seat in the records just before the cast"
	}
	return []Row{r}
}

// ---- battlefield state ---------------------------------------------------

// stateEval covers checks that are a condition on the battlefield:
// on_battlefield (target or {type: X}, with count), together,
// creatures_on_battlefield and counters_on_battlefield. Reached when the
// condition first holds; own_turn is that turn even past by_turn.
type stateEval struct {
	base
	e     *Evaluator
	s     *spec
	cond  cond
	first *int
}

func (e *Evaluator) newState(s *spec) (evaluator, error) {
	ev := &stateEval{e: e, s: s}
	switch s.Kind {
	case "on_battlefield":
		var t target
		if s.Value.Kind == 4 /* yaml.MappingNode */ {
			var m map[string]string
			if err := s.Value.Decode(&m); err != nil {
				return nil, err
			}
			if m["type"] == "" {
				return nil, fmt.Errorf("on_battlefield filter needs type")
			}
			t.typeWord = m["type"]
		} else {
			var err error
			if t, err = e.rv.names(strs(s.Value)); err != nil {
				return nil, err
			}
		}
		need := max(s.Count, 1)
		ev.cond = func(st *board.State) bool {
			n := 0
			for _, c := range st.Battlefield(e.seat) {
				if t.has(c) {
					n++
				}
			}
			return n >= need
		}
	case "together":
		var items []target
		for _, item := range s.Value.Content {
			t, err := e.rv.names(strs(item))
			if err != nil {
				return nil, err
			}
			items = append(items, t)
		}
		if len(items) < 2 {
			return nil, fmt.Errorf("together needs two or more items")
		}
		ev.cond = func(st *board.State) bool {
			for _, t := range items {
				if !e.onBattlefield(t)(st) {
					return false
				}
			}
			return true
		}
	case "creatures_on_battlefield":
		n, err := atoi(s.Value)
		if err != nil {
			return nil, err
		}
		ev.cond = func(st *board.State) bool { return st.CountType(e.seat, "Creature") >= n }
	case "counters_on_battlefield":
		kind := s.Value.Value
		match := func(c *board.Card) bool { return c.Is("Creature") }
		if s.On != "" {
			t, err := e.rv.names([]string{s.On})
			if err != nil {
				return nil, err
			}
			match = t.has
		}
		ev.cond = func(st *board.State) bool {
			for _, c := range st.Battlefield(e.seat) {
				if match(c) && c.Counters[kind] > 0 {
					return true
				}
			}
			return false
		}
	}
	return ev, nil
}

func (s *stateEval) record(st *board.State, r board.Rec) {
	if s.first == nil && s.cond(st) {
		s.first = intp(s.e.own(st))
	}
}

func (s *stateEval) holds(st *board.State) bool { return s.cond(st) }
func (s *stateEval) reached() bool              { return s.first != nil }

func (s *stateEval) rows(*board.State) []Row {
	r := Row{Status: NotReached, OwnTurn: s.first}
	if s.first != nil && (s.s.ByTurn == 0 || *s.first <= s.s.ByTurn) {
		r.Status = Reached
	}
	return []Row{r}
}

// ---- survives ------------------------------------------------------------

// survivesEval: a target permanent stays on the battlefield until its
// controller has begun `rounds` more own turns since it entered.
type survivesEval struct {
	base
	e       *Evaluator
	rounds  int
	t       target
	entered map[string]int // ref -> own turn it entered
	first   *int
	seen    bool
}

func (e *Evaluator) newSurvives(s *spec) (evaluator, error) {
	t, err := e.rv.names(strs(s.Value))
	if err != nil {
		return nil, err
	}
	if s.Rounds <= 0 {
		return nil, fmt.Errorf("survives needs rounds")
	}
	return &survivesEval{e: e, rounds: s.Rounds, t: t, entered: map[string]int{}}, nil
}

func (s *survivesEval) enter(st *board.State, c *board.Card, r board.Rec) {
	if c.Controller == s.e.seat && s.t.has(c) {
		s.entered[c.Ref] = s.e.own(st)
		s.seen = true
	}
}

func (s *survivesEval) leave(st *board.State, c *board.Card, to string, r board.Rec) {
	delete(s.entered, c.Ref)
}

func (s *survivesEval) record(st *board.State, r board.Rec) {
	if r.K != "turn" || r.Seat != s.e.seat || s.first != nil {
		return
	}
	for _, own := range s.entered {
		if r.Own-own >= s.rounds {
			s.first = intp(r.Own)
			return
		}
	}
}

func (s *survivesEval) holds(*board.State) bool { return s.first != nil }
func (s *survivesEval) reached() bool           { return s.first != nil }

func (s *survivesEval) rows(*board.State) []Row {
	if s.first != nil {
		return []Row{{Status: Reached, OwnTurn: s.first}}
	}
	r := Row{Status: NotReached}
	if !s.seen {
		r.Reason = "never on the battlefield"
	}
	return []Row{r}
}

// ---- spells cast in one own turn ----------------------------------------

type spellsEval struct {
	base
	e      *Evaluator
	n      int
	filter func(*board.Card) bool
	while  cond
	count  map[int]int
	first  *int
	best   int
}

func (e *Evaluator) newSpells(s *spec) (evaluator, error) {
	n, err := atoi(s.Value)
	if err != nil {
		return nil, err
	}
	f, err := e.cardFilter(s.Cards)
	if err != nil {
		return nil, err
	}
	w, err := e.whileCond(s)
	if err != nil {
		return nil, err
	}
	return &spellsEval{e: e, n: n, filter: f, while: w, count: map[int]int{}}, nil
}

func (s *spellsEval) record(st *board.State, r board.Rec) {
	if r.K != "cast" || r.Seat != s.e.seat || r.Copy || st.Active != s.e.seat {
		return
	}
	if !s.filter(st.Cards[r.C]) || !s.while(st) {
		return
	}
	own := s.e.own(st)
	s.count[own]++
	s.best = max(s.best, s.count[own])
	if s.first == nil && s.count[own] >= s.n {
		s.first = intp(own)
	}
}

func (s *spellsEval) holds(*board.State) bool { return s.first != nil }
func (s *spellsEval) reached() bool           { return s.first != nil }

func (s *spellsEval) rows(*board.State) []Row {
	r := Row{Status: NotReached, OwnTurn: s.first, Value: floatp(float64(s.best))}
	if s.first != nil {
		r.Status = Reached
	}
	return []Row{r}
}

// ---- recovery rounds -----------------------------------------------------

// recoveryEval: after the seat first loses `loss_at_least` creatures in one
// step (same game turn and phase), the own turns until a snap shows board
// power back to `back_to` of the power at its last snap before the loss.
type recoveryEval struct {
	base
	e         *Evaluator
	loss      int
	backTo    float64
	lastPower int
	stepKey   [2]any
	stepLost  int
	lossOwn   int
	targetPow float64
	lost      bool
	back      *int
}

func (e *Evaluator) newRecovery(s *spec) (evaluator, error) {
	var m struct {
		LossAtLeast int     `yaml:"loss_at_least"`
		BackTo      float64 `yaml:"back_to"`
	}
	if err := s.Value.Decode(&m); err != nil {
		return nil, err
	}
	if m.LossAtLeast <= 0 || m.BackTo <= 0 {
		return nil, fmt.Errorf("recovery_rounds needs loss_at_least and back_to")
	}
	return &recoveryEval{e: e, loss: m.LossAtLeast, backTo: m.BackTo}, nil
}

func (v *recoveryEval) leave(st *board.State, c *board.Card, to string, r board.Rec) {
	if v.lost || c.Controller != v.e.seat || !c.Is("Creature") || to == board.Gone {
		return
	}
	key := [2]any{r.T, r.Ph}
	if key != v.stepKey {
		v.stepKey, v.stepLost = key, 0
	}
	v.stepLost++
	if v.stepLost >= v.loss {
		v.lost, v.lossOwn = true, v.e.own(st)
		v.targetPow = v.backTo * float64(v.lastPower)
	}
}

func (v *recoveryEval) record(st *board.State, r board.Rec) {
	if r.K != "snap" || r.Seat != v.e.seat {
		return
	}
	own := v.e.own(st)
	if v.lost && v.back == nil && own > v.lossOwn && float64(r.Power) >= v.targetPow {
		v.back = intp(own)
	}
	if !v.lost {
		v.lastPower = r.Power
	}
}

func (v *recoveryEval) holds(*board.State) bool { return v.back != nil }
func (v *recoveryEval) reached() bool           { return v.back != nil }

func (v *recoveryEval) rows(*board.State) []Row {
	switch {
	case !v.lost:
		return []Row{{Status: NotReached, Reason: fmt.Sprintf("never lost %d creatures at once", v.loss)}}
	case v.back == nil:
		return []Row{{Status: NotReached, Reason: "board power never came back"}}
	}
	return []Row{{Status: Value, OwnTurn: v.back, Value: floatp(float64(*v.back - v.lossOwn))}}
}
