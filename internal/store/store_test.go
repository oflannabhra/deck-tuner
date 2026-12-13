package store_test

import (
	"database/sql"
	"math"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/oflannabhra/deck-tuner/internal/store"
)

func intPtr(v int) *int           { return &v }
func strPtr(v string) *string     { return &v }
func floatPtr(v float64) *float64 { return &v }

func openRawSQLite(t *testing.T, path string) *sql.DB {
	t.Helper()
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open(%q): %v", path, err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	return raw
}

func TestOpenReopenVersionAndRebuild(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "results.sqlite")

	db, err := store.Open(path, store.Options{Build: "test-build-1"})
	if err != nil {
		t.Fatalf("Open create: %v", err)
	}

	if err := db.AddInput("events/exp/01.jsonl.gz", "events", "sha-events-1"); err != nil {
		t.Fatalf("AddInput: %v", err)
	}
	// Duplicate (path, sha256) is a no-op for incremental runs.
	if err := db.AddInput("events/exp/01.jsonl.gz", "events", "sha-events-1"); err != nil {
		t.Fatalf("AddInput duplicate: %v", err)
	}

	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if err := tx.InsertGame(store.Game{
		JobID:         "job-init",
		Experiment:    "exp1",
		Arm:           "A",
		Seed:          42,
		Status:        "ok",
		EndReason:     "win",
		Winner:        intPtr(1),
		Places:        []int{1, 2, 3, 4},
		Turns:         20,
		Rounds:        5,
		FirstSeat:     1,
		WallMS:        1234,
		EngineVersion: "2.0.16",
		EngineBuild:   "2026-11-11",
		EventsSHA256:  "abc",
		EventsFile:    "events/exp/01.jsonl.gz",
	}); err != nil {
		t.Fatalf("InsertGame: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Verify schema objects, journal mode, and meta via plain SQL.
	raw := openRawSQLite(t, path)

	var journalMode string
	if err := raw.QueryRow("PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if journalMode == "wal" {
		t.Fatalf("expected WAL off, got journal_mode=%q", journalMode)
	}

	meta := map[string]string{}
	rows, err := raw.Query("SELECT key, value FROM meta")
	if err != nil {
		t.Fatalf("query meta: %v", err)
	}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatalf("scan meta: %v", err)
		}
		meta[k] = v
	}
	_ = rows.Close()

	if meta["schema_version"] != "1" {
		t.Fatalf("meta.schema_version = %q, want 1", meta["schema_version"])
	}
	if meta["reduce_build"] != "test-build-1" {
		t.Fatalf("meta.reduce_build = %q, want test-build-1", meta["reduce_build"])
	}
	if _, err := time.Parse(time.RFC3339, meta["created_at"]); err != nil {
		t.Fatalf("meta.created_at %q is not valid RFC3339: %v", meta["created_at"], err)
	}

	wantObjects := map[string]string{
		"meta":                             "table",
		"inputs":                           "table",
		"games":                            "table",
		"game_seats":                       "table",
		"game_cards":                       "table",
		"turns":                            "table",
		"milestones":                       "table",
		"deck_health":                      "view",
		"idx_game_seats_deck_test":         "index",
		"idx_game_cards_seat_name":         "index",
		"idx_milestones_deck_milestone_id": "index",
		"idx_games_experiment_arm":         "index",
		"idx_games_seed":                   "index",
	}
	gotObjects := map[string]string{}
	objRows, err := raw.Query("SELECT name, type FROM sqlite_master WHERE name NOT LIKE 'sqlite_%'")
	if err != nil {
		t.Fatalf("query sqlite_master: %v", err)
	}
	for objRows.Next() {
		var name, typ string
		if err := objRows.Scan(&name, &typ); err != nil {
			t.Fatalf("scan sqlite_master: %v", err)
		}
		gotObjects[name] = typ
	}
	_ = objRows.Close()
	for name, wantType := range wantObjects {
		if gotObjects[name] != wantType {
			t.Errorf("sqlite_master[%q] = %q, want %q", name, gotObjects[name], wantType)
		}
	}

	var inputCount int
	if err := raw.QueryRow("SELECT COUNT(*) FROM inputs").Scan(&inputCount); err != nil {
		t.Fatalf("count inputs: %v", err)
	}
	if inputCount != 1 {
		t.Fatalf("inputs count = %d, want 1", inputCount)
	}

	// Reopen works and preserves existing rows.
	db, err = store.Open(path, store.Options{Build: "test-build-2"})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	known, err := db.KnownJobs()
	if err != nil {
		t.Fatalf("KnownJobs after reopen: %v", err)
	}
	if !known["job-init"] || len(known) != 1 {
		t.Fatalf("KnownJobs = %v, want {job-init: true}", known)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close after reopen: %v", err)
	}

	// Bump schema_version to 2 and add an extra table/view to verify version check and Rebuild.
	if _, err := raw.Exec("UPDATE meta SET value = '2' WHERE key = 'schema_version'"); err != nil {
		t.Fatalf("bump schema_version: %v", err)
	}
	if _, err := raw.Exec("CREATE TABLE stray_table (id INTEGER); CREATE VIEW stray_view AS SELECT 1;"); err != nil {
		t.Fatalf("create stray objects: %v", err)
	}

	if _, err := store.Open(path, store.Options{}); err == nil {
		t.Fatalf("expected Open to refuse schema_version 2, got nil error")
	}

	// Rebuild drops all tables/views and recreates an empty schema_version 1 database.
	db, err = store.Open(path, store.Options{Rebuild: true, Build: "rebuilt-build"})
	if err != nil {
		t.Fatalf("Open Rebuild: %v", err)
	}
	known, err = db.KnownJobs()
	if err != nil {
		t.Fatalf("KnownJobs after rebuild: %v", err)
	}
	if len(known) != 0 {
		t.Fatalf("expected empty games after Rebuild, got %v", known)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close after rebuild: %v", err)
	}

	var ver, build string
	if err := raw.QueryRow("SELECT value FROM meta WHERE key = 'schema_version'").Scan(&ver); err != nil {
		t.Fatalf("query schema_version after rebuild: %v", err)
	}
	if err := raw.QueryRow("SELECT value FROM meta WHERE key = 'reduce_build'").Scan(&build); err != nil {
		t.Fatalf("query reduce_build after rebuild: %v", err)
	}
	if ver != "1" || build != "rebuilt-build" {
		t.Fatalf("meta after rebuild: version=%q build=%q, want 1 / rebuilt-build", ver, build)
	}
	var strayCount int
	if err := raw.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name IN ('stray_table', 'stray_view')").Scan(&strayCount); err != nil {
		t.Fatalf("query stray objects: %v", err)
	}
	if strayCount != 0 {
		t.Fatalf("expected stray objects to be dropped by Rebuild, found %d", strayCount)
	}
	if err := raw.QueryRow("SELECT COUNT(*) FROM inputs").Scan(&inputCount); err != nil {
		t.Fatalf("count inputs after rebuild: %v", err)
	}
	if inputCount != 0 {
		t.Fatalf("expected inputs to be empty after Rebuild, got %d", inputCount)
	}
}

func TestInsertReadNullsDuplicateKnownAndDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.sqlite")
	db, err := store.Open(path, store.Options{Build: "test"})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}

	// Insert game-1 with nullable fields set to nil (Pod, TestSeat, CensorReason, TestPlace)
	// and Winner non-nil.
	if err := tx.InsertGame(store.Game{
		JobID:         "job-1",
		Experiment:    "phase4-test",
		Arm:           "A",
		Seed:          101,
		Pod:           nil,
		TestSeat:      nil,
		Status:        "ok",
		EndReason:     "win",
		Censored:      false,
		CensorReason:  nil,
		Winner:        intPtr(2),
		Places:        []int{2, 3, 4, 1},
		Turns:         31,
		Rounds:        8,
		FirstSeat:     3,
		WallMS:        41234,
		EngineVersion: "2.0.16",
		EngineBuild:   "2026-11-11",
		EventsSHA256:  "deadbeef",
		EventsFile:    "events/phase4-test/0001.jsonl.gz",
		TestPlace:     nil,
	}); err != nil {
		t.Fatalf("InsertGame job-1: %v", err)
	}

	seats := []store.Seat{
		{
			JobID: "job-1", Seat: 1, Deck: "council", DeckPath: "decks/council.deck.json",
			DeckSHA256: "sha1", Test: false, Place: 4, Mulligans: 1, OwnTurns: 5,
			LoseReason: strPtr("life"), LoseGameTurn: intPtr(19), LoseOwnTurn: intPtr(5),
			EliminatedFirst: true, CmdrFirstCastOwnTurn: nil, CmdrCasts: 0,
		},
		{
			JobID: "job-1", Seat: 2, Deck: "animar", DeckPath: "decks/animar.deck.json",
			DeckSHA256: "sha2", Test: true, Place: 1, Mulligans: 0, OwnTurns: 8,
			LoseReason: nil, LoseGameTurn: nil, LoseOwnTurn: nil,
			EliminatedFirst: false, CmdrFirstCastOwnTurn: intPtr(3), CmdrCasts: 2,
		},
		{
			JobID: "job-1", Seat: 3, Deck: "pantlaza", DeckPath: "decks/pantlaza.deck.json",
			DeckSHA256: "sha3", Test: false, Place: 2, Mulligans: 0, OwnTurns: 8,
			LoseReason: strPtr("commander_damage"), LoseGameTurn: intPtr(31), LoseOwnTurn: intPtr(8),
			EliminatedFirst: false, CmdrFirstCastOwnTurn: intPtr(5), CmdrCasts: 1,
		},
		{
			JobID: "job-1", Seat: 4, Deck: "extus", DeckPath: "decks/extus.deck.json",
			DeckSHA256: "sha4", Test: false, Place: 3, Mulligans: 2, OwnTurns: 7,
			LoseReason: strPtr("life"), LoseGameTurn: intPtr(27), LoseOwnTurn: intPtr(7),
			EliminatedFirst: false, CmdrFirstCastOwnTurn: intPtr(4), CmdrCasts: 1,
		},
	}
	for _, s := range seats {
		if err := tx.InsertSeat(s); err != nil {
			t.Fatalf("InsertSeat %d: %v", s.Seat, err)
		}
	}

	cards := []store.Card{
		// Commander row: StartDepth, DrawnOwnTurn, DrawnHow, DrawnBy are NULL.
		{
			JobID: "job-1", Seat: 2, Slot: 0, CommanderIndex: 1, Ref: "2.c1",
			Name: "Animar, Soul of Elements", StartDepth: nil,
			InOpening7: false, InKeptHand: false, InHandByTurn6: false, EverInHand: false,
			DrawnOwnTurn: nil, DrawnHow: nil, DrawnBy: nil,
			FirstCastOwnTurn: intPtr(3), Casts: 2, ManaSpent: 8, CastsFromHand: 0,
			InHandAtEnd: false, OwnTurnsOnBattlefield: 5, DamageToPlayers: 14,
			TargetedByOpponents: 2, FirstLeftBattlefield: strPtr("destroyed_or_died"),
		},
		// Opening hand library card: DrawnBy, FirstCastOwnTurn, FirstLeftBattlefield are NULL.
		{
			JobID: "job-1", Seat: 2, Slot: 17, CommanderIndex: 0, Ref: "2.17",
			Name: "Sol Ring", StartDepth: intPtr(3),
			InOpening7: true, InKeptHand: true, InHandByTurn6: true, EverInHand: true,
			DrawnOwnTurn: intPtr(0), DrawnHow: strPtr("opening"), DrawnBy: nil,
			FirstCastOwnTurn: nil, Casts: 0, ManaSpent: 0, CastsFromHand: 0,
			InHandAtEnd: true, OwnTurnsOnBattlefield: 0, DamageToPlayers: 0,
			TargetedByOpponents: 0, FirstLeftBattlefield: nil,
		},
		// Effect-drawn card: DrawnBy non-null.
		{
			JobID: "job-1", Seat: 2, Slot: 42, CommanderIndex: 0, Ref: "2.42",
			Name: "Beast Whisperer", StartDepth: intPtr(12),
			InOpening7: false, InKeptHand: false, InHandByTurn6: true, EverInHand: true,
			DrawnOwnTurn: intPtr(4), DrawnHow: strPtr("effect"), DrawnBy: strPtr("Rhystic Study"),
			FirstCastOwnTurn: intPtr(4), Casts: 1, ManaSpent: 4, CastsFromHand: 1,
			InHandAtEnd: false, OwnTurnsOnBattlefield: 4, DamageToPlayers: 2,
			TargetedByOpponents: 1, FirstLeftBattlefield: strPtr("exiled"),
		},
	}
	for _, c := range cards {
		if err := tx.InsertCard(c); err != nil {
			t.Fatalf("InsertCard %s: %v", c.Ref, err)
		}
	}

	turns := []store.Turn{
		{
			JobID: "job-1", Seat: 2, OwnTurn: 5, GameTurn: 18,
			Lands: 5, Mana: 7, ManaSpent: 6, HandSize: 4, LibrarySize: 82,
			Creatures: 3, Power: 11, CmdrCastable: true, Life: 36,
			OpponentsLife: []*int{nil, intPtr(30), intPtr(25)},
			HandRoles: map[string]int{
				"land":         1,
				"ramp":         2,
				"draw":         3,
				"removal":      4,
				"wipe":         5,
				"counter":      6,
				"protection":   7,
				"defence":      8,
				"threat":       9,
				"engine":       10,
				"utility_land": 11,
			},
		},
		{
			JobID: "job-1", Seat: 2, OwnTurn: 6, GameTurn: 22,
			Lands: 6, Mana: 8, ManaSpent: 4, HandSize: 2, LibrarySize: 81,
			Creatures: 4, Power: 15, CmdrCastable: false, Life: 34,
			OpponentsLife: nil,
			HandRoles:     nil,
		},
	}
	for _, tr := range turns {
		if err := tx.InsertTurn(tr); err != nil {
			t.Fatalf("InsertTurn %d: %v", tr.OwnTurn, err)
		}
	}

	milestones := []store.Milestone{
		{
			JobID: "job-1", Seat: 2, Deck: "animar", MilestoneID: "cast_cmdr",
			Kind: "cast", Status: "reached", OwnTurn: intPtr(3), Value: nil,
			Part: "", Reason: nil,
		},
		{
			JobID: "job-1", Seat: 2, Deck: "animar", MilestoneID: "draw_rate",
			Kind: "rate", Status: "value", OwnTurn: nil, Value: floatPtr(1.75),
			Part: "also", Reason: nil,
		},
		{
			JobID: "job-1", Seat: 2, Deck: "animar", MilestoneID: "trample_excess",
			Kind: "rate", Status: "unsupported", OwnTurn: nil, Value: nil,
			Part: "", Reason: strPtr("not in schema 1"),
		},
	}
	for _, m := range milestones {
		if err := tx.InsertMilestone(m); err != nil {
			t.Fatalf("InsertMilestone %s: %v", m.MilestoneID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit job-1: %v", err)
	}

	// Read back with plain SQL and verify values + NULL round-trips.
	raw := openRawSQLite(t, path)

	var (
		pod, censorReason      sql.NullString
		testSeat, winner, tPlc sql.NullInt64
		placesJSON             string
		censored               int
	)
	if err := raw.QueryRow(`
		SELECT pod, test_seat, censored, censor_reason, winner, places, test_place
		FROM games WHERE job_id = 'job-1'`,
	).Scan(&pod, &testSeat, &censored, &censorReason, &winner, &placesJSON, &tPlc); err != nil {
		t.Fatalf("select game: %v", err)
	}
	if pod.Valid || testSeat.Valid || censorReason.Valid || tPlc.Valid {
		t.Fatalf("expected NULLs for pod/test_seat/censor_reason/test_place, got %+v %+v %+v %+v", pod, testSeat, censorReason, tPlc)
	}
	if !winner.Valid || winner.Int64 != 2 {
		t.Fatalf("winner = %+v, want 2", winner)
	}
	if censored != 0 {
		t.Fatalf("censored = %d, want 0", censored)
	}
	if placesJSON != "[2,3,4,1]" {
		t.Fatalf("places = %q, want [2,3,4,1]", placesJSON)
	}

	// Check seat 1 (NULL cmdr_first_cast_own_turn, eliminated_first=1) and seat 2 (NULL lose_*).
	var (
		loseReason               sql.NullString
		loseGameTurn, loseOwnTrn sql.NullInt64
		cmdrFirst                sql.NullInt64
		elimFirst, seatTest      int
	)
	if err := raw.QueryRow(`
		SELECT test, lose_reason, lose_game_turn, lose_own_turn, eliminated_first, cmdr_first_cast_own_turn
		FROM game_seats WHERE job_id = 'job-1' AND seat = 1`,
	).Scan(&seatTest, &loseReason, &loseGameTurn, &loseOwnTrn, &elimFirst, &cmdrFirst); err != nil {
		t.Fatalf("select seat 1: %v", err)
	}
	if seatTest != 0 || elimFirst != 1 || !loseReason.Valid || loseReason.String != "life" ||
		!loseGameTurn.Valid || loseGameTurn.Int64 != 19 || !loseOwnTrn.Valid || loseOwnTrn.Int64 != 5 || cmdrFirst.Valid {
		t.Fatalf("seat 1 mismatch: test=%d elim=%d lose=(%v,%v,%v) cmdrFirst=%v",
			seatTest, elimFirst, loseReason, loseGameTurn, loseOwnTrn, cmdrFirst)
	}

	if err := raw.QueryRow(`
		SELECT test, lose_reason, lose_game_turn, lose_own_turn, eliminated_first, cmdr_first_cast_own_turn
		FROM game_seats WHERE job_id = 'job-1' AND seat = 2`,
	).Scan(&seatTest, &loseReason, &loseGameTurn, &loseOwnTrn, &elimFirst, &cmdrFirst); err != nil {
		t.Fatalf("select seat 2: %v", err)
	}
	if seatTest != 1 || elimFirst != 0 || loseReason.Valid || loseGameTurn.Valid || loseOwnTrn.Valid ||
		!cmdrFirst.Valid || cmdrFirst.Int64 != 3 {
		t.Fatalf("seat 2 mismatch: test=%d elim=%d lose=(%v,%v,%v) cmdrFirst=%v",
			seatTest, elimFirst, loseReason, loseGameTurn, loseOwnTrn, cmdrFirst)
	}

	// Check commander card NULLs and non-NULLs.
	var (
		startDepth, drawnTurn, firstCast sql.NullInt64
		drawnHow, drawnBy, firstLeft     sql.NullString
		everInHand, castsFromHand        int
	)
	if err := raw.QueryRow(`
		SELECT start_depth, ever_in_hand, drawn_own_turn, drawn_how, drawn_by, first_cast_own_turn, casts_from_hand, first_left_battlefield
		FROM game_cards WHERE job_id = 'job-1' AND seat = 2 AND slot = 0 AND commander_index = 1`,
	).Scan(&startDepth, &everInHand, &drawnTurn, &drawnHow, &drawnBy, &firstCast, &castsFromHand, &firstLeft); err != nil {
		t.Fatalf("select commander card: %v", err)
	}
	if startDepth.Valid || drawnTurn.Valid || drawnHow.Valid || drawnBy.Valid || everInHand != 0 || castsFromHand != 0 {
		t.Fatalf("expected commander start_depth/drawn_* NULL and ever_in_hand=0/casts_from_hand=0, got %v %v %v %v ever=%d cfh=%d",
			startDepth, drawnTurn, drawnHow, drawnBy, everInHand, castsFromHand)
	}
	if !firstCast.Valid || firstCast.Int64 != 3 || !firstLeft.Valid || firstLeft.String != "destroyed_or_died" {
		t.Fatalf("commander cast/left mismatch: %v %v", firstCast, firstLeft)
	}

	if err := raw.QueryRow(`
		SELECT ever_in_hand, casts_from_hand
		FROM game_cards WHERE job_id = 'job-1' AND seat = 2 AND slot = 42 AND commander_index = 0`,
	).Scan(&everInHand, &castsFromHand); err != nil {
		t.Fatalf("select card 2.42: %v", err)
	}
	if everInHand != 1 || castsFromHand != 1 {
		t.Fatalf("card 2.42 ever_in_hand=%d casts_from_hand=%d, want 1, 1", everInHand, castsFromHand)
	}

	// Check turn 5 JSON and all 11 role columns.
	var (
		oppLifeJSON  string
		cmdrCastable int
		r            [11]int
	)
	if err := raw.QueryRow(`
		SELECT cmdr_castable, opponents_life,
			hand_land, hand_ramp, hand_draw, hand_removal, hand_wipe, hand_counter,
			hand_protection, hand_defence, hand_threat, hand_engine, hand_utility_land
		FROM turns WHERE job_id = 'job-1' AND seat = 2 AND own_turn = 5`,
	).Scan(&cmdrCastable, &oppLifeJSON,
		&r[0], &r[1], &r[2], &r[3], &r[4], &r[5], &r[6], &r[7], &r[8], &r[9], &r[10]); err != nil {
		t.Fatalf("select turn 5: %v", err)
	}
	if cmdrCastable != 1 || oppLifeJSON != "[null,30,25]" {
		t.Fatalf("turn 5 cmdr_castable=%d opponents_life=%q", cmdrCastable, oppLifeJSON)
	}
	for i, got := range r {
		if got != i+1 {
			t.Errorf("turn 5 role column %d = %d, want %d", i, got, i+1)
		}
	}

	// Check turn 6 nil map/slice defaults.
	if err := raw.QueryRow(`
		SELECT cmdr_castable, opponents_life,
			hand_land, hand_ramp, hand_draw, hand_removal, hand_wipe, hand_counter,
			hand_protection, hand_defence, hand_threat, hand_engine, hand_utility_land
		FROM turns WHERE job_id = 'job-1' AND seat = 2 AND own_turn = 6`,
	).Scan(&cmdrCastable, &oppLifeJSON,
		&r[0], &r[1], &r[2], &r[3], &r[4], &r[5], &r[6], &r[7], &r[8], &r[9], &r[10]); err != nil {
		t.Fatalf("select turn 6: %v", err)
	}
	if cmdrCastable != 0 || oppLifeJSON != "[]" {
		t.Fatalf("turn 6 cmdr_castable=%d opponents_life=%q", cmdrCastable, oppLifeJSON)
	}
	for i, got := range r {
		if got != 0 {
			t.Errorf("turn 6 role column %d = %d, want 0", i, got)
		}
	}

	// Check milestones NULL round-trips.
	var (
		mTurn   sql.NullInt64
		mVal    sql.NullFloat64
		mReason sql.NullString
	)
	if err := raw.QueryRow(`
		SELECT own_turn, value, reason FROM milestones
		WHERE job_id = 'job-1' AND seat = 2 AND milestone_id = 'draw_rate' AND part = 'also'`,
	).Scan(&mTurn, &mVal, &mReason); err != nil {
		t.Fatalf("select milestone draw_rate: %v", err)
	}
	if mTurn.Valid || !mVal.Valid || mVal.Float64 != 1.75 || mReason.Valid {
		t.Fatalf("milestone draw_rate = (%v, %v, %v), want (NULL, 1.75, NULL)", mTurn, mVal, mReason)
	}

	if err := raw.QueryRow(`
		SELECT own_turn, value, reason FROM milestones
		WHERE job_id = 'job-1' AND seat = 2 AND milestone_id = 'trample_excess' AND part = ''`,
	).Scan(&mTurn, &mVal, &mReason); err != nil {
		t.Fatalf("select milestone trample_excess: %v", err)
	}
	if mTurn.Valid || mVal.Valid || !mReason.Valid || mReason.String != "not in schema 1" {
		t.Fatalf("milestone trample_excess = (%v, %v, %v), want (NULL, NULL, 'not in schema 1')", mTurn, mVal, mReason)
	}

	// KnownJobs returns job-1.
	known, err := db.KnownJobs()
	if err != nil {
		t.Fatalf("KnownJobs: %v", err)
	}
	if len(known) != 1 || !known["job-1"] {
		t.Fatalf("KnownJobs = %v, want {job-1: true}", known)
	}

	// Duplicate job_id insert must fail.
	dupTx, err := db.Begin()
	if err != nil {
		t.Fatalf("Begin dup: %v", err)
	}
	if err := dupTx.InsertGame(store.Game{
		JobID: "job-1", Status: "ok", EndReason: "win",
	}); err == nil {
		t.Fatalf("expected duplicate job_id insert to fail, got nil error")
	}
	if err := dupTx.Rollback(); err != nil {
		t.Fatalf("Rollback dup: %v", err)
	}

	// Insert a second job to verify DeleteJob only deletes the targeted job.
	tx2, err := db.Begin()
	if err != nil {
		t.Fatalf("Begin job-2: %v", err)
	}
	if err := tx2.InsertGame(store.Game{JobID: "job-2", Status: "ok", EndReason: "draw"}); err != nil {
		t.Fatalf("InsertGame job-2: %v", err)
	}
	if err := tx2.InsertSeat(store.Seat{JobID: "job-2", Seat: 1, Deck: "council", Place: 1}); err != nil {
		t.Fatalf("InsertSeat job-2: %v", err)
	}
	if err := tx2.InsertCard(store.Card{JobID: "job-2", Seat: 1, Slot: 1, Ref: "1.1", Name: "Plains"}); err != nil {
		t.Fatalf("InsertCard job-2: %v", err)
	}
	if err := tx2.InsertTurn(store.Turn{JobID: "job-2", Seat: 1, OwnTurn: 1, GameTurn: 1}); err != nil {
		t.Fatalf("InsertTurn job-2: %v", err)
	}
	if err := tx2.InsertMilestone(store.Milestone{JobID: "job-2", Seat: 1, Deck: "council", MilestoneID: "m1", Kind: "cast", Status: "not_reached"}); err != nil {
		t.Fatalf("InsertMilestone job-2: %v", err)
	}
	if err := tx2.Commit(); err != nil {
		t.Fatalf("Commit job-2: %v", err)
	}

	// DeleteJob removes job-1 from every table while preserving job-2.
	if err := db.DeleteJob("job-1"); err != nil {
		t.Fatalf("DeleteJob: %v", err)
	}
	for _, tbl := range []string{"games", "game_seats", "game_cards", "turns", "milestones"} {
		var c1, c2 int
		if err := raw.QueryRow("SELECT COUNT(*) FROM " + tbl + " WHERE job_id = 'job-1'").Scan(&c1); err != nil {
			t.Fatalf("count %s job-1: %v", tbl, err)
		}
		if err := raw.QueryRow("SELECT COUNT(*) FROM " + tbl + " WHERE job_id = 'job-2'").Scan(&c2); err != nil {
			t.Fatalf("count %s job-2: %v", tbl, err)
		}
		if c1 != 0 {
			t.Errorf("%s still has %d rows for deleted job-1", tbl, c1)
		}
		if c2 != 1 {
			t.Errorf("%s has %d rows for job-2, want 1", tbl, c2)
		}
	}

	known, err = db.KnownJobs()
	if err != nil {
		t.Fatalf("KnownJobs after delete: %v", err)
	}
	if len(known) != 1 || !known["job-2"] {
		t.Fatalf("KnownJobs after delete = %v, want {job-2: true}", known)
	}
}

func TestDeckHealthView(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.sqlite")
	db, err := store.Open(path, store.Options{Build: "test"})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}

	insertTurns := func(jobID string, seat int, specs [][3]int) {
		t.Helper()
		for i, sp := range specs {
			ownTurn := i + 1
			if err := tx.InsertTurn(store.Turn{
				JobID:     jobID,
				Seat:      seat,
				OwnTurn:   ownTurn,
				GameTurn:  (ownTurn-1)*4 + seat,
				Lands:     sp[0],
				Mana:      sp[1],
				ManaSpent: sp[2],
				Life:      40,
			}); err != nil {
				t.Fatalf("InsertTurn %s/%d/%d: %v", jobID, seat, ownTurn, err)
			}
		}
	}

	// Game 1: status=ok, censored=0, end_reason=win, winner=1.
	if err := tx.InsertGame(store.Game{
		JobID: "g1", Experiment: "exp", Arm: "A", Seed: 1,
		TestSeat: intPtr(1), TestPlace: intPtr(1),
		Status: "ok", EndReason: "win", Censored: false,
		Winner: intPtr(1), Places: []int{1, 2, 3, 4}, Turns: 28, Rounds: 7, FirstSeat: 1,
	}); err != nil {
		t.Fatalf("InsertGame g1: %v", err)
	}
	for _, s := range []store.Seat{
		{JobID: "g1", Seat: 1, Deck: "alpha", Test: true, Place: 1, Mulligans: 1, OwnTurns: 7, CmdrFirstCastOwnTurn: intPtr(3), CmdrCasts: 2},
		{JobID: "g1", Seat: 2, Deck: "beta", Test: false, Place: 2, Mulligans: 0, OwnTurns: 7, CmdrFirstCastOwnTurn: intPtr(4), CmdrCasts: 1},
		{JobID: "g1", Seat: 3, Deck: "gamma", Test: false, Place: 3, Mulligans: 2, OwnTurns: 5, CmdrFirstCastOwnTurn: intPtr(5), CmdrCasts: 1},
		{JobID: "g1", Seat: 4, Deck: "delta", Test: false, Place: 4, Mulligans: 0, OwnTurns: 5, EliminatedFirst: true, CmdrFirstCastOwnTurn: nil, CmdrCasts: 0},
	} {
		if err := tx.InsertSeat(s); err != nil {
			t.Fatalf("InsertSeat g1/%d: %v", s.Seat, err)
		}
	}
	// [lands, mana, mana_spent] for own turns 1..N.
	insertTurns("g1", 1, [][3]int{
		{1, 1, 1}, {2, 2, 2}, {3, 3, 2}, {4, 5, 4}, {5, 5, 5}, {6, 6, 4}, {7, 7, 7},
	})
	insertTurns("g1", 2, [][3]int{
		{1, 2, 1}, {2, 2, 1}, {2, 2, 1}, {3, 2, 1}, {4, 2, 1}, {5, 2, 1}, {6, 2, 1},
	})
	insertTurns("g1", 3, [][3]int{
		{1, 2, 2}, {2, 2, 2}, {3, 2, 2}, {4, 2, 2}, {5, 2, 2},
	})
	insertTurns("g1", 4, [][3]int{
		{1, 0, 0}, {1, 0, 0}, {1, 0, 0}, {2, 0, 0}, {2, 0, 0},
	})

	// Game 2: status=ok, censored=0, end_reason=turn_cap (place=1 must NOT count as a win).
	if err := tx.InsertGame(store.Game{
		JobID: "g2", Experiment: "exp", Arm: "A", Seed: 2,
		TestSeat: intPtr(1), TestPlace: intPtr(1),
		Status: "ok", EndReason: "turn_cap", Censored: false,
		Winner: nil, Places: []int{1, 2, 3, 4}, Turns: 28, Rounds: 7, FirstSeat: 1,
	}); err != nil {
		t.Fatalf("InsertGame g2: %v", err)
	}
	for _, s := range []store.Seat{
		{JobID: "g2", Seat: 1, Deck: "alpha", Test: true, Place: 1, Mulligans: 0, OwnTurns: 7, CmdrFirstCastOwnTurn: intPtr(6), CmdrCasts: 1},
		{JobID: "g2", Seat: 2, Deck: "beta", Test: false, Place: 2, Mulligans: 0, OwnTurns: 7, CmdrFirstCastOwnTurn: nil, CmdrCasts: 0},
		{JobID: "g2", Seat: 3, Deck: "gamma", Test: false, Place: 3, Mulligans: 1, OwnTurns: 7, CmdrFirstCastOwnTurn: intPtr(4), CmdrCasts: 1},
		{JobID: "g2", Seat: 4, Deck: "delta", Test: false, Place: 4, Mulligans: 0, OwnTurns: 5, EliminatedFirst: false, CmdrFirstCastOwnTurn: nil, CmdrCasts: 0},
	} {
		if err := tx.InsertSeat(s); err != nil {
			t.Fatalf("InsertSeat g2/%d: %v", s.Seat, err)
		}
	}
	insertTurns("g2", 1, [][3]int{
		{1, 1, 0}, {2, 2, 2}, {4, 4, 4}, {4, 4, 2}, {6, 6, 4}, {6, 6, 4}, {8, 8, 0},
	})
	insertTurns("g2", 2, [][3]int{
		{1, 3, 3}, {2, 3, 3}, {3, 3, 3}, {4, 3, 3}, {5, 3, 3}, {6, 3, 3}, {7, 3, 3},
	})
	insertTurns("g2", 3, [][3]int{
		{1, 5, 3}, {2, 5, 3}, {3, 5, 3}, {4, 5, 3}, {4, 5, 3}, {5, 5, 3}, {6, 5, 3},
	})
	insertTurns("g2", 4, [][3]int{
		{1, 0, 0}, {2, 0, 0}, {2, 0, 0}, {3, 0, 0}, {4, 0, 0},
	})

	// Game 3: censored=1 (must be excluded from deck_health despite extreme values).
	if err := tx.InsertGame(store.Game{
		JobID: "g3", Experiment: "exp", Arm: "A", Seed: 3,
		TestSeat: intPtr(1), TestPlace: intPtr(1),
		Status: "ok", EndReason: "stopped", Censored: true, CensorReason: strPtr("clock"),
		Winner: nil, Places: []int{1, 2, 3, 4}, Turns: 28, Rounds: 7, FirstSeat: 1,
	}); err != nil {
		t.Fatalf("InsertGame g3: %v", err)
	}
	for _, s := range []store.Seat{
		{JobID: "g3", Seat: 1, Deck: "alpha", Test: true, Place: 1, Mulligans: 5, OwnTurns: 7, EliminatedFirst: true, CmdrFirstCastOwnTurn: intPtr(1), CmdrCasts: 9},
		{JobID: "g3", Seat: 2, Deck: "beta", Test: false, Place: 2, Mulligans: 5, OwnTurns: 7, EliminatedFirst: true, CmdrFirstCastOwnTurn: intPtr(1), CmdrCasts: 9},
		{JobID: "g3", Seat: 3, Deck: "gamma", Test: false, Place: 3, Mulligans: 5, OwnTurns: 7, EliminatedFirst: true, CmdrFirstCastOwnTurn: intPtr(1), CmdrCasts: 9},
		{JobID: "g3", Seat: 4, Deck: "delta", Test: false, Place: 4, Mulligans: 5, OwnTurns: 7, EliminatedFirst: true, CmdrFirstCastOwnTurn: intPtr(1), CmdrCasts: 9},
	} {
		if err := tx.InsertSeat(s); err != nil {
			t.Fatalf("InsertSeat g3/%d: %v", s.Seat, err)
		}
		insertTurns("g3", s.Seat, [][3]int{
			{99, 100, 100}, {99, 100, 100}, {99, 100, 100}, {99, 100, 100}, {99, 100, 100}, {99, 100, 100}, {99, 100, 100},
		})
	}

	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	type healthRow struct {
		deck                string
		test                int
		games               int
		winRate             float64
		mulliganRate        float64
		medianLandsT3       sql.NullFloat64
		medianLandsT5       sql.NullFloat64
		medianLandsT7       sql.NullFloat64
		manaUseT6           sql.NullFloat64
		cmdrCastRate        float64
		medianCmdrFirstCast sql.NullFloat64
		eliminatedFirstRate float64
	}

	raw := openRawSQLite(t, path)
	queryHealth := func() map[string]healthRow {
		t.Helper()
		rows, err := raw.Query(`
			SELECT deck, test, games, win_rate, mulligan_rate,
				median_lands_t3, median_lands_t5, median_lands_t7,
				mana_use_t6, cmdr_cast_rate, median_cmdr_first_cast,
				eliminated_first_rate
			FROM deck_health
			ORDER BY deck, test`)
		if err != nil {
			t.Fatalf("query deck_health: %v", err)
		}
		defer rows.Close()

		got := make(map[string]healthRow)
		for rows.Next() {
			var r healthRow
			if err := rows.Scan(
				&r.deck, &r.test, &r.games, &r.winRate, &r.mulliganRate,
				&r.medianLandsT3, &r.medianLandsT5, &r.medianLandsT7,
				&r.manaUseT6, &r.cmdrCastRate, &r.medianCmdrFirstCast,
				&r.eliminatedFirstRate,
			); err != nil {
				t.Fatalf("scan deck_health: %v", err)
			}
			got[r.deck] = r
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("iterate deck_health: %v", err)
		}
		return got
	}

	assertFloat := func(deck, field string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-9 {
			t.Errorf("%s.%s = %.12f, want %.12f", deck, field, got, want)
		}
	}
	assertNullFloat := func(deck, field string, got sql.NullFloat64, want *float64) {
		t.Helper()
		if want == nil {
			if got.Valid {
				t.Errorf("%s.%s = %v, want NULL", deck, field, got.Float64)
			}
			return
		}
		if !got.Valid {
			t.Errorf("%s.%s = NULL, want %v", deck, field, *want)
			return
		}
		if math.Abs(got.Float64-*want) > 1e-9 {
			t.Errorf("%s.%s = %.12f, want %.12f", deck, field, got.Float64, *want)
		}
	}

	want := map[string]struct {
		test                int
		games               int
		winRate             float64
		mulliganRate        float64
		medianLandsT3       *float64
		medianLandsT5       *float64
		medianLandsT7       *float64
		manaUseT6           *float64
		cmdrCastRate        float64
		medianCmdrFirstCast *float64
		eliminatedFirstRate float64
	}{
		"alpha": {
			test: 1, games: 2,
			winRate: 0.5, mulliganRate: 0.5,
			medianLandsT3: floatPtr(3.5), medianLandsT5: floatPtr(5.5), medianLandsT7: floatPtr(7.5),
			manaUseT6:    floatPtr(34.0 / 45.0),
			cmdrCastRate: 1.0, medianCmdrFirstCast: floatPtr(4.5),
			eliminatedFirstRate: 0.0,
		},
		"beta": {
			test: 0, games: 2,
			winRate: 0.0, mulliganRate: 0.0,
			medianLandsT3: floatPtr(2.5), medianLandsT5: floatPtr(4.5), medianLandsT7: floatPtr(6.5),
			manaUseT6:    floatPtr(24.0 / 30.0),
			cmdrCastRate: 0.5, medianCmdrFirstCast: floatPtr(4.0),
			eliminatedFirstRate: 0.0,
		},
		"gamma": {
			test: 0, games: 2,
			winRate: 0.0, mulliganRate: 1.0,
			medianLandsT3: floatPtr(3.0), medianLandsT5: floatPtr(4.5), medianLandsT7: floatPtr(6.0),
			manaUseT6:    floatPtr(28.0 / 40.0),
			cmdrCastRate: 1.0, medianCmdrFirstCast: floatPtr(4.5),
			eliminatedFirstRate: 0.0,
		},
		"delta": {
			test: 0, games: 2,
			winRate: 0.0, mulliganRate: 0.0,
			medianLandsT3: floatPtr(1.5), medianLandsT5: floatPtr(3.0), medianLandsT7: nil,
			manaUseT6:    nil,
			cmdrCastRate: 0.0, medianCmdrFirstCast: nil,
			eliminatedFirstRate: 0.5,
		},
	}

	got := queryHealth()
	if len(got) != len(want) {
		t.Fatalf("deck_health row count = %d, want %d", len(got), len(want))
	}
	for deck, w := range want {
		g, ok := got[deck]
		if !ok {
			t.Fatalf("missing deck_health row for %q", deck)
		}
		if g.test != w.test {
			t.Errorf("%s.test = %d, want %d", deck, g.test, w.test)
		}
		if g.games != w.games {
			t.Errorf("%s.games = %d, want %d", deck, g.games, w.games)
		}
		assertFloat(deck, "win_rate", g.winRate, w.winRate)
		assertFloat(deck, "mulligan_rate", g.mulliganRate, w.mulliganRate)
		assertNullFloat(deck, "median_lands_t3", g.medianLandsT3, w.medianLandsT3)
		assertNullFloat(deck, "median_lands_t5", g.medianLandsT5, w.medianLandsT5)
		assertNullFloat(deck, "median_lands_t7", g.medianLandsT7, w.medianLandsT7)
		assertNullFloat(deck, "mana_use_t6", g.manaUseT6, w.manaUseT6)
		assertFloat(deck, "cmdr_cast_rate", g.cmdrCastRate, w.cmdrCastRate)
		assertNullFloat(deck, "median_cmdr_first_cast", g.medianCmdrFirstCast, w.medianCmdrFirstCast)
		assertFloat(deck, "eliminated_first_rate", g.eliminatedFirstRate, w.eliminatedFirstRate)
	}
}
