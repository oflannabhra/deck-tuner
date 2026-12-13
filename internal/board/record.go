package board

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/oflannabhra/deck-tuner/internal/events"
)

// Rec is one event record decoded into typed fields (docs/events-jsonl.md).
// Fields a record kind does not carry are zero.
type Rec struct {
	Index int    // position in the game's records (0 is game_start)
	K     string // record kind
	T     int    // game turn
	Ph    string // phase or step

	Seat int    // seat (turn, snap, draw, land, cast, activate, trigger, attack, token, card, shuffle, sacrifice, lose, life)
	C    string // card ref
	By   string // ref of the resolving card, "" when absent
	Own  int    // turn: the seat's own-turn index

	// zone: From and To are zones. cast: From is the zone cast from.
	From string
	To   string

	// life and counter: numeric from/to.
	NFrom int
	NTo   int

	// cast and activate
	MV            int
	X             int
	HasX          bool
	Paid          int
	Free          bool
	Copy          bool
	Targets       []Target
	CmdrOwnerHand []string

	// token and card
	Name  string
	Types string

	// counter
	Type string

	// damage
	Src    string
	DmgTo  int // seat damaged
	N      int
	Combat bool

	// sacrifice
	Cost bool

	// lose
	Reason string

	// attack: attacker ref and what it attacks; block: blocker and attacker.
	Attackers [][2]Target
	Blocks    [][2]string

	// snap
	Lands        int
	Mana         int
	Hand         []string
	Lib          int
	Creatures    int
	Power        int
	CmdrCastable bool
	Life         []*int

	// opening
	Hands     [][]string
	Mulligans []int

	// game_end
	EndReason string
	Winner    int // 0 when null
	Places    []int
	Rounds    int
}

// Target is a seat (Seat > 0) or a card ref.
type Target struct {
	Seat int
	Ref  string
}

func (t *Target) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		t.Ref = s
		return nil
	}
	var n int
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("target %s: neither seat nor ref", b)
	}
	t.Seat = n
	return nil
}

type rawRec struct {
	K             string          `json:"k"`
	T             int             `json:"t"`
	Ph            string          `json:"ph"`
	Seat          int             `json:"seat"`
	C             string          `json:"c"`
	By            string          `json:"by"`
	Own           int             `json:"own"`
	From          json.RawMessage `json:"from"`
	To            json.RawMessage `json:"to"`
	MV            int             `json:"mv"`
	X             *int            `json:"x"`
	Paid          int             `json:"paid"`
	Free          bool            `json:"free"`
	Copy          bool            `json:"copy"`
	Targets       []Target        `json:"targets"`
	CmdrOwnerHand []string        `json:"cmdr_owner_hand"`
	Name          string          `json:"name"`
	Types         string          `json:"types"`
	Type          string          `json:"type"`
	Src           string          `json:"src"`
	N             int             `json:"n"`
	Combat        bool            `json:"combat"`
	Cost          bool            `json:"cost"`
	Reason        string          `json:"reason"`
	Attackers     [][2]Target     `json:"attackers"`
	Blocks        [][2]string     `json:"blocks"`
	Lands         int             `json:"lands"`
	Mana          int             `json:"mana"`
	Hand          []string        `json:"hand"`
	Lib           int             `json:"lib"`
	Creatures     int             `json:"creatures"`
	Power         int             `json:"power"`
	CmdrCastable  bool            `json:"cmdr_castable"`
	Life          []*int          `json:"life"`
	Hands         [][]string      `json:"hands"`
	Mulligans     []int           `json:"mulligans"`
	EndReason     string          `json:"end_reason"`
	Winner        *int            `json:"winner"`
	Places        []int           `json:"places"`
	Rounds        int             `json:"rounds"`
}

// Decode turns one raw event record into a Rec.
func Decode(index int, raw []byte) (Rec, error) {
	var r rawRec
	if err := json.Unmarshal(raw, &r); err != nil {
		return Rec{}, err
	}
	rec := Rec{
		Index: index, K: r.K, T: r.T, Ph: r.Ph, Seat: r.Seat, C: r.C, By: r.By, Own: r.Own,
		MV: r.MV, Paid: r.Paid, Free: r.Free, Copy: r.Copy, Targets: r.Targets, CmdrOwnerHand: r.CmdrOwnerHand,
		Name: r.Name, Types: r.Types, Type: r.Type, Src: r.Src, N: r.N, Combat: r.Combat, Cost: r.Cost,
		Reason: r.Reason, Attackers: r.Attackers, Blocks: r.Blocks,
		Lands: r.Lands, Mana: r.Mana, Hand: r.Hand, Lib: r.Lib, Creatures: r.Creatures, Power: r.Power,
		CmdrCastable: r.CmdrCastable, Life: r.Life, Hands: r.Hands, Mulligans: r.Mulligans,
		EndReason: r.EndReason, Places: r.Places, Rounds: r.Rounds,
	}
	if r.X != nil {
		rec.X, rec.HasX = *r.X, true
	}
	if r.Winner != nil {
		rec.Winner = *r.Winner
	}
	switch r.K {
	case "zone", "cast":
		if len(r.From) > 0 {
			if err := json.Unmarshal(r.From, &rec.From); err != nil {
				return Rec{}, fmt.Errorf("%s.from: %w", r.K, err)
			}
		}
		if len(r.To) > 0 {
			if err := json.Unmarshal(r.To, &rec.To); err != nil {
				return Rec{}, fmt.Errorf("%s.to: %w", r.K, err)
			}
		}
	case "life", "counter":
		if err := json.Unmarshal(r.From, &rec.NFrom); err != nil {
			return Rec{}, fmt.Errorf("%s.from: %w", r.K, err)
		}
		if err := json.Unmarshal(r.To, &rec.NTo); err != nil {
			return Rec{}, fmt.Errorf("%s.to: %w", r.K, err)
		}
	case "damage":
		if len(r.To) > 0 {
			if err := json.Unmarshal(r.To, &rec.DmgTo); err != nil {
				return Rec{}, fmt.Errorf("damage.to: %w", err)
			}
		}
	}
	return rec, nil
}

// DecodeGame decodes every record of a game, game_start included (index 0).
func DecodeGame(g *events.Game) ([]Rec, error) {
	out := make([]Rec, 0, len(g.Records))
	for i, r := range g.Records {
		rec, err := Decode(i, r.Raw)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", r.File, r.Line, err)
		}
		out = append(out, rec)
	}
	return out, nil
}

// RefSeat returns the seat of a deck ref ("2.17", "2.c1"), or 0 for a
// token or other ref.
func RefSeat(ref string) int {
	i := strings.IndexByte(ref, '.')
	if i <= 0 {
		return 0
	}
	n, err := strconv.Atoi(ref[:i])
	if err != nil {
		return 0
	}
	return n
}

// RefSlot returns the slot of a "<seat>.<slot>" ref, or 0 for a commander,
// token or other ref.
func RefSlot(ref string) int {
	i := strings.IndexByte(ref, '.')
	if i <= 0 {
		return 0
	}
	n, err := strconv.Atoi(ref[i+1:])
	if err != nil {
		return 0
	}
	return n
}

// RefCommander returns 1 or 2 for "<seat>.c1" / "<seat>.c2", else 0.
func RefCommander(ref string) int {
	i := strings.IndexByte(ref, '.')
	if i <= 0 || i+1 >= len(ref) || ref[i+1] != 'c' {
		return 0
	}
	n, err := strconv.Atoi(ref[i+2:])
	if err != nil {
		return 0
	}
	return n
}
