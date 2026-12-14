// Package reduce turns event files plus their job and result files into
// results.sqlite rows (games, game_seats, game_cards, turns, milestones).
package reduce

import (
	"fmt"

	"github.com/oflannabhra/deck-tuner/internal/board"
	"github.com/oflannabhra/deck-tuner/internal/deckjson"
	"github.com/oflannabhra/deck-tuner/internal/gameplan"
	"github.com/oflannabhra/deck-tuner/internal/jobs"
	"github.com/oflannabhra/deck-tuner/internal/milestone"
	"github.com/oflannabhra/deck-tuner/internal/store"
)

// GameInput holds the decoded inputs needed to reduce a single game with no I/O.
type GameInput struct {
	Records      []board.Rec
	RawStart     []byte // raw JSON line of game_start
	EventsSHA256 string // computed SHA-256 of event lines after game_start
	EventsFile   string // input events path as given
	Job          jobs.Job
	Result       jobs.Result
	Decks        [5]*deckjson.DeckJSON // indexed by seat 1..4
	Plans        [5]*gameplan.Plan     // indexed by seat 1..4; nil if no plan
}

// GameRows holds all relational rows produced for one game, plus any non-fatal warnings.
type GameRows struct {
	Game       store.Game
	Seats      []store.Seat
	Cards      []store.Card
	Turns      []store.Turn
	Milestones []store.Milestone
	Warnings   []string
}

type cardTracker struct {
	seat                   int
	slot                   int
	commanderIndex         int
	ref                    string
	name                   string
	deckCard               *deckjson.Card
	startDepth             *int
	inOpening7             bool
	inKeptHand             bool
	inHandByTurn6          bool
	everInHand             bool
	drawnOwnTurn           *int
	drawnHow               *string
	drawnBy                *string
	firstCastOwnTurn       *int
	casts                  int
	manaSpent              int
	castsFromHand          int
	ownTurnsOnBattlefield  int
	damageToPlayers        int
	targetedByOpponents    int
	everEnteredBattlefield bool
	firstLeftBattlefield   *string
}

type pendingTurn struct {
	seat      int
	ownTurn   int
	manaSpent int
	hasSnap   bool
	turnRow   store.Turn
}

// Game reduces one decoded game into relational rows without performing I/O.
func Game(in GameInput) (*GameRows, error) {
	if len(in.Records) == 0 || in.Records[0].K != "game_start" {
		return nil, fmt.Errorf("%s: missing game_start record", in.Job.JobID)
	}
	if len(in.Job.Seats) != 4 {
		return nil, fmt.Errorf("%s: expected 4 seats in job, got %d", in.Job.JobID, len(in.Job.Seats))
	}
	for s := 1; s <= 4; s++ {
		if in.Decks[s] == nil {
			return nil, fmt.Errorf("%s: missing deck for seat %d", in.Job.JobID, s)
		}
	}

	var (
		evaluators []*milestone.Evaluator
		hooksList  []board.Hooks
	)
	for s := 1; s <= 4; s++ {
		if in.Plans[s] == nil {
			continue
		}
		ev, err := milestone.New(in.Plans[s], s, in.Decks[s])
		if err != nil {
			return nil, fmt.Errorf("%s: seat %d (%s) milestone evaluator: %w", in.Job.JobID, s, in.Decks[s].Name, err)
		}
		evaluators = append(evaluators, ev)
		hooksList = append(hooksList, ev.Hooks())
	}

	var (
		allCards  []*cardTracker
		seatCards [5][]*cardTracker
		cardByRef = make(map[string]*cardTracker, 400)
	)
	for s := 1; s <= 4; s++ {
		d := in.Decks[s]
		for i := range d.Commanders {
			dc := &d.Commanders[i]
			ref := fmt.Sprintf("%d.c%d", s, i+1)
			ct := &cardTracker{
				seat:           s,
				slot:           0,
				commanderIndex: i + 1,
				ref:            ref,
				name:           dc.Name,
				deckCard:       dc,
			}
			allCards = append(allCards, ct)
			seatCards[s] = append(seatCards[s], ct)
			cardByRef[ref] = ct
		}
		for i := range d.Cards {
			dc := &d.Cards[i]
			ref := fmt.Sprintf("%d.%d", s, dc.Slot)
			ct := &cardTracker{
				seat:           s,
				slot:           dc.Slot,
				commanderIndex: 0,
				ref:            ref,
				name:           dc.Name,
				deckCard:       dc,
			}
			allCards = append(allCards, ct)
			seatCards[s] = append(seatCards[s], ct)
			cardByRef[ref] = ct
		}
	}

	var (
		cmdrFirstCast [5]*int
		cmdrCasts     [5]int
		drawsStep     [5]int
		drawsEffect   [5]int
		firstLoser    int
		prevRec       board.Rec
		curTurn       *pendingTurn
		seenSnap      = make(map[[2]int]bool)
		turnRows      []store.Turn
		warnings      []string
		endRec        board.Rec
		hasEnd        bool
	)

	flushTurn := func() {
		if curTurn == nil {
			return
		}
		if curTurn.hasSnap {
			curTurn.turnRow.ManaSpent = curTurn.manaSpent
			turnRows = append(turnRows, curTurn.turnRow)
		}
		curTurn = nil
	}

	markInHand := func(ct *cardTracker, ownTurn int) {
		ct.everInHand = true
		if ownTurn <= 6 {
			ct.inHandByTurn6 = true
		}
	}

	recordTargets := func(r board.Rec) {
		if len(r.Targets) == 0 {
			return
		}
		var seen map[string]bool
		if len(r.Targets) > 1 {
			seen = make(map[string]bool, len(r.Targets))
		}
		for _, tgt := range r.Targets {
			if tgt.Ref == "" {
				continue
			}
			if seen != nil {
				if seen[tgt.Ref] {
					continue
				}
				seen[tgt.Ref] = true
			}
			if ct, ok := cardByRef[tgt.Ref]; ok && r.Seat != ct.seat {
				ct.targetedByOpponents++
			}
		}
	}

	myHooks := board.Hooks{
		Enter: func(_ *board.State, c *board.Card, _ board.Rec) {
			if ct, ok := cardByRef[c.Ref]; ok {
				ct.everEnteredBattlefield = true
			}
		},
		Leave: func(_ *board.State, c *board.Card, to string, r board.Rec) {
			ct, ok := cardByRef[c.Ref]
			if !ok || ct.firstLeftBattlefield != nil {
				return
			}
			var how string
			switch to {
			case board.Graveyard:
				if r.K == "zone" && prevRec.K == "sacrifice" && prevRec.C == c.Ref && r.Index == prevRec.Index+1 {
					how = "sacrificed"
				} else {
					how = "destroyed_or_died"
				}
			case board.Exile:
				how = "exiled"
			case board.Hand, board.Library:
				how = "bounced"
			case board.Command:
				how = "destroyed_or_died"
			case board.Gone:
				// Leaving because its owner lost is null.
			}
			if how != "" {
				v := how
				ct.firstLeftBattlefield = &v
			}
		},
		Record: func(st *board.State, r board.Rec) {
			switch r.K {
			case "opening":
				for i, hand := range r.Hands {
					seat := i + 1
					if seat > 4 {
						break
					}
					for _, ref := range hand {
						ct, ok := cardByRef[ref]
						if !ok {
							continue
						}
						ct.inKeptHand = true
						if ct.drawnHow == nil {
							z := 0
							how := "opening"
							ct.drawnOwnTurn = &z
							ct.drawnHow = &how
							ct.drawnBy = nil
						}
						markInHand(ct, st.Seats[ct.seat].Own)
					}
				}
			case "turn":
				flushTurn()
				curTurn = &pendingTurn{seat: r.Seat, ownTurn: r.Own}
				if r.Seat >= 1 && r.Seat <= 4 {
					for _, ct := range seatCards[r.Seat] {
						if bc, ok := st.Cards[ct.ref]; ok && bc.Zone == board.Battlefield {
							ct.ownTurnsOnBattlefield++
						}
					}
				}
			case "draw":
				if r.Seat >= 1 && r.Seat <= 4 {
					if r.By == "" {
						drawsStep[r.Seat]++
					} else {
						drawsEffect[r.Seat]++
					}
				}
				if ct, ok := cardByRef[r.C]; ok {
					own := st.Seats[ct.seat].Own
					if ct.drawnHow == nil {
						ownCopy := own
						ct.drawnOwnTurn = &ownCopy
						if r.By == "" {
							how := "draw_step"
							ct.drawnHow = &how
							ct.drawnBy = nil
						} else {
							how := "effect"
							ct.drawnHow = &how
							if bc := st.Cards[r.By]; bc != nil && bc.Name != "" {
								name := bc.Name
								ct.drawnBy = &name
							}
						}
					}
					markInHand(ct, own)
				}
			case "zone":
				if r.To == board.Hand {
					if ct, ok := cardByRef[r.C]; ok {
						markInHand(ct, st.Seats[ct.seat].Own)
					}
				}
			case "snap":
				for _, ref := range r.Hand {
					if ct, ok := cardByRef[ref]; ok {
						markInHand(ct, st.Seats[ct.seat].Own)
					}
				}
				if r.Seat >= 1 && r.Seat <= 4 {
					own := st.Seats[r.Seat].Own
					key := [2]int{r.Seat, own}
					if seenSnap[key] {
						warnings = append(warnings, fmt.Sprintf("%s: duplicate snap for seat %d own_turn %d (t=%d); keeping first", in.Job.JobID, r.Seat, own, r.T))
					} else {
						seenSnap[key] = true
						life := st.Seats[r.Seat].Life
						if r.Seat-1 < len(r.Life) && r.Life[r.Seat-1] != nil {
							life = *r.Life[r.Seat-1]
						}
						oppLife := make([]*int, 0, 3)
						for i, lp := range r.Life {
							if i == r.Seat-1 {
								continue
							}
							if lp == nil {
								oppLife = append(oppLife, nil)
							} else {
								v := *lp
								oppLife = append(oppLife, &v)
							}
						}
						handRoles := make(map[string]int)
						for _, ref := range r.Hand {
							if ct, ok := cardByRef[ref]; ok && ct.deckCard != nil {
								for _, role := range ct.deckCard.Roles {
									handRoles[role]++
								}
							}
						}
						tr := store.Turn{
							JobID:         in.Job.JobID,
							Seat:          r.Seat,
							OwnTurn:       own,
							GameTurn:      r.T,
							Lands:         r.Lands,
							Mana:          r.Mana,
							HandSize:      len(r.Hand),
							LibrarySize:   r.Lib,
							Creatures:     r.Creatures,
							Power:         r.Power,
							CmdrCastable:  r.CmdrCastable,
							Life:          life,
							OpponentsLife: oppLife,
							HandRoles:     handRoles,
						}
						if curTurn != nil && curTurn.seat == r.Seat && curTurn.ownTurn == own {
							curTurn.hasSnap = true
							curTurn.turnRow = tr
						} else {
							turnRows = append(turnRows, tr)
						}
					}
				}
			case "cast":
				if curTurn != nil && r.Seat == curTurn.seat {
					curTurn.manaSpent += r.Paid
				}
				if !r.Copy {
					if ct, ok := cardByRef[r.C]; ok {
						own := st.Seats[ct.seat].Own
						if ct.firstCastOwnTurn == nil {
							ownCopy := own
							ct.firstCastOwnTurn = &ownCopy
						}
						ct.casts++
						ct.manaSpent += r.Paid
						if r.From == board.Hand {
							ct.castsFromHand++
							// A cast from hand proves the card was there, even when
							// no record moved it in: a countered spell returned to
							// hand (Remand) writes no zone record, and a recast
							// before the next snap escapes the snap resync.
							markInHand(ct, own)
						}
					}
					if board.RefCommander(r.C) > 0 {
						if s := board.RefSeat(r.C); s >= 1 && s <= 4 {
							own := st.Seats[s].Own
							if cmdrFirstCast[s] == nil {
								ownCopy := own
								cmdrFirstCast[s] = &ownCopy
							}
							cmdrCasts[s]++
						}
					}
				}
				recordTargets(r)
			case "activate":
				if curTurn != nil && r.Seat == curTurn.seat {
					curTurn.manaSpent += r.Paid
				}
				recordTargets(r)
			case "countered", "fizzled":
				if ct, ok := cardByRef[r.C]; ok && ct.firstLeftBattlefield == nil && !ct.everEnteredBattlefield {
					v := "countered"
					ct.firstLeftBattlefield = &v
				}
			case "damage":
				if ct, ok := cardByRef[r.Src]; ok {
					ct.damageToPlayers += r.N
				}
			case "lose":
				if firstLoser == 0 {
					firstLoser = r.Seat
				}
			case "game_end":
				endRec = r
				hasEnd = true
				flushTurn()
			}
			prevRec = r
		},
	}

	allHooks := make([]board.Hooks, 0, 1+len(hooksList))
	allHooks = append(allHooks, myHooks)
	allHooks = append(allHooks, hooksList...)

	st, err := board.Replay(in.Records, in.RawStart, in.Decks, combineHooks(allHooks...))
	if err != nil {
		return nil, fmt.Errorf("%s: replay: %w", in.Job.JobID, err)
	}
	flushTurn()
	if !hasEnd {
		return nil, fmt.Errorf("%s: missing game_end record", in.Job.JobID)
	}

	// Populate start_depth and in_opening_7 from game_start's library order.
	for s := 1; s <= 4; s++ {
		for idx, slot := range st.Seats[s].Library {
			ref := fmt.Sprintf("%d.%d", s, slot)
			if ct, ok := cardByRef[ref]; ok {
				depth := idx + 1
				ct.startDepth = &depth
				ct.inOpening7 = depth <= 7
			}
		}
	}

	placeOf := make(map[int]int, len(endRec.Places))
	for i, seat := range endRec.Places {
		placeOf[seat] = i + 1
	}

	experiment := in.Job.Experiment
	if experiment == "" {
		experiment = in.Result.Experiment
	}
	arm := in.Job.Arm
	if arm == "" {
		arm = in.Result.Arm
	}

	var pod *string
	if in.Job.Pod != "" {
		p := in.Job.Pod
		pod = &p
	}
	var testSeat, testPlace *int
	if in.Job.TestSeat > 0 {
		ts := in.Job.TestSeat
		testSeat = &ts
		if pl, ok := placeOf[ts]; ok {
			p := pl
			testPlace = &p
		}
	}
	var censorReason *string
	if in.Result.CensorReason != nil {
		cr := *in.Result.CensorReason
		censorReason = &cr
	}
	var winner *int
	if in.Result.Winner != nil {
		w := *in.Result.Winner
		winner = &w
	}
	places := make([]int, len(endRec.Places))
	copy(places, endRec.Places)

	out := &GameRows{
		Game: store.Game{
			JobID:         in.Job.JobID,
			Experiment:    experiment,
			Arm:           arm,
			Seed:          st.Seed,
			Pod:           pod,
			TestSeat:      testSeat,
			Status:        in.Result.Status,
			EndReason:     endRec.EndReason,
			Censored:      in.Result.Censored,
			CensorReason:  censorReason,
			Winner:        winner,
			Places:        places,
			Turns:         endRec.T,
			Rounds:        endRec.Rounds,
			FirstSeat:     st.FirstSeat,
			WallMS:        in.Result.WallMS,
			EngineVersion: in.Result.Engine.Version,
			EngineBuild:   in.Result.Engine.Build,
			EventsSHA256:  in.EventsSHA256,
			EventsFile:    in.EventsFile,
			TestPlace:     testPlace,
		},
		Seats:    make([]store.Seat, 0, 4),
		Cards:    make([]store.Card, 0, len(allCards)),
		Turns:    turnRows,
		Warnings: warnings,
	}

	for s := 1; s <= 4; s++ {
		bs := st.Seats[s]
		var (
			loseReason   *string
			loseGameTurn *int
			loseOwnTurn  *int
		)
		if !bs.Alive {
			lr := bs.LoseReason
			lt := bs.LostT
			lo := bs.LostOwn
			loseReason = &lr
			loseGameTurn = &lt
			loseOwnTurn = &lo
		}
		out.Seats = append(out.Seats, store.Seat{
			JobID:                in.Job.JobID,
			Seat:                 s,
			Deck:                 bs.DeckName,
			DeckPath:             in.Job.Seats[s-1].Deck,
			DeckSHA256:           bs.DeckSHA256,
			Test:                 in.Job.TestSeat > 0 && s == in.Job.TestSeat,
			Place:                placeOf[s],
			Mulligans:            bs.Mulligans,
			OwnTurns:             bs.Own,
			LoseReason:           loseReason,
			LoseGameTurn:         loseGameTurn,
			LoseOwnTurn:          loseOwnTurn,
			EliminatedFirst:      firstLoser > 0 && s == firstLoser,
			CmdrFirstCastOwnTurn: cmdrFirstCast[s],
			CmdrCasts:            cmdrCasts[s],
			DrawsDrawStep:        drawsStep[s],
			DrawsEffect:          drawsEffect[s],
		})
	}

	for _, ct := range allCards {
		inHandAtEnd := false
		if bc, ok := st.Cards[ct.ref]; ok && bc.Zone == board.Hand {
			inHandAtEnd = true
		}
		out.Cards = append(out.Cards, store.Card{
			JobID:                 in.Job.JobID,
			Seat:                  ct.seat,
			Slot:                  ct.slot,
			CommanderIndex:        ct.commanderIndex,
			Ref:                   ct.ref,
			Name:                  ct.name,
			StartDepth:            ct.startDepth,
			InOpening7:            ct.inOpening7,
			InKeptHand:            ct.inKeptHand,
			InHandByTurn6:         ct.inHandByTurn6,
			EverInHand:            ct.everInHand,
			DrawnOwnTurn:          ct.drawnOwnTurn,
			DrawnHow:              ct.drawnHow,
			DrawnBy:               ct.drawnBy,
			FirstCastOwnTurn:      ct.firstCastOwnTurn,
			Casts:                 ct.casts,
			ManaSpent:             ct.manaSpent,
			CastsFromHand:         ct.castsFromHand,
			InHandAtEnd:           inHandAtEnd,
			OwnTurnsOnBattlefield: ct.ownTurnsOnBattlefield,
			DamageToPlayers:       ct.damageToPlayers,
			TargetedByOpponents:   ct.targetedByOpponents,
			FirstLeftBattlefield:  ct.firstLeftBattlefield,
		})
	}

	for _, ev := range evaluators {
		for _, mr := range ev.Rows(st) {
			var reason *string
			if mr.Reason != "" {
				r := mr.Reason
				reason = &r
			}
			out.Milestones = append(out.Milestones, store.Milestone{
				JobID:       in.Job.JobID,
				Seat:        mr.Seat,
				Deck:        mr.Deck,
				MilestoneID: mr.MilestoneID,
				Kind:        mr.Kind,
				Status:      mr.Status,
				OwnTurn:     mr.OwnTurn,
				Value:       mr.Value,
				Part:        mr.Part,
				Reason:      reason,
			})
		}
	}

	return out, nil
}

// combineHooks merges multiple board.Hooks into one, invoking each non-nil callback in order.
func combineHooks(list ...board.Hooks) board.Hooks {
	var (
		out      board.Hooks
		records  []func(*board.State, board.Rec)
		enters   []func(*board.State, *board.Card, board.Rec)
		leaves   []func(*board.State, *board.Card, string, board.Rec)
		resolves []func(*board.State, *board.Card, bool, board.Rec)
	)
	for _, h := range list {
		if h.Record != nil {
			records = append(records, h.Record)
		}
		if h.Enter != nil {
			enters = append(enters, h.Enter)
		}
		if h.Leave != nil {
			leaves = append(leaves, h.Leave)
		}
		if h.Resolve != nil {
			resolves = append(resolves, h.Resolve)
		}
	}
	if len(records) > 0 {
		out.Record = func(st *board.State, r board.Rec) {
			for _, fn := range records {
				fn(st, r)
			}
		}
	}
	if len(enters) > 0 {
		out.Enter = func(st *board.State, c *board.Card, r board.Rec) {
			for _, fn := range enters {
				fn(st, c, r)
			}
		}
	}
	if len(leaves) > 0 {
		out.Leave = func(st *board.State, c *board.Card, to string, r board.Rec) {
			for _, fn := range leaves {
				fn(st, c, to, r)
			}
		}
	}
	if len(resolves) > 0 {
		out.Resolve = func(st *board.State, c *board.Card, countered bool, r board.Rec) {
			for _, fn := range resolves {
				fn(st, c, countered, r)
			}
		}
	}
	return out
}
