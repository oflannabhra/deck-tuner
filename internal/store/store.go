package store

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// SchemaVersion is the results.sqlite schema version supported by this package.
const SchemaVersion = 1

//go:embed schema.sql
var schemaSQL string

// RoleTags lists the eleven card role tags represented as hand_<role> columns
// in the turns table.
var RoleTags = []string{
	"land",
	"ramp",
	"draw",
	"removal",
	"wipe",
	"counter",
	"protection",
	"defence",
	"threat",
	"engine",
	"utility_land",
}

// Options configures Open.
type Options struct {
	// Rebuild drops every table and view in an existing database and recreates
	// the schema from scratch.
	Rebuild bool
	// Build is recorded in meta.reduce_build when creating or rebuilding the database.
	Build string
}

// DB is an open results.sqlite database.
type DB struct {
	db *sql.DB
}

// Game is one row in the games table.
type Game struct {
	JobID         string
	Experiment    string
	Arm           string
	Seed          int64
	Pod           *string
	TestSeat      *int
	Status        string
	EndReason     string
	Censored      bool
	CensorReason  *string
	Winner        *int
	Places        []int
	Turns         int
	Rounds        int
	FirstSeat     int
	WallMS        int64
	EngineVersion string
	EngineBuild   string
	EventsSHA256  string
	EventsFile    string
	TestPlace     *int
}

// Seat is one row in the game_seats table.
type Seat struct {
	JobID                string
	Seat                 int
	Deck                 string
	DeckPath             string
	DeckSHA256           string
	Test                 bool
	Place                int
	Mulligans            int
	OwnTurns             int
	LoseReason           *string
	LoseGameTurn         *int
	LoseOwnTurn          *int
	EliminatedFirst      bool
	CmdrFirstCastOwnTurn *int
	CmdrCasts            int
	DrawsDrawStep        int
	DrawsEffect          int
}

// Card is one row in the game_cards table.
type Card struct {
	JobID                 string
	Seat                  int
	Slot                  int
	CommanderIndex        int
	Ref                   string
	Name                  string
	StartDepth            *int
	InOpening7            bool
	InKeptHand            bool
	InHandByTurn6         bool
	EverInHand            bool
	DrawnOwnTurn          *int
	DrawnHow              *string
	DrawnBy               *string
	FirstCastOwnTurn      *int
	Casts                 int
	ManaSpent             int
	CastsFromHand         int
	InHandAtEnd           bool
	OwnTurnsOnBattlefield int
	DamageToPlayers       int
	TargetedByOpponents   int
	FirstLeftBattlefield  *string
}

// Turn is one row in the turns table.
//
// HandRoles maps role tag names (from RoleTags: "land", "ramp", "draw",
// "removal", "wipe", "counter", "protection", "defence", "threat", "engine",
// "utility_land") to the number of cards in hand with that role. Missing keys
// or a nil map are stored as 0.
type Turn struct {
	JobID         string
	Seat          int
	OwnTurn       int
	GameTurn      int
	Lands         int
	Mana          int
	ManaSpent     int
	HandSize      int
	LibrarySize   int
	Creatures     int
	Power         int
	CmdrCastable  bool
	Life          int
	OpponentsLife []*int
	HandRoles     map[string]int
}

// Milestone is one row in the milestones table.
type Milestone struct {
	JobID       string
	Seat        int
	Deck        string
	MilestoneID string
	Kind        string
	Status      string
	OwnTurn     *int
	Value       *float64
	Part        string
	Reason      *string
}

// Open opens or creates the results.sqlite database at path.
//
// If the database is empty (or newly created), Open applies the schema and
// writes the meta rows. If the database already contains objects and
// opts.Rebuild is false, Open checks that meta.schema_version equals 1 and
// returns an error otherwise. When opts.Rebuild is true, every existing table
// and view is dropped and the schema is recreated.
func Open(path string, opts Options) (*DB, error) {
	if path != "" && path != ":memory:" && !strings.HasPrefix(path, "file:") {
		dir := filepath.Dir(path)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create store directory %s: %w", dir, err)
			}
		}
	}

	sqlDB, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", path, err)
	}
	sqlDB.SetMaxOpenConns(1)

	if _, err := sqlDB.Exec("PRAGMA journal_mode=DELETE"); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("configure journal mode: %w", err)
	}

	if opts.Rebuild {
		if err := dropAllObjects(sqlDB); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("rebuild %s: %w", path, err)
		}
		if err := initSchema(sqlDB, opts.Build); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("initialize schema in %s: %w", path, err)
		}
		return &DB{db: sqlDB}, nil
	}

	var objCount int
	if err := sqlDB.QueryRow(
		"SELECT COUNT(*) FROM sqlite_master WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite_%'",
	).Scan(&objCount); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("inspect %s: %w", path, err)
	}

	if objCount == 0 {
		if err := initSchema(sqlDB, opts.Build); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("initialize schema in %s: %w", path, err)
		}
		return &DB{db: sqlDB}, nil
	}

	if err := checkSchemaVersion(sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}

	return &DB{db: sqlDB}, nil
}

func dropAllObjects(sqlDB *sql.DB) error {
	type dbObj struct {
		objType string
		name    string
	}
	rows, err := sqlDB.Query(
		"SELECT type, name FROM sqlite_master WHERE type IN ('view', 'table') AND name NOT LIKE 'sqlite_%' ORDER BY CASE type WHEN 'view' THEN 0 ELSE 1 END, name",
	)
	if err != nil {
		return fmt.Errorf("list objects: %w", err)
	}
	var objs []dbObj
	for rows.Next() {
		var o dbObj
		if err := rows.Scan(&o.objType, &o.name); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan object: %w", err)
		}
		objs = append(objs, o)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate objects: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close object list: %w", err)
	}

	tx, err := sqlDB.Begin()
	if err != nil {
		return fmt.Errorf("begin drop transaction: %w", err)
	}
	for _, o := range objs {
		kind := "TABLE"
		if o.objType == "view" {
			kind = "VIEW"
		}
		stmt := fmt.Sprintf("DROP %s IF EXISTS %s", kind, quoteIdent(o.name))
		if _, err := tx.Exec(stmt); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("drop %s %q: %w", o.objType, o.name, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit drop transaction: %w", err)
	}
	return nil
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func initSchema(sqlDB *sql.DB, build string) error {
	tx, err := sqlDB.Begin()
	if err != nil {
		return fmt.Errorf("begin schema transaction: %w", err)
	}
	if _, err := tx.Exec(schemaSQL); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("apply schema: %w", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	metaRows := [][2]string{
		{"schema_version", strconv.Itoa(SchemaVersion)},
		{"reduce_build", build},
		{"created_at", now},
	}
	for _, kv := range metaRows {
		if _, err := tx.Exec(
			"INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)",
			kv[0], kv[1],
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("write meta %q: %w", kv[0], err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit schema transaction: %w", err)
	}
	return nil
}

func checkSchemaVersion(sqlDB *sql.DB) error {
	var raw string
	err := sqlDB.QueryRow("SELECT value FROM meta WHERE key = 'schema_version'").Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("missing meta.schema_version")
		}
		return fmt.Errorf("read meta.schema_version: %w", err)
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fmt.Errorf("invalid meta.schema_version %q: %w", raw, err)
	}
	if v != SchemaVersion {
		return fmt.Errorf("unsupported schema_version %d (want %d)", v, SchemaVersion)
	}
	return nil
}

// Close closes the underlying SQLite database.
func (d *DB) Close() error {
	if d == nil || d.db == nil {
		return nil
	}
	return d.db.Close()
}

// KnownJobs returns the set of job_id values already present in the games table.
func (d *DB) KnownJobs() (map[string]bool, error) {
	rows, err := d.db.Query("SELECT job_id FROM games")
	if err != nil {
		return nil, fmt.Errorf("query known jobs: %w", err)
	}
	defer rows.Close()

	known := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan job_id: %w", err)
		}
		known[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate known jobs: %w", err)
	}
	return known, nil
}

// AddInput records an input file read by a reduce run.
// If an entry with the same (path, sha256) already exists, it is left unchanged.
func (d *DB) AddInput(path, kind, sha256 string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := d.db.Exec(
		"INSERT OR IGNORE INTO inputs (path, kind, sha256, added_at) VALUES (?, ?, ?, ?)",
		path, kind, sha256, now,
	)
	if err != nil {
		return fmt.Errorf("add input %q: %w", path, err)
	}
	return nil
}

// DeleteJob removes every row for jobID across all game tables in a single transaction.
func (d *DB) DeleteJob(jobID string) error {
	tx, err := d.db.Begin()
	if err != nil {
		return fmt.Errorf("begin delete job %q: %w", jobID, err)
	}
	tables := []string{"milestones", "turns", "game_cards", "game_seats", "games"}
	for _, tbl := range tables {
		if _, err := tx.Exec("DELETE FROM "+tbl+" WHERE job_id = ?", jobID); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("delete job %q from %s: %w", jobID, tbl, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete job %q: %w", jobID, err)
	}
	return nil
}

// Tx is a write transaction with prepared statements for inserting game data.
type Tx struct {
	tx            *sql.Tx
	stmtGame      *sql.Stmt
	stmtSeat      *sql.Stmt
	stmtCard      *sql.Stmt
	stmtTurn      *sql.Stmt
	stmtMilestone *sql.Stmt
}

// Begin starts a transaction and prepares insert statements for each data table.
func (d *DB) Begin() (*Tx, error) {
	sqlTx, err := d.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}

	t := &Tx{tx: sqlTx}
	prepare := func(query string) (*sql.Stmt, error) {
		st, err := sqlTx.Prepare(query)
		if err != nil {
			t.closeStmts()
			_ = sqlTx.Rollback()
			return nil, err
		}
		return st, nil
	}

	if t.stmtGame, err = prepare(`INSERT INTO games (
		job_id, experiment, arm, seed, pod, test_seat, status, end_reason,
		censored, censor_reason, winner, places, turns, rounds, first_seat,
		wall_ms, engine_version, engine_build, events_sha256, events_file,
		test_place
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`); err != nil {
		return nil, fmt.Errorf("prepare insert game: %w", err)
	}

	if t.stmtSeat, err = prepare(`INSERT INTO game_seats (
		job_id, seat, deck, deck_path, deck_sha256, test, place, mulligans,
		own_turns, lose_reason, lose_game_turn, lose_own_turn,
		eliminated_first, cmdr_first_cast_own_turn, cmdr_casts,
		draws_draw_step, draws_effect
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`); err != nil {
		return nil, fmt.Errorf("prepare insert seat: %w", err)
	}

	if t.stmtCard, err = prepare(`INSERT INTO game_cards (
		job_id, seat, slot, commander_index, ref, name, start_depth,
		in_opening_7, in_kept_hand, in_hand_by_turn_6, ever_in_hand,
		drawn_own_turn, drawn_how, drawn_by, first_cast_own_turn, casts,
		mana_spent, casts_from_hand, in_hand_at_end,
		own_turns_on_battlefield, damage_to_players, targeted_by_opponents,
		first_left_battlefield
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`); err != nil {
		return nil, fmt.Errorf("prepare insert card: %w", err)
	}

	if t.stmtTurn, err = prepare(`INSERT INTO turns (
		job_id, seat, own_turn, game_turn, lands, mana, mana_spent,
		hand_size, library_size, creatures, power, cmdr_castable, life,
		opponents_life, hand_land, hand_ramp, hand_draw, hand_removal,
		hand_wipe, hand_counter, hand_protection, hand_defence, hand_threat,
		hand_engine, hand_utility_land
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`); err != nil {
		return nil, fmt.Errorf("prepare insert turn: %w", err)
	}

	if t.stmtMilestone, err = prepare(`INSERT INTO milestones (
		job_id, seat, deck, milestone_id, kind, status, own_turn, value,
		part, reason
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`); err != nil {
		return nil, fmt.Errorf("prepare insert milestone: %w", err)
	}

	return t, nil
}

func (t *Tx) closeStmts() {
	for _, st := range []*sql.Stmt{
		t.stmtGame,
		t.stmtSeat,
		t.stmtCard,
		t.stmtTurn,
		t.stmtMilestone,
	} {
		if st != nil {
			_ = st.Close()
		}
	}
	t.stmtGame = nil
	t.stmtSeat = nil
	t.stmtCard = nil
	t.stmtTurn = nil
	t.stmtMilestone = nil
}

// InsertGame inserts one row into games. Inserting a job_id that already exists
// returns an error.
func (t *Tx) InsertGame(g Game) error {
	places := g.Places
	if places == nil {
		places = []int{}
	}
	placesJSON, err := json.Marshal(places)
	if err != nil {
		return fmt.Errorf("marshal places for job %q: %w", g.JobID, err)
	}
	_, err = t.stmtGame.Exec(
		g.JobID,
		g.Experiment,
		g.Arm,
		g.Seed,
		nullString(g.Pod),
		nullInt(g.TestSeat),
		g.Status,
		g.EndReason,
		boolToInt(g.Censored),
		nullString(g.CensorReason),
		nullInt(g.Winner),
		string(placesJSON),
		g.Turns,
		g.Rounds,
		g.FirstSeat,
		g.WallMS,
		g.EngineVersion,
		g.EngineBuild,
		g.EventsSHA256,
		g.EventsFile,
		nullInt(g.TestPlace),
	)
	if err != nil {
		return fmt.Errorf("insert game %q: %w", g.JobID, err)
	}
	return nil
}

// InsertSeat inserts one row into game_seats.
func (t *Tx) InsertSeat(s Seat) error {
	_, err := t.stmtSeat.Exec(
		s.JobID,
		s.Seat,
		s.Deck,
		s.DeckPath,
		s.DeckSHA256,
		boolToInt(s.Test),
		s.Place,
		s.Mulligans,
		s.OwnTurns,
		nullString(s.LoseReason),
		nullInt(s.LoseGameTurn),
		nullInt(s.LoseOwnTurn),
		boolToInt(s.EliminatedFirst),
		nullInt(s.CmdrFirstCastOwnTurn),
		s.CmdrCasts,
		s.DrawsDrawStep,
		s.DrawsEffect,
	)
	if err != nil {
		return fmt.Errorf("insert seat %q/%d: %w", s.JobID, s.Seat, err)
	}
	return nil
}

// InsertCard inserts one row into game_cards.
func (t *Tx) InsertCard(c Card) error {
	_, err := t.stmtCard.Exec(
		c.JobID,
		c.Seat,
		c.Slot,
		c.CommanderIndex,
		c.Ref,
		c.Name,
		nullInt(c.StartDepth),
		boolToInt(c.InOpening7),
		boolToInt(c.InKeptHand),
		boolToInt(c.InHandByTurn6),
		boolToInt(c.EverInHand),
		nullInt(c.DrawnOwnTurn),
		nullString(c.DrawnHow),
		nullString(c.DrawnBy),
		nullInt(c.FirstCastOwnTurn),
		c.Casts,
		c.ManaSpent,
		c.CastsFromHand,
		boolToInt(c.InHandAtEnd),
		c.OwnTurnsOnBattlefield,
		c.DamageToPlayers,
		c.TargetedByOpponents,
		nullString(c.FirstLeftBattlefield),
	)
	if err != nil {
		return fmt.Errorf("insert card %q/%d/%s: %w", c.JobID, c.Seat, c.Ref, err)
	}
	return nil
}

// InsertTurn inserts one row into turns.
func (t *Tx) InsertTurn(turn Turn) error {
	oppLife := turn.OpponentsLife
	if oppLife == nil {
		oppLife = []*int{}
	}
	oppLifeJSON, err := json.Marshal(oppLife)
	if err != nil {
		return fmt.Errorf("marshal opponents_life for %q/%d/%d: %w", turn.JobID, turn.Seat, turn.OwnTurn, err)
	}
	roles := turn.HandRoles
	_, err = t.stmtTurn.Exec(
		turn.JobID,
		turn.Seat,
		turn.OwnTurn,
		turn.GameTurn,
		turn.Lands,
		turn.Mana,
		turn.ManaSpent,
		turn.HandSize,
		turn.LibrarySize,
		turn.Creatures,
		turn.Power,
		boolToInt(turn.CmdrCastable),
		turn.Life,
		string(oppLifeJSON),
		roles["land"],
		roles["ramp"],
		roles["draw"],
		roles["removal"],
		roles["wipe"],
		roles["counter"],
		roles["protection"],
		roles["defence"],
		roles["threat"],
		roles["engine"],
		roles["utility_land"],
	)
	if err != nil {
		return fmt.Errorf("insert turn %q/%d/%d: %w", turn.JobID, turn.Seat, turn.OwnTurn, err)
	}
	return nil
}

// InsertMilestone inserts one row into milestones.
func (t *Tx) InsertMilestone(m Milestone) error {
	_, err := t.stmtMilestone.Exec(
		m.JobID,
		m.Seat,
		m.Deck,
		m.MilestoneID,
		m.Kind,
		m.Status,
		nullInt(m.OwnTurn),
		nullFloat(m.Value),
		m.Part,
		nullString(m.Reason),
	)
	if err != nil {
		return fmt.Errorf("insert milestone %q/%d/%s/%s: %w", m.JobID, m.Seat, m.MilestoneID, m.Part, err)
	}
	return nil
}

// Commit closes the transaction's prepared statements and commits the transaction.
func (t *Tx) Commit() error {
	t.closeStmts()
	return t.tx.Commit()
}

// Rollback closes the transaction's prepared statements and rolls back the transaction.
func (t *Tx) Rollback() error {
	t.closeStmts()
	return t.tx.Rollback()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullInt(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullString(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullFloat(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}
