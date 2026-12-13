CREATE TABLE IF NOT EXISTS meta (
    key TEXT NOT NULL PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS inputs (
    path TEXT NOT NULL,
    kind TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    added_at TEXT NOT NULL,
    PRIMARY KEY (path, sha256)
);

CREATE TABLE IF NOT EXISTS games (
    job_id TEXT NOT NULL PRIMARY KEY,
    experiment TEXT NOT NULL,
    arm TEXT NOT NULL,
    seed INTEGER NOT NULL,
    pod TEXT,
    test_seat INTEGER,
    status TEXT NOT NULL,
    end_reason TEXT NOT NULL,
    censored INTEGER NOT NULL,
    censor_reason TEXT,
    winner INTEGER,
    places TEXT NOT NULL,
    turns INTEGER NOT NULL,
    rounds INTEGER NOT NULL,
    first_seat INTEGER NOT NULL,
    wall_ms INTEGER NOT NULL,
    engine_version TEXT NOT NULL,
    engine_build TEXT NOT NULL,
    events_sha256 TEXT NOT NULL,
    events_file TEXT NOT NULL,
    test_place INTEGER
);

CREATE TABLE IF NOT EXISTS game_seats (
    job_id TEXT NOT NULL,
    seat INTEGER NOT NULL,
    deck TEXT NOT NULL,
    deck_path TEXT NOT NULL,
    deck_sha256 TEXT NOT NULL,
    test INTEGER NOT NULL,
    place INTEGER NOT NULL,
    mulligans INTEGER NOT NULL,
    own_turns INTEGER NOT NULL,
    lose_reason TEXT,
    lose_game_turn INTEGER,
    lose_own_turn INTEGER,
    eliminated_first INTEGER NOT NULL,
    cmdr_first_cast_own_turn INTEGER,
    cmdr_casts INTEGER NOT NULL,
    draws_draw_step INTEGER NOT NULL,
    draws_effect INTEGER NOT NULL,
    PRIMARY KEY (job_id, seat)
);

CREATE TABLE IF NOT EXISTS game_cards (
    job_id TEXT NOT NULL,
    seat INTEGER NOT NULL,
    slot INTEGER NOT NULL,
    commander_index INTEGER NOT NULL,
    ref TEXT NOT NULL,
    name TEXT NOT NULL,
    start_depth INTEGER,
    in_opening_7 INTEGER NOT NULL,
    in_kept_hand INTEGER NOT NULL,
    in_hand_by_turn_6 INTEGER NOT NULL,
    ever_in_hand INTEGER NOT NULL,
    drawn_own_turn INTEGER,
    drawn_how TEXT,
    drawn_by TEXT,
    first_cast_own_turn INTEGER,
    casts INTEGER NOT NULL,
    mana_spent INTEGER NOT NULL,
    casts_from_hand INTEGER NOT NULL,
    in_hand_at_end INTEGER NOT NULL,
    own_turns_on_battlefield INTEGER NOT NULL,
    damage_to_players INTEGER NOT NULL,
    targeted_by_opponents INTEGER NOT NULL,
    first_left_battlefield TEXT,
    PRIMARY KEY (job_id, seat, slot, commander_index)
);

CREATE TABLE IF NOT EXISTS turns (
    job_id TEXT NOT NULL,
    seat INTEGER NOT NULL,
    own_turn INTEGER NOT NULL,
    game_turn INTEGER NOT NULL,
    lands INTEGER NOT NULL,
    mana INTEGER NOT NULL,
    mana_spent INTEGER NOT NULL,
    hand_size INTEGER NOT NULL,
    library_size INTEGER NOT NULL,
    creatures INTEGER NOT NULL,
    power INTEGER NOT NULL,
    cmdr_castable INTEGER NOT NULL,
    life INTEGER NOT NULL,
    opponents_life TEXT NOT NULL,
    hand_land INTEGER NOT NULL,
    hand_ramp INTEGER NOT NULL,
    hand_draw INTEGER NOT NULL,
    hand_removal INTEGER NOT NULL,
    hand_wipe INTEGER NOT NULL,
    hand_counter INTEGER NOT NULL,
    hand_protection INTEGER NOT NULL,
    hand_defence INTEGER NOT NULL,
    hand_threat INTEGER NOT NULL,
    hand_engine INTEGER NOT NULL,
    hand_utility_land INTEGER NOT NULL,
    PRIMARY KEY (job_id, seat, own_turn)
);

CREATE TABLE IF NOT EXISTS milestones (
    job_id TEXT NOT NULL,
    seat INTEGER NOT NULL,
    deck TEXT NOT NULL,
    milestone_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    status TEXT NOT NULL,
    own_turn INTEGER,
    value REAL,
    part TEXT NOT NULL,
    reason TEXT,
    PRIMARY KEY (job_id, seat, milestone_id, part)
);

CREATE INDEX IF NOT EXISTS idx_game_seats_deck_test ON game_seats (deck, test);
CREATE INDEX IF NOT EXISTS idx_game_cards_seat_name ON game_cards (seat, name);
CREATE INDEX IF NOT EXISTS idx_milestones_deck_milestone_id ON milestones (deck, milestone_id);
CREATE INDEX IF NOT EXISTS idx_games_experiment_arm ON games (experiment, arm);
CREATE INDEX IF NOT EXISTS idx_games_seed ON games (seed);

CREATE VIEW IF NOT EXISTS deck_health AS
WITH ok_seats AS (
    SELECT
        gs.job_id,
        gs.seat,
        gs.deck,
        gs.test,
        gs.place,
        gs.mulligans,
        gs.eliminated_first,
        gs.cmdr_first_cast_own_turn,
        gs.cmdr_casts,
        g.end_reason
    FROM game_seats gs
    JOIN games g ON g.job_id = gs.job_id
    WHERE g.status = 'ok' AND g.censored = 0
),
seat_stats AS (
    SELECT
        deck,
        test,
        COUNT(*) AS games,
        AVG(CASE WHEN end_reason = 'win' AND place = 1 THEN 1.0 ELSE 0.0 END) AS win_rate,
        AVG(CASE WHEN mulligans > 0 THEN 1.0 ELSE 0.0 END) AS mulligan_rate,
        AVG(CASE WHEN cmdr_casts > 0 THEN 1.0 ELSE 0.0 END) AS cmdr_cast_rate,
        AVG(CASE WHEN eliminated_first = 1 THEN 1.0 ELSE 0.0 END) AS eliminated_first_rate
    FROM ok_seats
    GROUP BY deck, test
),
ranked_lands AS (
    SELECT
        s.deck,
        s.test,
        t.own_turn,
        t.lands,
        ROW_NUMBER() OVER (PARTITION BY s.deck, s.test, t.own_turn ORDER BY t.lands) AS rn,
        COUNT(*) OVER (PARTITION BY s.deck, s.test, t.own_turn) AS cnt
    FROM ok_seats s
    JOIN turns t ON t.job_id = s.job_id AND t.seat = s.seat
    WHERE t.own_turn IN (3, 5, 7)
),
median_lands AS (
    SELECT
        deck,
        test,
        AVG(CASE WHEN own_turn = 3 THEN CAST(lands AS REAL) END) AS median_lands_t3,
        AVG(CASE WHEN own_turn = 5 THEN CAST(lands AS REAL) END) AS median_lands_t5,
        AVG(CASE WHEN own_turn = 7 THEN CAST(lands AS REAL) END) AS median_lands_t7
    FROM ranked_lands
    WHERE rn IN ((cnt + 1) / 2, (cnt + 2) / 2)
    GROUP BY deck, test
),
mana_t6 AS (
    SELECT
        s.deck,
        s.test,
        CAST(SUM(t.mana_spent) AS REAL) / NULLIF(SUM(t.mana), 0) AS mana_use_t6
    FROM ok_seats s
    JOIN turns t ON t.job_id = s.job_id AND t.seat = s.seat
    WHERE t.own_turn BETWEEN 1 AND 6
    GROUP BY s.deck, s.test
),
ranked_cmdr AS (
    SELECT
        deck,
        test,
        cmdr_first_cast_own_turn,
        ROW_NUMBER() OVER (PARTITION BY deck, test ORDER BY cmdr_first_cast_own_turn) AS rn,
        COUNT(*) OVER (PARTITION BY deck, test) AS cnt
    FROM ok_seats
    WHERE cmdr_casts > 0 AND cmdr_first_cast_own_turn IS NOT NULL
),
median_cmdr AS (
    SELECT
        deck,
        test,
        AVG(CAST(cmdr_first_cast_own_turn AS REAL)) AS median_cmdr_first_cast
    FROM ranked_cmdr
    WHERE rn IN ((cnt + 1) / 2, (cnt + 2) / 2)
    GROUP BY deck, test
)
SELECT
    ss.deck,
    ss.test,
    ss.games,
    ss.win_rate,
    ss.mulligan_rate,
    ml.median_lands_t3,
    ml.median_lands_t5,
    ml.median_lands_t7,
    mt.mana_use_t6,
    ss.cmdr_cast_rate,
    mc.median_cmdr_first_cast,
    ss.eliminated_first_rate
FROM seat_stats ss
LEFT JOIN median_lands ml ON ml.deck = ss.deck AND ml.test = ss.test
LEFT JOIN mana_t6 mt ON mt.deck = ss.deck AND mt.test = ss.test
LEFT JOIN median_cmdr mc ON mc.deck = ss.deck AND mc.test = ss.test;
