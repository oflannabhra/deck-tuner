package reduce_test

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/oflannabhra/deck-tuner/internal/board"
	"github.com/oflannabhra/deck-tuner/internal/deckjson"
	"github.com/oflannabhra/deck-tuner/internal/events"
	"github.com/oflannabhra/deck-tuner/internal/jobs"
	"github.com/oflannabhra/deck-tuner/internal/reduce"
)

func openSQL(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open(%q): %v", path, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestReduceHandFixturesAndIncrementalRebuild(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "hand.sqlite")
	opts := reduce.Options{
		JobsPaths:    []string{"testdata/hand.jobs.jsonl"},
		ResultsPaths: []string{"testdata/hand.results.jsonl"},
		EventsPaths: []string{
			"testdata/hand-countered.events.jsonl",
			"testdata/hand-token.events.jsonl",
			"testdata/hand-lose.events.jsonl",
			"testdata/hand-dup.events.jsonl",
		},
		OutPath:     outPath,
		GameplanDir: "testdata/gameplans",
	}

	sum, err := reduce.Run(opts)
	if err != nil {
		t.Fatalf("Run 1: %v", err)
	}
	if sum.GamesAdded != 4 || sum.GamesSkipped != 0 || sum.DuplicatesDropped != 1 || sum.Refused != 0 {
		t.Fatalf("Run 1 summary = %+v, want added=4 skipped=0 dup=1 refused=0", sum)
	}

	raw := openSQL(t, outPath)

	// --- hand-countered ---
	type cardCheck struct {
		casts      int
		firstLeft  sql.NullString
		ownTurnsBF int
		targeted   int
		drawnHow   sql.NullString
		drawnTurn  sql.NullInt64
		drawnBy    sql.NullString
	}
	queryCard := func(jobID, ref string) cardCheck {
		t.Helper()
		var c cardCheck
		if err := raw.QueryRow(`
			SELECT casts, first_left_battlefield, own_turns_on_battlefield, targeted_by_opponents,
			       drawn_how, drawn_own_turn, drawn_by
			FROM game_cards WHERE job_id = ? AND ref = ?`, jobID, ref,
		).Scan(&c.casts, &c.firstLeft, &c.ownTurnsBF, &c.targeted, &c.drawnHow, &c.drawnTurn, &c.drawnBy); err != nil {
			t.Fatalf("query card %s/%s: %v", jobID, ref, err)
		}
		return c
	}

	// 2.51 (Llanowar Elves): casts 1, first_left_battlefield countered, own_turns_on_battlefield 0.
	c251 := queryCard("hand-countered", "2.51")
	if c251.casts != 1 || !c251.firstLeft.Valid || c251.firstLeft.String != "countered" || c251.ownTurnsBF != 0 {
		t.Errorf("hand-countered 2.51 = %+v, want casts=1 first_left=countered own_turns_bf=0", c251)
	}

	// 1.22 (Flumph): casts 1, first_left_battlefield exiled, targeted_by_opponents 1.
	c122 := queryCard("hand-countered", "1.22")
	if c122.casts != 1 || !c122.firstLeft.Valid || c122.firstLeft.String != "exiled" || c122.targeted != 1 {
		t.Errorf("hand-countered 1.22 = %+v, want casts=1 first_left=exiled targeted=1", c122)
	}

	// 1.1 (Arcane Denial): exiled from seat 1's library and cast by seat 3,
	// countered back to its owner's hand (no zone record: events carry no
	// stack moves), then cast from hand before any snap. The cast from hand
	// is the only evidence it was in hand.
	var c11Casts, c11FromHand, c11EverInHand, c11ByT6 int
	if err := raw.QueryRow(`
		SELECT casts, casts_from_hand, ever_in_hand, in_hand_by_turn_6
		FROM game_cards WHERE job_id = 'hand-countered' AND ref = '1.1'`,
	).Scan(&c11Casts, &c11FromHand, &c11EverInHand, &c11ByT6); err != nil {
		t.Fatalf("query 1.1: %v", err)
	}
	if c11Casts != 2 || c11FromHand != 1 || c11EverInHand != 1 || c11ByT6 != 1 {
		t.Errorf("hand-countered 1.1 casts=%d from_hand=%d ever_in_hand=%d by_t6=%d, want 2 1 1 1",
			c11Casts, c11FromHand, c11EverInHand, c11ByT6)
	}

	// 1.84 (Sol Ring): own_turns_on_battlefield 2 (seat 1's turns at t=5 and t=9).
	c184 := queryCard("hand-countered", "1.84")
	if c184.ownTurnsBF != 2 {
		t.Errorf("hand-countered 1.84 own_turns_on_battlefield = %d, want 2", c184.ownTurnsBF)
	}

	// Seat 1 turns rows for own turns 1, 2, 3 with mana_spent 1 (Sol Ring), 2 (Flumph), 0.
	rows, err := raw.Query(`
		SELECT own_turn, mana_spent FROM turns
		WHERE job_id = 'hand-countered' AND seat = 1
		ORDER BY own_turn`)
	if err != nil {
		t.Fatalf("query hand-countered turns: %v", err)
	}
	var gotTurns [][2]int
	for rows.Next() {
		var ot, ms int
		if err := rows.Scan(&ot, &ms); err != nil {
			t.Fatalf("scan turn: %v", err)
		}
		gotTurns = append(gotTurns, [2]int{ot, ms})
	}
	_ = rows.Close()
	wantTurns := [][2]int{{1, 1}, {2, 2}, {3, 0}}
	if !reflect.DeepEqual(gotTurns, wantTurns) {
		t.Errorf("hand-countered seat 1 turns (own_turn, mana_spent) = %v, want %v", gotTurns, wantTurns)
	}

	// Kept-hand cards have drawn_how 'opening', drawn_own_turn 0, drawn_by NULL;
	// draw records have drawn_how 'draw_step'.
	for _, ref := range []string{"1.22", "1.37", "1.65", "1.84", "1.85", "2.18", "2.19", "2.39", "2.51"} {
		c := queryCard("hand-countered", ref)
		if !c.drawnHow.Valid || c.drawnHow.String != "opening" || !c.drawnTurn.Valid || c.drawnTurn.Int64 != 0 || c.drawnBy.Valid {
			t.Errorf("hand-countered kept %s drawn = (%v, %v, %v), want (opening, 0, NULL)", ref, c.drawnHow, c.drawnTurn, c.drawnBy)
		}
	}
	for ref, wantTurn := range map[string]int64{
		"1.2": 1, "1.3": 2, "1.4": 3,
		"2.2": 1, "2.3": 2,
		"3.2": 1, "3.3": 2,
		"4.2": 1, "4.3": 2,
	} {
		c := queryCard("hand-countered", ref)
		if !c.drawnHow.Valid || c.drawnHow.String != "draw_step" || !c.drawnTurn.Valid || c.drawnTurn.Int64 != wantTurn || c.drawnBy.Valid {
			t.Errorf("hand-countered draw %s drawn = (%v, %v, %v), want (draw_step, %d, NULL)", ref, c.drawnHow, c.drawnTurn, c.drawnBy, wantTurn)
		}
	}

	// --- hand-token ---
	var tokenRows int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM game_cards WHERE job_id = 'hand-token' AND ref LIKE 't%'`).Scan(&tokenRows); err != nil {
		t.Fatalf("query token rows: %v", err)
	}
	if tokenRows != 0 {
		t.Errorf("hand-token token game_cards rows = %d, want 0", tokenRows)
	}
	c420 := queryCard("hand-token", "4.20")
	if c420.casts != 1 {
		t.Errorf("hand-token 4.20 casts = %d, want 1", c420.casts)
	}

	// --- hand-lose ---
	var (
		loseReason               sql.NullString
		loseGameTurn, loseOwnTrn sql.NullInt64
		elimFirst, place         int
	)
	if err := raw.QueryRow(`
		SELECT lose_reason, lose_game_turn, lose_own_turn, eliminated_first, place
		FROM game_seats WHERE job_id = 'hand-lose' AND seat = 3`,
	).Scan(&loseReason, &loseGameTurn, &loseOwnTrn, &elimFirst, &place); err != nil {
		t.Fatalf("query hand-lose seat 3: %v", err)
	}
	if !loseReason.Valid || loseReason.String != "life" ||
		!loseGameTurn.Valid || loseGameTurn.Int64 != 5 ||
		!loseOwnTrn.Valid || loseOwnTrn.Int64 != 1 ||
		elimFirst != 1 || place != 4 {
		t.Errorf("hand-lose seat 3 = (%v, %v, %v, elim=%d, place=%d), want (life, 5, 1, 1, 4)",
			loseReason, loseGameTurn, loseOwnTrn, elimFirst, place)
	}

	for seat, wantPlace := range map[int]int{1: 1, 2: 2, 4: 3} {
		var p int
		if err := raw.QueryRow(`SELECT place FROM game_seats WHERE job_id = 'hand-lose' AND seat = ?`, seat).Scan(&p); err != nil {
			t.Fatalf("query hand-lose seat %d place: %v", seat, err)
		}
		if p != wantPlace {
			t.Errorf("hand-lose seat %d place = %d, want %d", seat, p, wantPlace)
		}
	}

	var seat3Turns int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM turns WHERE job_id = 'hand-lose' AND seat = 3`).Scan(&seat3Turns); err != nil {
		t.Fatalf("count hand-lose seat 3 turns: %v", err)
	}
	if seat3Turns != 1 {
		t.Errorf("hand-lose seat 3 turns = %d, want 1", seat3Turns)
	}

	var dmg122 int
	if err := raw.QueryRow(`SELECT damage_to_players FROM game_cards WHERE job_id = 'hand-lose' AND ref = '1.22'`).Scan(&dmg122); err != nil {
		t.Fatalf("query hand-lose 1.22 damage: %v", err)
	}
	if dmg122 != 40 {
		t.Errorf("hand-lose 1.22 damage_to_players = %d, want 40", dmg122)
	}

	// --- hand-dup ---
	var dupCount int
	var dupEndReason string
	if err := raw.QueryRow(`SELECT COUNT(*), MIN(end_reason) FROM games WHERE job_id = 'hand-dup'`).Scan(&dupCount, &dupEndReason); err != nil {
		t.Fatalf("query hand-dup: %v", err)
	}
	if dupCount != 1 || dupEndReason != "turn_cap" {
		t.Errorf("hand-dup count=%d end_reason=%q, want 1, turn_cap", dupCount, dupEndReason)
	}

	// Verify inputs table recorded jobs, results, events, and deck files.
	inputKinds := map[string]int{}
	inRows, err := raw.Query(`SELECT kind, COUNT(*) FROM inputs GROUP BY kind`)
	if err != nil {
		t.Fatalf("query inputs: %v", err)
	}
	for inRows.Next() {
		var k string
		var n int
		if err := inRows.Scan(&k, &n); err != nil {
			t.Fatalf("scan inputs: %v", err)
		}
		inputKinds[k] = n
	}
	_ = inRows.Close()
	if inputKinds["jobs"] != 1 || inputKinds["results"] != 1 || inputKinds["events"] != 4 || inputKinds["deck"] != 4 {
		t.Errorf("inputs by kind = %v, want jobs=1 results=1 events=4 deck=4", inputKinds)
	}

	// --- Rerun without --rebuild adds nothing ---
	sum2, err := reduce.Run(opts)
	if err != nil {
		t.Fatalf("Run 2 (incremental): %v", err)
	}
	if sum2.GamesAdded != 0 || sum2.GamesSkipped != 4 || sum2.DuplicatesDropped != 1 || sum2.Refused != 0 {
		t.Fatalf("Run 2 summary = %+v, want added=0 skipped=4 dup=1 refused=0", sum2)
	}

	// --- Rerun with --rebuild rewrites all 4 games ---
	optsRebuild := opts
	optsRebuild.Rebuild = true
	sum3, err := reduce.Run(optsRebuild)
	if err != nil {
		t.Fatalf("Run 3 (rebuild): %v", err)
	}
	if sum3.GamesAdded != 4 || sum3.GamesSkipped != 0 || sum3.DuplicatesDropped != 1 || sum3.Refused != 0 {
		t.Fatalf("Run 3 summary = %+v, want added=4 skipped=0 dup=1 refused=0", sum3)
	}
}

func TestReducePhase3Fixtures(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "phase3.sqlite")
	eventPaths := []string{
		"testdata/aa1-1.events.jsonl.gz",
		"testdata/aa1-3.events.jsonl.gz",
		"testdata/ab-3.events.jsonl.gz",
		"testdata/xpos-116.events.jsonl.gz",
	}

	sum, err := reduce.Run(reduce.Options{
		JobsPaths:    []string{"testdata/jobs.jsonl"},
		ResultsPaths: []string{"testdata/results.jsonl"},
		EventsPaths:  eventPaths,
		OutPath:      outPath,
		Rebuild:      true,
		GameplanDir:  "testdata/gameplans",
	})
	if err != nil {
		t.Fatalf("Run phase3: %v", err)
	}
	if sum.GamesAdded != 4 || sum.Refused != 0 || len(sum.Warnings) != 0 {
		t.Fatalf("phase3 summary = %+v, want added=4 refused=0 warnings=0", sum)
	}

	raw := openSQL(t, outPath)

	// 4 games rows.
	var gameCount int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM games`).Scan(&gameCount); err != nil {
		t.Fatalf("count games: %v", err)
	}
	if gameCount != 4 {
		t.Fatalf("games count = %d, want 4", gameCount)
	}

	// 4 seats per game.
	seatCounts, err := raw.Query(`SELECT job_id, COUNT(*) FROM game_seats GROUP BY job_id`)
	if err != nil {
		t.Fatalf("count game_seats: %v", err)
	}
	seenJobs := 0
	for seatCounts.Next() {
		var jid string
		var cnt int
		if err := seatCounts.Scan(&jid, &cnt); err != nil {
			t.Fatalf("scan seat count: %v", err)
		}
		seenJobs++
		if cnt != 4 {
			t.Errorf("%s has %d seats, want 4", jid, cnt)
		}
	}
	_ = seatCounts.Close()
	if seenJobs != 4 {
		t.Fatalf("game_seats covers %d games, want 4", seenJobs)
	}

	// 100 game_cards rows per seat (verified against each seat's deck.json card count).
	deckSizes := map[string]int{}
	deckPaths, err := filepath.Glob("testdata/decks/*.deck.json")
	if err != nil {
		t.Fatalf("glob decks: %v", err)
	}
	for _, dp := range deckPaths {
		d, err := deckjson.LoadFile(dp)
		if err != nil {
			t.Fatalf("load deck %s: %v", dp, err)
		}
		deckSizes[d.Name] = len(d.Commanders) + len(d.Cards)
	}

	cardRows, err := raw.Query(`
		SELECT gs.job_id, gs.seat, gs.deck, COUNT(gc.ref)
		FROM game_seats gs
		LEFT JOIN game_cards gc ON gc.job_id = gs.job_id AND gc.seat = gs.seat
		GROUP BY gs.job_id, gs.seat, gs.deck`)
	if err != nil {
		t.Fatalf("count game_cards: %v", err)
	}
	for cardRows.Next() {
		var jid, deck string
		var seat, cnt int
		if err := cardRows.Scan(&jid, &seat, &deck, &cnt); err != nil {
			t.Fatalf("scan card count: %v", err)
		}
		want := deckSizes[deck]
		if want != 100 {
			t.Fatalf("unexpected fixture deck size for %s: %d", deck, want)
		}
		if cnt != want {
			t.Errorf("%s seat %d (%s) game_cards count = %d, want %d", jid, seat, deck, cnt, want)
		}
	}
	_ = cardRows.Close()

	// Count draw-step draws (draw records without "by") per seat from the event files
	// and compare against game_seats.own_turns.
	// Observed across all 16 seats in the 4 phase 3 fixtures: draw-step draws equal
	// own_turns minus 0 (in 4-player Commander the first player also draws on turn 1,
	// and no seat was eliminated before its draw step on its final turn).
	for _, ep := range eventPaths {
		gs, err := events.ReadFile(ep)
		if err != nil {
			t.Fatalf("ReadFile %s: %v", ep, err)
		}
		for _, g := range gs {
			recs, err := board.DecodeGame(g)
			if err != nil {
				t.Fatalf("DecodeGame %s: %v", g.JobID, err)
			}
			var drawStep [5]int
			for _, r := range recs {
				if r.K == "draw" && r.By == "" && r.Seat >= 1 && r.Seat <= 4 {
					drawStep[r.Seat]++
				}
			}
			for seat := 1; seat <= 4; seat++ {
				var ownTurns int
				if err := raw.QueryRow(`SELECT own_turns FROM game_seats WHERE job_id = ? AND seat = ?`, g.JobID, seat).Scan(&ownTurns); err != nil {
					t.Fatalf("query own_turns %s/%d: %v", g.JobID, seat, err)
				}
				if drawStep[seat] != ownTurns {
					t.Errorf("%s seat %d: draw_step draws = %d, own_turns = %d (want equal, diff 0)", g.JobID, seat, drawStep[seat], ownTurns)
				}
			}
		}
	}

	// casts_from_hand > 0 implies ever_in_hand = 1 for every row.
	var badHandCasts int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM game_cards WHERE casts_from_hand > 0 AND ever_in_hand = 0`).Scan(&badHandCasts); err != nil {
		t.Fatalf("check casts_from_hand: %v", err)
	}
	if badHandCasts != 0 {
		t.Errorf("found %d game_cards rows with casts_from_hand > 0 and ever_in_hand = 0", badHandCasts)
	}

	// events_sha256 equals the result line's.
	resList, err := jobs.ReadResults("testdata/results.jsonl")
	if err != nil {
		t.Fatalf("ReadResults: %v", err)
	}
	for _, r := range resList {
		var gotSHA string
		if err := raw.QueryRow(`SELECT events_sha256 FROM games WHERE job_id = ?`, r.JobID).Scan(&gotSHA); err != nil {
			t.Fatalf("query events_sha256 %s: %v", r.JobID, err)
		}
		if gotSHA != r.EventsSHA256 {
			t.Errorf("%s events_sha256 = %s, want %s", r.JobID, gotSHA, r.EventsSHA256)
		}
	}

	// aa1-3 and ab-3 have identical turns rows for seat 2's first 5 own turns.
	type turnSnap struct {
		ownTurn, gameTurn, lands, mana, manaSpent, handSize, libSize int
		creatures, power, cmdrCastable, life                         int
		oppLife                                                      string
		roles                                                        [11]int
	}
	readSeatTurns := func(jobID string, seat, limit int) []turnSnap {
		t.Helper()
		q, err := raw.Query(`
			SELECT own_turn, game_turn, lands, mana, mana_spent, hand_size, library_size,
			       creatures, power, cmdr_castable, life, opponents_life,
			       hand_land, hand_ramp, hand_draw, hand_removal, hand_wipe, hand_counter,
			       hand_protection, hand_defence, hand_threat, hand_engine, hand_utility_land
			FROM turns
			WHERE job_id = ? AND seat = ? AND own_turn <= ?
			ORDER BY own_turn`, jobID, seat, limit)
		if err != nil {
			t.Fatalf("query turns %s/%d: %v", jobID, seat, err)
		}
		defer q.Close()
		var out []turnSnap
		for q.Next() {
			var ts turnSnap
			if err := q.Scan(
				&ts.ownTurn, &ts.gameTurn, &ts.lands, &ts.mana, &ts.manaSpent,
				&ts.handSize, &ts.libSize, &ts.creatures, &ts.power, &ts.cmdrCastable,
				&ts.life, &ts.oppLife,
				&ts.roles[0], &ts.roles[1], &ts.roles[2], &ts.roles[3], &ts.roles[4],
				&ts.roles[5], &ts.roles[6], &ts.roles[7], &ts.roles[8], &ts.roles[9],
				&ts.roles[10],
			); err != nil {
				t.Fatalf("scan turn %s/%d: %v", jobID, seat, err)
			}
			out = append(out, ts)
		}
		return out
	}
	aa13 := readSeatTurns("aa1-3", 2, 5)
	ab3 := readSeatTurns("ab-3", 2, 5)
	if len(aa13) != 5 || !reflect.DeepEqual(aa13, ab3) {
		t.Errorf("aa1-3 vs ab-3 seat 2 first 5 turns differ:\naa1-3: %+v\nab-3:  %+v", aa13, ab3)
	}
}

func TestReduceDeckDriftRefusalsMissingResultAndDir(t *testing.T) {
	tmp := t.TempDir()

	// Prepare a modified deck.json whose hash differs (extra role tag) but name/slots/commanders match.
	origDeck, err := deckjson.LoadFile("testdata/decks/the-council-of-four.deck.json")
	if err != nil {
		t.Fatalf("load orig deck: %v", err)
	}
	driftedDeck := *origDeck
	driftedDeck.Cards = append([]deckjson.Card(nil), origDeck.Cards...)
	driftedDeck.Cards[0].Roles = append([]string(nil), driftedDeck.Cards[0].Roles...)
	driftedDeck.Cards[0].Roles = append(driftedDeck.Cards[0].Roles, "engine")
	driftedPath := filepath.Join(tmp, "drifted.deck.json")
	if err := driftedDeck.WriteFile(driftedPath); err != nil {
		t.Fatalf("write drifted deck: %v", err)
	}

	// Prepare a mismatched deck.json (wrong commander name) that must be refused.
	badDeck := *origDeck
	badDeck.Commanders = append([]deckjson.Card(nil), origDeck.Commanders...)
	badDeck.Commanders[0].Name = "Wrong Commander"
	badDeckPath := filepath.Join(tmp, "bad.deck.json")
	if err := badDeck.WriteFile(badDeckPath); err != nil {
		t.Fatalf("write bad deck: %v", err)
	}

	// Create a directory containing event files plus jobs/results files to test directory expansion.
	evDir := filepath.Join(tmp, "run")
	if err := os.MkdirAll(evDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	copyFile := func(src, dst string) {
		t.Helper()
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatalf("read %s: %v", src, err)
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
	}
	copyFile("testdata/hand-countered.events.jsonl", filepath.Join(evDir, "01-countered.jsonl"))
	copyFile("testdata/hand-token.events.jsonl", filepath.Join(evDir, "02-token.jsonl"))
	copyFile("testdata/hand-lose.events.jsonl", filepath.Join(evDir, "03-lose.jsonl"))

	// Build jobs:
	// - hand-countered uses drifted deck (should succeed + warn once)
	// - hand-token uses bad deck (should be refused, nothing written)
	// - hand-lose has valid job but no result line (should be skipped with warning)
	origJobs, err := jobs.ReadJobs("testdata/hand.jobs.jsonl")
	if err != nil {
		t.Fatalf("ReadJobs: %v", err)
	}
	var customJobs []jobs.Job
	for _, j := range origJobs {
		switch j.JobID {
		case "hand-countered":
			j.Seats[0].Deck = driftedPath
			customJobs = append(customJobs, j)
		case "hand-token":
			j.Seats[0].Deck = badDeckPath
			customJobs = append(customJobs, j)
		case "hand-lose":
			customJobs = append(customJobs, j)
		}
	}
	jobsPath := filepath.Join(evDir, "test.jobs.jsonl")
	jf, err := os.Create(jobsPath)
	if err != nil {
		t.Fatalf("create jobs: %v", err)
	}
	if err := jobs.WriteJobs(jf, customJobs); err != nil {
		t.Fatalf("WriteJobs: %v", err)
	}
	_ = jf.Close()

	// Build results: include hand-countered and hand-token, omit hand-lose.
	origResults, err := jobs.ReadResults("testdata/hand.results.jsonl")
	if err != nil {
		t.Fatalf("ReadResults: %v", err)
	}
	resultsPath := filepath.Join(evDir, "test.results.jsonl")
	var resLines []string
	for _, r := range origResults {
		if r.JobID == "hand-countered" || r.JobID == "hand-token" {
			b, _ := json.Marshal(r)
			resLines = append(resLines, string(b))
		}
	}
	if err := os.WriteFile(resultsPath, []byte(strings.Join(resLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("write results: %v", err)
	}

	outPath := filepath.Join(tmp, "out.sqlite")
	sum, err := reduce.Run(reduce.Options{
		JobsPaths:    []string{jobsPath},
		ResultsPaths: []string{resultsPath},
		EventsPaths:  []string{evDir},
		OutPath:      outPath,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if sum.GamesAdded != 1 || sum.Refused != 1 || len(sum.MissingResults) != 1 || sum.MissingResults[0] != "hand-lose" {
		t.Fatalf("summary = %+v, want added=1 refused=1 missing=[hand-lose]", sum)
	}

	// Verify drift warning was emitted and refusal names the deck.
	foundDriftWarn := false
	for _, w := range sum.Warnings {
		if strings.Contains(w, "deck.json differs from the one played (hash); slots and commanders match, using its current tags") {
			foundDriftWarn = true
		}
	}
	if !foundDriftWarn {
		t.Errorf("expected deck hash drift warning, got warnings=%v", sum.Warnings)
	}
	if len(sum.RefusedErrors) != 1 || !strings.Contains(sum.RefusedErrors[0], "the-council-of-four") {
		t.Errorf("expected refusal naming deck, got %v", sum.RefusedErrors)
	}

	// Verify nothing from the refused game (hand-token) or missing-result game (hand-lose) was written.
	raw := openSQL(t, outPath)
	for _, tbl := range []string{"games", "game_seats", "game_cards", "turns", "milestones"} {
		var badCount int
		if err := raw.QueryRow("SELECT COUNT(*) FROM " + tbl + " WHERE job_id IN ('hand-token', 'hand-lose')").Scan(&badCount); err != nil {
			t.Fatalf("query %s: %v", tbl, err)
		}
		if badCount != 0 {
			t.Errorf("%s has %d rows for refused/skipped games, want 0", tbl, badCount)
		}
	}

	// Also verify events_sha256 mismatch refuses the game and writes nothing.
	badRes := origResults[0] // hand-countered
	badRes.EventsSHA256 = strings.Repeat("0", 64)
	badResBytes, _ := json.Marshal(badRes)
	badResPath := filepath.Join(tmp, "bad.results.jsonl")
	if err := os.WriteFile(badResPath, append(badResBytes, '\n'), 0o644); err != nil {
		t.Fatalf("write bad results: %v", err)
	}
	outBadHash := filepath.Join(tmp, "badhash.sqlite")
	sumBad, err := reduce.Run(reduce.Options{
		JobsPaths:    []string{"testdata/hand.jobs.jsonl"},
		ResultsPaths: []string{badResPath},
		EventsPaths:  []string{"testdata/hand-countered.events.jsonl"},
		OutPath:      outBadHash,
	})
	if err != nil {
		t.Fatalf("Run bad hash: %v", err)
	}
	if sumBad.GamesAdded != 0 || sumBad.Refused != 1 {
		t.Fatalf("bad hash summary = %+v, want added=0 refused=1", sumBad)
	}
	rawBad := openSQL(t, outBadHash)
	var cnt int
	if err := rawBad.QueryRow(`SELECT COUNT(*) FROM games`).Scan(&cnt); err != nil {
		t.Fatalf("count badhash games: %v", err)
	}
	if cnt != 0 {
		t.Errorf("badhash games count = %d, want 0", cnt)
	}
}
