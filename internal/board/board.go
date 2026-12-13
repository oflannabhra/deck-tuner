// Package board replays one game's event records into per-seat state: the
// zone of every card ref, the battlefield, counters, life, own-turn index
// and hands. Events do not record stack moves, so the battlefield is
// reconstructed: a resolved cast of a permanent card enters it, as do land
// plays, tokens and zone moves to the battlefield (docs/events-jsonl.md).
package board

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/oflannabhra/deck-tuner/internal/deckjson"
)

// Zones. "stack" is the replay's own: a cast not yet resolved. "gone" is a
// card that left the game with its player.
const (
	Library     = "library"
	Hand        = "hand"
	Battlefield = "battlefield"
	Graveyard   = "graveyard"
	Exile       = "exile"
	Command     = "command"
	Other       = "other"
	Stack       = "stack"
	Gone        = "gone"
)

// Card is one ref's state.
type Card struct {
	Ref        string
	Owner      int // seat; for tokens the creating controller
	Controller int // seat controlling it on the battlefield (events carry no control changes)
	Name       string
	Faces      []string // type line per face; empty when unknown
	Layout     string
	ManaValue  float64
	Deck       *deckjson.Card // nil for tokens and x refs not found in a deck
	Token      bool
	Zone       string
	Face       int // face index in use on the battlefield or stack
	Counters   map[string]int

	EnteredT   int // game turn it last entered the battlefield
	EnteredOwn int // controller's own-turn index when it last entered

	castSeat int // seat that cast it while on the stack
	castT    int // game turn of that cast
	castPh   string
}

// TypeLine returns the type line of the face in use ("" when unknown).
func (c *Card) TypeLine() string {
	if c.Face < len(c.Faces) {
		return c.Faces[c.Face]
	}
	return ""
}

// Is reports whether the face in use has the type or subtype word w
// (case-insensitive, whole word: "Creature", "Land", "Treasure", "Angel").
func (c *Card) Is(w string) bool { return HasTypeWord(c.TypeLine(), w) }

// HasTypeWord reports whether a type line contains w as a whole word.
func HasTypeWord(typeLine, w string) bool {
	for _, f := range strings.FieldsFunc(typeLine, func(r rune) bool {
		return r == ' ' || r == '-' || r == '—' || r == '/'
	}) {
		if strings.EqualFold(f, w) {
			return true
		}
	}
	return false
}

var permanentTypes = []string{"Artifact", "Creature", "Enchantment", "Land", "Planeswalker", "Battle"}

func isPermanentType(typeLine string) bool {
	for _, t := range permanentTypes {
		if HasTypeWord(typeLine, t) {
			return true
		}
	}
	return false
}

// Seat is one player's state.
type Seat struct {
	Seat       int
	Deck       *deckjson.DeckJSON
	DeckName   string
	DeckSHA256 string
	Library    []int // pinned starting library, top first, as slots
	Own        int   // own turns begun so far
	Life       int
	Alive      bool
	LostT      int
	LostOwn    int
	LoseReason string
	Mulligans  int
	Opening    []string
}

// State is the replayed game at one record.
type State struct {
	JobID     string
	Seed      int64
	FirstSeat int
	T         int
	Ph        string
	Active    int // seat whose turn it is (0 before turn 1)
	Seats     [5]*Seat
	Cards     map[string]*Card
	// SnapDiffs lists every snap where the replay disagreed with the
	// engine's snapshot, measured before the hand was resynced.
	SnapDiffs []SnapDiff
	stack     []*Card
}

// SnapDiff is one disagreement between the replay and a snap record. The
// replay resyncs the hand from the snap (a countered spell returned to
// hand writes no zone record); board counts are not resynced.
type SnapDiff struct {
	T, Seat    int
	HandExtra  []string // in the replayed hand, not in the snap
	HandMissed []string // in the snap, not in the replayed hand (moved to hand by the resync)
	Lands      [2]int   // replay, snap (equal when they agree)
	Creatures  [2]int
	Lib        [2]int
}

// Any reports whether the diff holds a disagreement.
func (d SnapDiff) Any() bool {
	return len(d.HandExtra) > 0 || len(d.HandMissed) > 0 || d.Lands[0] != d.Lands[1] ||
		d.Creatures[0] != d.Creatures[1] || d.Lib[0] != d.Lib[1]
}

// Hooks are called during Replay. Any may be nil.
type Hooks struct {
	// Record is called after a record has been applied.
	Record func(st *State, r Rec)
	// Enter is called when a card enters the battlefield (rec is the
	// record that caused or revealed it).
	Enter func(st *State, c *Card, r Rec)
	// Leave is called when a card leaves the battlefield, before its zone
	// changes; to is where it goes.
	Leave func(st *State, c *Card, to string, r Rec)
	// Resolve is called when a cast spell resolves, is countered (countered
	// true) or fizzles.
	Resolve func(st *State, c *Card, countered bool, r Rec)
}

type gameStart struct {
	JobID     string `json:"job_id"`
	Seed      int64  `json:"seed"`
	FirstSeat int    `json:"first_seat"`
	Seats     []struct {
		Seat       int      `json:"seat"`
		Deck       string   `json:"deck"`
		DeckSHA256 string   `json:"deck_sha256"`
		Commanders []string `json:"commanders"`
		Library    []int    `json:"library"`
	} `json:"seats"`
}

// Start decodes game_start's raw line into a fresh State with every deck
// card in its library and commanders in the command zone. decks is indexed
// by seat (1 to 4).
func Start(raw []byte, decks [5]*deckjson.DeckJSON) (*State, error) {
	var gs gameStart
	if err := json.Unmarshal(raw, &gs); err != nil {
		return nil, fmt.Errorf("game_start: %w", err)
	}
	if len(gs.Seats) != 4 {
		return nil, fmt.Errorf("game_start: %d seats", len(gs.Seats))
	}
	st := &State{JobID: gs.JobID, Seed: gs.Seed, FirstSeat: gs.FirstSeat, Cards: map[string]*Card{}}
	for _, s := range gs.Seats {
		if s.Seat < 1 || s.Seat > 4 {
			return nil, fmt.Errorf("game_start: seat %d", s.Seat)
		}
		d := decks[s.Seat]
		if d == nil {
			return nil, fmt.Errorf("game_start: no deck for seat %d", s.Seat)
		}
		st.Seats[s.Seat] = &Seat{Seat: s.Seat, Deck: d, DeckName: s.Deck, DeckSHA256: s.DeckSHA256,
			Library: s.Library, Life: 40, Alive: true}
		for i := range d.Commanders {
			dc := &d.Commanders[i]
			ref := fmt.Sprintf("%d.c%d", s.Seat, i+1)
			st.Cards[ref] = newDeckCard(ref, s.Seat, dc, Command)
		}
		for i := range d.Cards {
			dc := &d.Cards[i]
			ref := fmt.Sprintf("%d.%d", s.Seat, dc.Slot)
			st.Cards[ref] = newDeckCard(ref, s.Seat, dc, Library)
		}
	}
	return st, nil
}

func newDeckCard(ref string, seat int, dc *deckjson.Card, zone string) *Card {
	return &Card{Ref: ref, Owner: seat, Controller: seat, Name: dc.Name, Faces: strings.Split(dc.TypeLine, " // "),
		Layout: dc.Layout, ManaValue: dc.ManaValue, Deck: dc, Zone: zone}
}

// Replay applies recs (game_start first) and calls hooks. decks is indexed
// by seat.
func Replay(recs []Rec, raw0 []byte, decks [5]*deckjson.DeckJSON, h Hooks) (*State, error) {
	st, err := Start(raw0, decks)
	if err != nil {
		return nil, err
	}
	for _, r := range recs {
		if r.K == "game_start" {
			continue
		}
		if err := st.apply(r, &h); err != nil {
			return st, fmt.Errorf("record %d (%s, t=%d): %w", r.Index, r.K, r.T, err)
		}
		if h.Record != nil {
			h.Record(st, r)
		}
	}
	return st, nil
}

// card returns the ref's card, creating an unknown one if the events never
// introduced it (a schema violation the checker reports; the replay goes on).
func (st *State) card(ref string) *Card {
	if c, ok := st.Cards[ref]; ok {
		return c
	}
	c := &Card{Ref: ref, Owner: RefSeat(ref), Controller: RefSeat(ref), Zone: Other}
	st.Cards[ref] = c
	return c
}

// lookupName finds a deck card by name in any seat's deck, for x refs (a
// copy of a deck card carries its types).
func (st *State) lookupName(name string) *deckjson.Card {
	for s := 1; s <= 4; s++ {
		d := st.Seats[s].Deck
		for i := range d.Cards {
			if d.Cards[i].Name == name || (len(d.Cards[i].Faces) > 0 && d.Cards[i].Faces[0] == name) {
				return &d.Cards[i]
			}
		}
		for i := range d.Commanders {
			if d.Commanders[i].Name == name || (len(d.Commanders[i].Faces) > 0 && d.Commanders[i].Faces[0] == name) {
				return &d.Commanders[i]
			}
		}
	}
	return nil
}

func (st *State) isPending(ref string) int {
	for i := len(st.stack) - 1; i >= 0; i-- {
		if st.stack[i].Ref == ref {
			return i
		}
	}
	return -1
}

// resolveTo resolves stack entries from the top down to index i (inclusive).
func (st *State) resolveTo(i int, r Rec, h *Hooks) {
	for len(st.stack) > i {
		top := st.stack[len(st.stack)-1]
		st.stack = st.stack[:len(st.stack)-1]
		st.resolve(top, r, h)
	}
}

func (st *State) resolve(c *Card, r Rec, h *Hooks) {
	if c.Zone != Stack {
		return
	}
	if h.Resolve != nil {
		h.Resolve(st, c, false, r)
	}
	switch {
	case isPermanentType(c.TypeLine()):
		c.Controller = c.castSeat
		st.enter(c, r, h)
	case strings.HasPrefix(c.Ref, "x") && c.Token:
		c.Zone = Gone
	case RefCommander(c.Ref) > 0:
		c.Zone = Command
	case c.Layout == "adventure" && c.Face == 1:
		c.Zone = Exile
	default:
		c.Zone = Graveyard
	}
}

func (st *State) enter(c *Card, r Rec, h *Hooks) {
	c.Zone = Battlefield
	c.EnteredT = r.T
	if s := st.Seats[c.Controller]; s != nil {
		c.EnteredOwn = s.Own
	}
	if h.Enter != nil {
		h.Enter(st, c, r)
	}
}

func (st *State) leave(c *Card, to string, r Rec, h *Hooks) {
	if c.Zone == Battlefield && h.Leave != nil {
		h.Leave(st, c, to, r)
	}
	if c.Zone == Battlefield {
		c.Counters = nil
		c.Face = 0
	}
	c.Zone = to
	if c.Token && to != Battlefield {
		c.Zone = Gone
	}
}

// landFace is the first face that is a land, else 0.
func landFace(c *Card) int {
	for i, f := range c.Faces {
		if HasTypeWord(f, "Land") {
			return i
		}
	}
	return 0
}

// castFace picks the face a spell was cast as: for a modal or adventure
// card, the front when the stack mana value equals the card's, else the
// back. X spells are always their front.
func castFace(c *Card, r Rec) int {
	if len(c.Faces) < 2 || r.HasX {
		return 0
	}
	if c.Layout != "modal_dfc" && c.Layout != "adventure" {
		return 0
	}
	if float64(r.MV) == c.ManaValue {
		return 0
	}
	return 1
}

func (st *State) apply(r Rec, h *Hooks) error {
	// Settle the stack first. A new step or turn, a land play, a snap or the
	// game end means every pending cast resolved. A record naming a pending
	// spell as its card or damage source means it and everything above it
	// resolved; countered or fizzled names one that did not. A `by` naming a
	// pending spell settles nothing: cast triggers (cascade) carry the
	// spell's ref while it is still on the stack.
	if len(st.stack) > 0 {
		top := st.stack[len(st.stack)-1]
		switch {
		case r.K == "turn" || r.K == "snap" || r.K == "land" || r.K == "game_end" || r.K == "lose":
			st.resolveTo(0, r, h)
		case r.T != top.castT || r.Ph != top.castPh:
			st.resolveTo(0, r, h)
		case r.K == "countered" || r.K == "fizzled":
			if i := st.isPending(r.C); i >= 0 {
				st.resolveTo(i+1, r, h)
			}
		default:
			for _, ref := range []string{r.C, r.Src} {
				if ref == "" {
					continue
				}
				if i := st.isPending(ref); i >= 0 {
					st.resolveTo(i, r, h)
				}
			}
		}
	}
	st.T, st.Ph = r.T, r.Ph

	switch r.K {
	case "opening":
		for i, hand := range r.Hands {
			seat := i + 1
			if seat > 4 {
				break
			}
			st.Seats[seat].Opening = hand
			if i < len(r.Mulligans) {
				st.Seats[seat].Mulligans = r.Mulligans[i]
			}
			for _, ref := range hand {
				st.card(ref).Zone = Hand
			}
		}
	case "snap":
		st.checkSnap(r)
	case "turn":
		st.Active = r.Seat
		if s := st.Seats[r.Seat]; s != nil {
			s.Own = r.Own
		}
	case "draw":
		st.card(r.C).Zone = Hand
	case "zone":
		c := st.card(r.C)
		switch {
		case r.To == Battlefield && c.Zone != Battlefield:
			c.Face = 0
			if len(c.Faces) > 1 && !isPermanentType(c.Faces[0]) {
				c.Face = landFace(c) // a modal card put onto the battlefield as its land
			}
			// Reanimating a card from a graveyard puts it under the control
			// of whoever controls the resolving card. Other moves keep the
			// owner: an opponent's "each player puts a land onto the
			// battlefield", flickers, and "exiled until ..." returns.
			c.Controller = c.Owner
			if r.By != "" && r.From == Graveyard {
				if s := st.ControllerOf(r.By); s > 0 {
					c.Controller = s
				}
			}
			st.enter(c, r, h)
		case r.From == Battlefield && r.To != Battlefield:
			st.leave(c, r.To, r, h)
		default:
			c.Zone = r.To
		}
	case "card":
		c := st.card(r.C)
		c.Name = r.Name
		c.Owner = r.Seat
		c.Controller = r.Seat
		if strings.HasPrefix(r.C, "t") {
			c.Token = true
		}
		if dc := st.lookupName(r.Name); dc != nil && c.Faces == nil {
			c.Faces = strings.Split(dc.TypeLine, " // ")
			c.Layout = dc.Layout
			c.ManaValue = dc.ManaValue
		}
	case "token":
		c := st.card(r.C)
		c.Name, c.Token, c.Owner, c.Controller = r.Name, true, r.Seat, r.Seat
		c.Faces = []string{r.Types}
		c.Face = 0
		st.enter(c, r, h)
	case "land":
		c := st.card(r.C)
		c.Face = landFace(c)
		c.Controller = r.Seat
		st.enter(c, r, h)
	case "cast":
		c := st.card(r.C)
		if r.Copy {
			c.Token = true // a copy ceases to exist off the stack
		}
		c.Face = castFace(c, r)
		c.Zone = Stack
		c.castSeat, c.castT, c.castPh = r.Seat, r.T, r.Ph
		st.stack = append(st.stack, c)
	case "countered", "fizzled":
		c := st.card(r.C)
		if i := st.isPending(r.C); i >= 0 {
			st.stack = append(st.stack[:i], st.stack[i+1:]...)
			if h.Resolve != nil {
				h.Resolve(st, c, true, r)
			}
			switch {
			case c.Token:
				c.Zone = Gone
			case RefCommander(c.Ref) > 0:
				c.Zone = Command
			default:
				c.Zone = Graveyard
			}
		}
	case "activate":
		// Activating a permanent's ability is evidence of controlling it
		// (events carry no control changes).
		if c := st.card(r.C); c.Zone == Battlefield && r.Seat > 0 {
			c.Controller = r.Seat
		}
	case "attack":
		for _, a := range r.Attackers {
			if c := st.card(a[0].Ref); c.Zone == Battlefield && r.Seat > 0 {
				c.Controller = r.Seat
			}
		}
	case "counter":
		c := st.card(r.C)
		if c.Counters == nil {
			c.Counters = map[string]int{}
		}
		if r.NTo == 0 {
			delete(c.Counters, r.Type)
		} else {
			c.Counters[r.Type] = r.NTo
		}
	case "damage":
		if s := st.seat(r.DmgTo); s != nil {
			s.Life -= r.N
		}
	case "life":
		if s := st.seat(r.Seat); s != nil {
			s.Life = r.NTo
		}
	case "lose":
		s := st.seat(r.Seat)
		if s == nil {
			return fmt.Errorf("lose: seat %d", r.Seat)
		}
		s.Alive, s.LostT, s.LostOwn, s.LoseReason = false, r.T, s.Own, r.Reason
		for _, c := range st.sortedCards() {
			if c.Owner == r.Seat || (c.Zone == Battlefield && c.Controller == r.Seat) {
				if c.Zone == Battlefield {
					st.leave(c, Gone, r, h)
				}
				c.Zone = Gone
			}
		}
	}
	return nil
}

// checkSnap compares the replay with a snap, records any difference, and
// resyncs the seat's hand: cards the snap shows in hand are moved there.
func (st *State) checkSnap(r Rec) {
	d := SnapDiff{T: r.T, Seat: r.Seat,
		Lands:     [2]int{st.CountType(r.Seat, "Land"), r.Lands},
		Creatures: [2]int{st.CountType(r.Seat, "Creature"), r.Creatures},
		Lib:       [2]int{st.LibrarySize(r.Seat), r.Lib}}
	inSnap := map[string]bool{}
	for _, ref := range r.Hand {
		inSnap[ref] = true
	}
	inHand := map[string]bool{}
	for _, ref := range st.Hand(r.Seat) {
		inHand[ref] = true
		if !inSnap[ref] {
			d.HandExtra = append(d.HandExtra, ref)
		}
	}
	for _, ref := range r.Hand {
		if !inHand[ref] {
			d.HandMissed = append(d.HandMissed, ref)
			st.card(ref).Zone = Hand
		}
	}
	sort.Slice(d.HandMissed, func(i, j int) bool { return RefLess(d.HandMissed[i], d.HandMissed[j]) })
	if d.Any() {
		st.SnapDiffs = append(st.SnapDiffs, d)
	}
}

// ControllerOf is the seat controlling a card: its caster while on the
// stack, its controller on the battlefield, else its owner.
func (st *State) ControllerOf(ref string) int {
	c, ok := st.Cards[ref]
	if !ok {
		return RefSeat(ref)
	}
	switch c.Zone {
	case Stack:
		return c.castSeat
	case Battlefield:
		return c.Controller
	}
	return c.Owner
}

func (st *State) seat(n int) *Seat {
	if n < 1 || n > 4 {
		return nil
	}
	return st.Seats[n]
}

// sortedCards returns every card in ref order (deterministic iteration).
func (st *State) sortedCards() []*Card {
	out := make([]*Card, 0, len(st.Cards))
	for _, c := range st.Cards {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return RefLess(out[i].Ref, out[j].Ref) })
	return out
}

// RefLess orders refs: deck refs by seat then commanders then slot, then
// tokens by number, then x refs by number.
func RefLess(a, b string) bool {
	ka, kb := refKey(a), refKey(b)
	for i := range ka {
		if ka[i] != kb[i] {
			return ka[i] < kb[i]
		}
	}
	return a < b
}

func refKey(r string) [3]int {
	if s := RefSeat(r); s > 0 {
		if c := RefCommander(r); c > 0 {
			return [3]int{0, s, c - 10}
		}
		return [3]int{0, s, RefSlot(r)}
	}
	n := 0
	fmt.Sscanf(r[1:], "%d", &n)
	if strings.HasPrefix(r, "t") {
		return [3]int{1, n, 0}
	}
	return [3]int{2, n, 0}
}

// Hand returns the refs in a seat's hand, sorted.
func (st *State) Hand(seat int) []string {
	var out []string
	for _, c := range st.Cards {
		if c.Zone == Hand && c.Owner == seat {
			out = append(out, c.Ref)
		}
	}
	sort.Slice(out, func(i, j int) bool { return RefLess(out[i], out[j]) })
	return out
}

// Battlefield returns the cards a seat controls on the battlefield, sorted.
func (st *State) Battlefield(seat int) []*Card {
	var out []*Card
	for _, c := range st.Cards {
		if c.Zone == Battlefield && c.Controller == seat {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return RefLess(out[i].Ref, out[j].Ref) })
	return out
}

// CountType counts a seat's permanents whose face in use has the type word.
func (st *State) CountType(seat int, w string) int {
	n := 0
	for _, c := range st.Cards {
		if c.Zone == Battlefield && c.Controller == seat && c.Is(w) {
			n++
		}
	}
	return n
}

// LibrarySize counts the cards a seat owns in its library.
func (st *State) LibrarySize(seat int) int {
	n := 0
	for _, c := range st.Cards {
		if c.Zone == Library && c.Owner == seat {
			n++
		}
	}
	return n
}

// Alive counts seats still in the game.
func (st *State) Alive() int {
	n := 0
	for s := 1; s <= 4; s++ {
		if st.Seats[s].Alive {
			n++
		}
	}
	return n
}

// Pending reports whether any cast is still on the replay's stack.
func (st *State) Pending() int { return len(st.stack) }
