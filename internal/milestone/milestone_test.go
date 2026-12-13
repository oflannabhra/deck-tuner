package milestone

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oflannabhra/deck-tuner/internal/board"
	"github.com/oflannabhra/deck-tuner/internal/deckjson"
	"github.com/oflannabhra/deck-tuner/internal/gameplan"
)

// A synthetic game on aa1-1's game_start (real decks; seat 1 Council, seat
// 4 Extus). Seat turns: 1 at t=1,5,9,13,17; 2 at 2,6,10,14; 3 at 3,7,11
// (loses at t=11); 4 at 4,8,12,16.
const synthetic = `
{"k":"opening","t":1,"ph":"untap","hands":[["1.22","1.35","1.37","1.84","1.85"],[],[],["4.20","4.93"]],"mulligans":[0,0,0,0]}
{"k":"turn","t":1,"ph":"untap","seat":1,"own":1}
{"k":"snap","t":1,"ph":"main1","seat":1,"lands":0,"mana":0,"hand":[],"lib":0,"creatures":0,"power":0,"cmdr_castable":false,"life":[40,40,40,40]}
{"k":"land","t":1,"ph":"main1","seat":1,"c":"1.37"}
{"k":"cast","t":1,"ph":"main1","seat":1,"c":"1.84","from":"hand","mv":1,"paid":1}
{"k":"cast","t":1,"ph":"main2","seat":1,"c":"1.22","from":"hand","mv":2,"paid":2}
{"k":"turn","t":2,"ph":"untap","seat":2,"own":1}
{"k":"turn","t":3,"ph":"untap","seat":3,"own":1}
{"k":"turn","t":4,"ph":"untap","seat":4,"own":1}
{"k":"cast","t":4,"ph":"main1","seat":4,"c":"4.20","from":"hand","mv":1,"paid":1}
{"k":"token","t":4,"ph":"main2","seat":4,"c":"t2","name":"Zombie Token","types":"Creature - Zombie","by":"4.20"}
{"k":"token","t":4,"ph":"main2","seat":4,"c":"t3","name":"Treasure Token","types":"Artifact - Treasure","by":"4.20"}
{"k":"turn","t":5,"ph":"untap","seat":1,"own":2}
{"k":"snap","t":5,"ph":"main1","seat":1,"lands":1,"mana":3,"hand":[],"lib":0,"creatures":1,"power":1,"cmdr_castable":true,"life":[40,40,40,40]}
{"k":"cast","t":5,"ph":"main1","seat":1,"c":"1.c1","from":"command","mv":5,"paid":5}
{"k":"trigger","t":5,"ph":"main1","seat":1,"c":"1.c1"}
{"k":"draw","t":5,"ph":"main1","seat":1,"c":"1.2","by":"1.c1"}
{"k":"token","t":5,"ph":"main1","seat":1,"c":"t1","name":"Knight Token","types":"Creature - Knight","by":"1.c1"}
{"k":"counter","t":5,"ph":"main1","c":"1.c1","type":"p1p1","from":0,"to":1}
{"k":"turn","t":6,"ph":"untap","seat":2,"own":2}
{"k":"turn","t":7,"ph":"untap","seat":3,"own":2}
{"k":"turn","t":8,"ph":"untap","seat":4,"own":2}
{"k":"token","t":8,"ph":"main1","seat":4,"c":"t4","name":"Treasure Token","types":"Artifact - Treasure","by":"4.20"}
{"k":"cast","t":8,"ph":"main1","seat":4,"c":"4.93","from":"hand","mv":1,"paid":1}
{"k":"turn","t":9,"ph":"untap","seat":1,"own":3}
{"k":"snap","t":9,"ph":"main1","seat":1,"lands":1,"mana":3,"hand":[],"lib":0,"creatures":3,"power":5,"cmdr_castable":false,"life":[40,40,40,40]}
{"k":"cast","t":9,"ph":"main1","seat":1,"c":"1.35","from":"hand","mv":2,"paid":2}
{"k":"turn","t":10,"ph":"untap","seat":2,"own":3}
{"k":"zone","t":10,"ph":"main1","c":"1.c1","from":"battlefield","to":"graveyard","by":"2.40"}
{"k":"zone","t":10,"ph":"main1","c":"t1","from":"battlefield","to":"graveyard","by":"2.40"}
{"k":"zone","t":10,"ph":"main1","c":"1.22","from":"battlefield","to":"graveyard","by":"2.40"}
{"k":"zone","t":10,"ph":"main1","c":"1.c1","from":"graveyard","to":"command"}
{"k":"turn","t":11,"ph":"untap","seat":3,"own":3}
{"k":"lose","t":11,"ph":"main1","seat":3,"reason":"life"}
{"k":"turn","t":12,"ph":"untap","seat":4,"own":3}
{"k":"sacrifice","t":12,"ph":"main1","seat":4,"c":"t2","cost":true}
{"k":"zone","t":12,"ph":"main1","c":"t2","from":"battlefield","to":"graveyard"}
{"k":"sacrifice","t":12,"ph":"main1","seat":4,"c":"4.93","cost":true}
{"k":"zone","t":12,"ph":"main1","c":"4.93","from":"battlefield","to":"graveyard"}
{"k":"cast","t":12,"ph":"main1","seat":4,"c":"4.c1","from":"command","mv":8,"paid":10}
{"k":"turn","t":13,"ph":"untap","seat":1,"own":4}
{"k":"snap","t":13,"ph":"main1","seat":1,"lands":1,"mana":3,"hand":[],"lib":0,"creatures":0,"power":1,"cmdr_castable":true,"life":[40,40,null,40]}
{"k":"cast","t":13,"ph":"main1","seat":1,"c":"1.85","from":"hand","mv":1,"paid":1,"targets":["2.18"]}
{"k":"turn","t":14,"ph":"untap","seat":2,"own":4}
{"k":"turn","t":16,"ph":"untap","seat":4,"own":4}
{"k":"sacrifice","t":16,"ph":"main1","seat":4,"c":"t3","cost":true}
{"k":"zone","t":16,"ph":"main1","c":"t3","from":"battlefield","to":"graveyard"}
{"k":"turn","t":17,"ph":"untap","seat":1,"own":5}
{"k":"snap","t":17,"ph":"main1","seat":1,"lands":1,"mana":3,"hand":[],"lib":0,"creatures":2,"power":3,"cmdr_castable":false,"life":[40,40,null,40]}
{"k":"game_end","t":17,"end_reason":"turn_cap","winner":null,"places":[1,2,4,3],"rounds":5}
`

const councilPlan = `schema_version: 1
deck: the-council-of-four
commander: The Council of Four
summary: test
groups:
  early_defence: [Flumph]
  engine_pieces: [Howling Mine]
milestones:
  - {id: cmdr, what: x, check: {cast: commander, by_turn: 3}}
  - {id: defence, what: x, check: {on_battlefield: early_defence, by_turn: 2}}
  - {id: sticks, what: x, check: {survives: early_defence, rounds: 2}}
  - {id: engine, what: x, check: {together: [commander, engine_pieces], by_turn: 5}}
  - {id: value, what: x, check: {rate: [draw_from_commander, token_created_by_commander], per: round, while: commander}}
  - {id: engine-rate, what: x, check: {rate: draw, per: game, while: engine}}
  - {id: board, what: x, check: {creatures_on_battlefield: 2, by_turn: 4}}
  - {id: counters, what: x, check: {counters_on_battlefield: p1p1, on: commander, by_turn: 4}}
  - {id: storm, what: x, check: {spells_cast_in_one_own_turn: 2}}
  - {id: recovery, what: x, check: {recovery_rounds: {loss_at_least: 2, back_to: 0.5}}}
  - {id: late, what: x, check: {cast: Swords to Plowshares, when: {opponents_left_at_most: 2}}}
  - {id: early-late, what: x, check: {cast: Sol Ring, when: {opponents_left_at_most: 2}}}
`

const extusPlan = `schema_version: 1
deck: extus-oriq-overlord
commander: Extus, Oriq Overlord
faces: {front: "Extus, Oriq Overlord", back: Awaken the Blood Avatar}
summary: test
groups:
  outlets: [Carrion Feeder]
milestones:
  - id: avatar
    what: x
    check: {cast: back, with: {sacrificed_as_cost_at_least: 2}}
    also: {mana_paid: back, count: casts_per_game}
  - {id: front, what: x, check: {cast: front}}
  - {id: zombies, what: x, check: {on_battlefield: {type: Zombie}, count: 2, by_turn: 3}}
  - {id: sacs, what: x, check: {rate: sacrifice, per: game, split_by: commander_on_battlefield}}
  - id: treasure
    what: x
    check: {rate: token_created_treasure, per: round, from_turn: 2}
    also: {treasures_on_battlefield: 2, while: outlets}
  - {id: x, what: x, check: {cast: Carrion Feeder, with: {x_at_least: 1}}}
  - {id: flyers, what: x, check: {rate: combat_damage_dealt, per: round, sources: {keyword: Flying}}}
`

func syntheticRows(t *testing.T) map[string]Row {
	t.Helper()
	f, err := os.Open(filepath.Join(fixtures, "aa1-1.events.jsonl.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	start, err := bufio.NewReader(zr).ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var recs []board.Rec
	for i, line := range strings.Split(strings.TrimSpace(synthetic), "\n") {
		r, err := board.Decode(i+1, []byte(line))
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		recs = append(recs, r)
	}
	var decks [5]*deckjson.DeckJSON
	for s, name := range map[int]string{1: "the-council-of-four", 2: "animar-soul-of-elements", 3: "pantlaza-sun-favored", 4: "extus-oriq-overlord"} {
		decks[s] = loadDeck(t, filepath.Join(fixtures, "decks", name+".deck.json"))
	}
	var evs []*Evaluator
	for s, src := range map[int]string{1: councilPlan, 4: extusPlan} {
		p, err := gameplan.Parse([]byte(src), "test.yaml")
		if err != nil {
			t.Fatal(err)
		}
		ev, err := New(p, s, decks[s])
		if err != nil {
			t.Fatal(err)
		}
		evs = append(evs, ev)
	}
	var hooks []board.Hooks
	for _, ev := range evs {
		hooks = append(hooks, ev.Hooks())
	}
	st, err := board.Replay(recs, start, decks, combine(hooks))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Row{}
	for _, ev := range evs {
		for _, r := range ev.Rows(st) {
			out[fmt.Sprintf("%d %s/%s", r.Seat, r.MilestoneID, r.Part)] = r
		}
	}
	return out
}

func combine(hs []board.Hooks) board.Hooks {
	return board.Hooks{
		Record: func(st *board.State, r board.Rec) {
			for _, h := range hs {
				h.Record(st, r)
			}
		},
		Enter: func(st *board.State, c *board.Card, r board.Rec) {
			for _, h := range hs {
				h.Enter(st, c, r)
			}
		},
		Leave: func(st *board.State, c *board.Card, to string, r board.Rec) {
			for _, h := range hs {
				h.Leave(st, c, to, r)
			}
		},
		Resolve: func(st *board.State, c *board.Card, countered bool, r board.Rec) {
			for _, h := range hs {
				h.Resolve(st, c, countered, r)
			}
		},
	}
}

func short(r Row) string {
	s := r.Status
	if r.OwnTurn != nil {
		s += fmt.Sprintf(" own=%d", *r.OwnTurn)
	}
	if r.Value != nil {
		s += fmt.Sprintf(" value=%.3f", *r.Value)
	}
	return s
}

func TestEveryCheckKind(t *testing.T) {
	rows := syntheticRows(t)
	want := map[string]string{
		// Council (seat 1)
		"1 cmdr/":                            "reached own=2",
		"1 defence/":                         "reached own=1",
		"1 sticks/":                          "reached own=3",
		"1 engine/":                          "reached own=3",
		"1 value/":                           "value value=1.000", // 2 events over rounds 2 and 3
		"1 value/draw_from_commander":        "value value=0.500",
		"1 value/token_created_by_commander": "value value=0.500",
		"1 engine-rate/":                     "value value=0.000", // engine reached at own 3; no draws after
		"1 board/":                           "reached own=2",
		"1 counters/":                        "reached own=2",
		"1 storm/":                           "reached own=1 value=2.000",
		"1 recovery/":                        "value own=5 value=2.000", // lost 3 at own 3 (power 5), back to 3 >= 2.5 at own 5
		"1 late/":                            "reached own=4",
		"1 early-late/":                      "not_reached", // Sol Ring cast with three opponents left
		// Extus (seat 4)
		"4 avatar/":           "reached own=3",
		"4 avatar/also":       "value value=10.000",
		"4 avatar/also:casts": "value value=1.000",
		"4 front/":            "not_reached",
		"4 zombies/":          "reached own=1",
		"4 sacs/":             "value value=3.000",
		"4 sacs/with":         "not_reached",
		"4 sacs/without":      "value value=3.000",
		"4 treasure/":         "value value=0.333", // t4 in round 2 of rounds 2-4; t3 (round 1) before from_turn
		"4 treasure/also":     "reached own=2",
		"4 x/":                "not_reached",
		"4 flyers/":           "unsupported",
	}
	for k, w := range want {
		r, ok := rows[k]
		if !ok {
			t.Errorf("%s: no row", k)
			continue
		}
		if got := short(r); got != w {
			t.Errorf("%s: got %q, want %q (reason %q)", k, got, w, r.Reason)
		}
	}
	for k := range rows {
		if _, ok := want[k]; !ok {
			t.Errorf("unexpected row %s: %s", k, short(rows[k]))
		}
	}
}

// TestAllGamePlansCompile builds an evaluator for every committed game plan
// against its deck (Giada and Prosper are not in the phase 3 pod; their
// decks come from decks/json).
func TestAllGamePlansCompile(t *testing.T) {
	plans, _ := filepath.Glob(filepath.Join(fixtures, "gameplans", "*.yaml"))
	if len(plans) != 6 {
		t.Fatalf("%d game plans, want 6", len(plans))
	}
	for _, p := range plans {
		plan, err := gameplan.LoadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		deckPath := filepath.Join(fixtures, "decks", plan.Deck+".deck.json")
		if _, err := os.Stat(deckPath); err != nil {
			deckPath = filepath.Join("..", "..", "decks", "json", plan.Deck+".deck.json")
		}
		if _, err := New(plan, 1, loadDeck(t, deckPath)); err != nil {
			t.Errorf("%s: %v", plan.Deck, err)
		}
	}
}
