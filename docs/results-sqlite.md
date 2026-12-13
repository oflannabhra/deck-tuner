# `results.sqlite` schema (schema_version 1)

`results.sqlite` is the relational summary of simulated games written by
`deck-tuner reduce`, read by `deck-tuner stats`, and suitable for direct ad-hoc
querying with `sqlite3`. Nothing in the schema names engine classes, engine
zone or phase names, or log wording.

## Conventions

- **SQLite mode**: plain rollback journal (`PRAGMA journal_mode=DELETE`, WAL
  off). Foreign keys are not enforced at runtime.
- **Booleans**: stored as `INTEGER` `0` (false) or `1` (true).
- **Nullability**: every column is `NOT NULL` unless explicitly marked
  nullable below.
- **Turn indices**: *own turn* is a seat's own-turn index (`1` is that seat's
  first turn; `0` is the kept opening hand where noted). *Game turn* is the
  event record's `t` (one per player-turn across the table).
- **Timestamps**: RFC 3339 UTC strings (for example `2026-12-13T04:30:00Z`).
- **JSON arrays**: stored as compact JSON `TEXT` (`[]` when empty).

## Tables

### `meta`

Schema version and provenance metadata for the database. Primary key: `(key)`.

| Column | Type | Nullable | Meaning |
| --- | --- | --- | --- |
| `key` | `TEXT` | no | Metadata key. |
| `value` | `TEXT` | no | Metadata value. |

Standard rows written on database creation or rebuild:

| Key | Value |
| --- | --- |
| `schema_version` | `"1"` |
| `reduce_build` | Build identifier passed by the caller (`reduce`). |
| `created_at` | RFC 3339 UTC timestamp when the schema was created. |

### `inputs`

Every input file read by a `reduce` run. Primary key: `(path, sha256)`.

| Column | Type | Nullable | Meaning |
| --- | --- | --- | --- |
| `path` | `TEXT` | no | Input file path. |
| `kind` | `TEXT` | no | Input kind: `events`, `jobs`, `results`, or `deck`. |
| `sha256` | `TEXT` | no | Lowercase hex SHA-256 of the input file bytes. |
| `added_at` | `TEXT` | no | RFC 3339 UTC timestamp when this input was first recorded. |

### `games`

One row per simulated game. Primary key: `(job_id)`.

| Column | Type | Nullable | Meaning |
| --- | --- | --- | --- |
| `job_id` | `TEXT` | no | Unique job identifier from `jobs.jsonl` / `game_start`. |
| `experiment` | `TEXT` | no | Experiment label (empty string when unset). |
| `arm` | `TEXT` | no | Arm label such as `A`, `B`, or `control` (empty string when unset). |
| `seed` | `INTEGER` | no | Game seed (`int64`). |
| `pod` | `TEXT` | yes | Pod identifier from `jobs.jsonl`, or `NULL` when absent. |
| `test_seat` | `INTEGER` | yes | Seat (`1` to `4`) holding the deck under test, or `NULL` when there is no test seat. |
| `status` | `TEXT` | no | Result status (`ok` or `error`). |
| `end_reason` | `TEXT` | no | How the game ended: `win`, `draw`, `turn_cap`, or `stopped`. |
| `censored` | `INTEGER` | no | `1` if the game was censored (`clock`, `ai_deadline`, or `error`), `0` otherwise. |
| `censor_reason` | `TEXT` | yes | Reason the game was censored, or `NULL` when not censored. |
| `winner` | `INTEGER` | yes | Winning seat (`1` to `4`), or `NULL` when censored or not a win. |
| `places` | `TEXT` | no | JSON array of seats from first to last (for example `[3,1,4,2]`). |
| `turns` | `INTEGER` | no | Total game turns played. |
| `rounds` | `INTEGER` | no | Total rounds (`ceil(turns / 4)`). |
| `first_seat` | `INTEGER` | no | Seat (`1` to `4`) that took game turn 1. |
| `wall_ms` | `INTEGER` | no | Wall-clock duration of the game in milliseconds. |
| `engine_version` | `TEXT` | no | Engine version string from `game_start` / result line. |
| `engine_build` | `TEXT` | no | Engine build string from `game_start` / result line. |
| `events_sha256` | `TEXT` | no | SHA-256 of the game's uncompressed event lines after `game_start`. |
| `events_file` | `TEXT` | no | Path of the events file that supplied this game. |
| `test_place` | `INTEGER` | yes | Finishing place (`1` to `4`) of `test_seat`, or `NULL` without a test seat. |

### `game_seats`

One row per seat in a game. Primary key: `(job_id, seat)`.

| Column | Type | Nullable | Meaning |
| --- | --- | --- | --- |
| `job_id` | `TEXT` | no | Game `job_id`. |
| `seat` | `INTEGER` | no | Seat number (`1` to `4`). |
| `deck` | `TEXT` | no | Deck name (slug from `deck.json`). |
| `deck_path` | `TEXT` | no | Path to the seat's `deck.json`. |
| `deck_sha256` | `TEXT` | no | SHA-256 of the `deck.json` bytes. |
| `test` | `INTEGER` | no | `1` if this seat holds the deck under test, `0` otherwise. |
| `place` | `INTEGER` | no | Finishing place (`1` to `4`, first to last). |
| `mulligans` | `INTEGER` | no | Number of mulligans taken by this seat. |
| `own_turns` | `INTEGER` | no | Number of own turns begun by this seat. |
| `lose_reason` | `TEXT` | yes | Elimination reason from `lose` (`life`, `commander_damage`, `poison`, `draw_empty`, `conceded`, `other_won`, `effect`, `other`), or `NULL` if the seat did not lose. |
| `lose_game_turn` | `INTEGER` | yes | Game turn (`t`) on which this seat lost, or `NULL`. |
| `lose_own_turn` | `INTEGER` | yes | Seat's own-turn index when it lost, or `NULL`. |
| `eliminated_first` | `INTEGER` | no | `1` when this seat was the first seat to lose in the game, `0` otherwise. |
| `cmdr_first_cast_own_turn` | `INTEGER` | yes | Own turn on which this seat first cast a commander, or `NULL` if never cast. |
| `cmdr_casts` | `INTEGER` | no | Total number of times this seat cast its commander(s). |
| `draws_draw_step` | `INTEGER` | no | `draw` records for this seat with no `by` (the draw step's draw, and any draw no resolving card caused). |
| `draws_effect` | `INTEGER` | no | `draw` records for this seat with a `by` (drawn by a spell or ability). |

### `game_cards`

One row per card in a seat's deck, commanders included. Primary key:
`(job_id, seat, slot, commander_index)`.

| Column | Type | Nullable | Meaning |
| --- | --- | --- | --- |
| `job_id` | `TEXT` | no | Game `job_id`. |
| `seat` | `INTEGER` | no | Seat number (`1` to `4`). |
| `slot` | `INTEGER` | no | Library slot (`1..N`) from `deck.json`, or `0` for commanders. |
| `commander_index` | `INTEGER` | no | `0` for library cards; `1` or `2` for commanders in `deck.json` order. |
| `ref` | `TEXT` | no | Event card ref (for example `2.17` or `2.c1`). |
| `name` | `TEXT` | no | Canonical card name from `deck.json`. |
| `start_depth` | `INTEGER` | yes | 1-based position in the pinned starting library (`1` = top), or `NULL` for commanders. |
| `in_opening_7` | `INTEGER` | no | `1` if `start_depth` is `1` through `7` (the pre-mulligan seven), `0` otherwise. |
| `in_kept_hand` | `INTEGER` | no | `1` if present in the seat's kept opening hand, `0` otherwise. |
| `in_hand_by_turn_6` | `INTEGER` | no | `1` if the card reached the seat's hand by own turn 6, `0` otherwise. |
| `ever_in_hand` | `INTEGER` | no | `1` if the card was ever in the seat's hand during the game, `0` otherwise. |
| `drawn_own_turn` | `INTEGER` | yes | Own turn of the card's first draw (`0` for the kept opening hand), or `NULL` if never drawn. |
| `drawn_how` | `TEXT` | yes | How the card was first drawn: `opening`, `draw_step`, or `effect`; `NULL` if never drawn. |
| `drawn_by` | `TEXT` | yes | Name of the card whose effect drew it when `drawn_how = 'effect'`, or `NULL`. |
| `first_cast_own_turn` | `INTEGER` | yes | Own turn on which the card was first cast, or `NULL` if never cast. |
| `casts` | `INTEGER` | no | Number of times the card was cast. |
| `mana_spent` | `INTEGER` | no | Total mana spent casting the card. |
| `casts_from_hand` | `INTEGER` | no | Number of times the card was cast from hand. |
| `in_hand_at_end` | `INTEGER` | no | `1` if the card was in hand when the game ended, `0` otherwise. |
| `own_turns_on_battlefield` | `INTEGER` | no | Number of the seat's own turns during which the card was on the battlefield. |
| `damage_to_players` | `INTEGER` | no | Total damage dealt to players by this card. |
| `targeted_by_opponents` | `INTEGER` | no | Number of times opponents targeted this card with spells or abilities. |
| `first_left_battlefield` | `TEXT` | yes | How the card first left the battlefield (or stack if countered): `destroyed_or_died`, `sacrificed`, `exiled`, `bounced`, or `countered`; `NULL` otherwise. |

### `turns`

One row per seat's own turn, taken from `snap` at main phase 1 plus turn totals.
Primary key: `(job_id, seat, own_turn)`.

| Column | Type | Nullable | Meaning |
| --- | --- | --- | --- |
| `job_id` | `TEXT` | no | Game `job_id`. |
| `seat` | `INTEGER` | no | Seat number (`1` to `4`). |
| `own_turn` | `INTEGER` | no | Seat's own-turn index (`1` = first turn). |
| `game_turn` | `INTEGER` | no | Game turn (`t`). |
| `lands` | `INTEGER` | no | Lands controlled at main phase 1. |
| `mana` | `INTEGER` | no | Estimated available mana at main phase 1. |
| `mana_spent` | `INTEGER` | no | Total mana spent during this turn. |
| `hand_size` | `INTEGER` | no | Number of cards in hand at main phase 1. |
| `library_size` | `INTEGER` | no | Number of cards remaining in library at main phase 1. |
| `creatures` | `INTEGER` | no | Creatures controlled at main phase 1. |
| `power` | `INTEGER` | no | Total power of creatures controlled at main phase 1. |
| `cmdr_castable` | `INTEGER` | no | `1` if a commander in the command zone is castable with `mana`, `0` otherwise. |
| `life` | `INTEGER` | no | Active seat's life total at main phase 1. |
| `opponents_life` | `TEXT` | no | JSON array of opponents' life totals in seat order, with `null` for any seat that has lost. |
| `hand_land` | `INTEGER` | no | Cards in hand at main phase 1 with role `land`. |
| `hand_ramp` | `INTEGER` | no | Cards in hand at main phase 1 with role `ramp`. |
| `hand_draw` | `INTEGER` | no | Cards in hand at main phase 1 with role `draw`. |
| `hand_removal` | `INTEGER` | no | Cards in hand at main phase 1 with role `removal`. |
| `hand_wipe` | `INTEGER` | no | Cards in hand at main phase 1 with role `wipe`. |
| `hand_counter` | `INTEGER` | no | Cards in hand at main phase 1 with role `counter`. |
| `hand_protection` | `INTEGER` | no | Cards in hand at main phase 1 with role `protection`. |
| `hand_defence` | `INTEGER` | no | Cards in hand at main phase 1 with role `defence`. |
| `hand_threat` | `INTEGER` | no | Cards in hand at main phase 1 with role `threat`. |
| `hand_engine` | `INTEGER` | no | Cards in hand at main phase 1 with role `engine`. |
| `hand_utility_land` | `INTEGER` | no | Cards in hand at main phase 1 with role `utility_land`. |

The eleven `hand_*` columns correspond to the fixed eleven-tag role vocabulary
in `deck.json`. In Go (`internal/store.Turn`), callers supply these counts via
`HandRoles map[string]int` keyed by the role name (missing keys default to `0`).

### `milestones`

One row per game-plan milestone evaluation for a seat. Primary key:
`(job_id, seat, milestone_id, part)`.

| Column | Type | Nullable | Meaning |
| --- | --- | --- | --- |
| `job_id` | `TEXT` | no | Game `job_id`. |
| `seat` | `INTEGER` | no | Seat number (`1` to `4`). |
| `deck` | `TEXT` | no | Deck name (slug). |
| `milestone_id` | `TEXT` | no | Milestone identifier from the deck's game plan. |
| `kind` | `TEXT` | no | Check kind (for example `cast`, `rate`). |
| `status` | `TEXT` | no | Outcome: `reached`, `not_reached`, `value`, or `unsupported`. |
| `own_turn` | `INTEGER` | yes | Own turn when the milestone was reached, or `NULL`. |
| `value` | `REAL` | yes | Numeric measurement for value/rate checks, or `NULL`. |
| `part` | `TEXT` | no | Sub-part key: `''` for the primary row, a split key, or `also`. |
| `reason` | `TEXT` | yes | Explanation when `status = 'unsupported'` (or other note), or `NULL`. |

## Indexes

| Index | Table and columns |
| --- | --- |
| `idx_game_seats_deck_test` | `game_seats(deck, test)` |
| `idx_game_cards_seat_name` | `game_cards(seat, name)` |
| `idx_milestones_deck_milestone_id` | `milestones(deck, milestone_id)` |
| `idx_games_experiment_arm` | `games(experiment, arm)` |
| `idx_games_seed` | `games(seed)` |

## View: `deck_health`

`deck_health` aggregates per-deck health metrics with one row per
`(deck, test)` across all qualifying games (`games.status = 'ok'` and
`games.censored = 0`). Censored games and error games are excluded.

Medians are exact: for an odd number of observations the middle value is
returned; for an even number, the arithmetic mean of the two middle values is
returned.

| Column | Meaning |
| --- | --- |
| `deck` | Deck name (`game_seats.deck`). |
| `test` | `1` for test-seat appearances, `0` for non-test-seat appearances. |
| `games` | Count of qualifying seat appearances in this `(deck, test)` group. |
| `win_rate` | Share of qualifying appearances with `place = 1` in games where `end_reason = 'win'`, divided by all `games` in the group (draws and turn-capped games count in the denominator, not the numerator). |
| `mulligan_rate` | Share of appearances with `mulligans > 0`. |
| `median_lands_t3` | Median `turns.lands` at `own_turn = 3` among seats that reached own turn 3 (`NULL` if none did). |
| `median_lands_t5` | Median `turns.lands` at `own_turn = 5` among seats that reached own turn 5 (`NULL` if none did). |
| `median_lands_t7` | Median `turns.lands` at `own_turn = 7` among seats that reached own turn 7 (`NULL` if none did). |
| `mana_use_t6` | Total `turns.mana_spent` divided by total `turns.mana` across own turns `1` through `6` for the group; `NULL` when the mana sum is `0` or no turns 1-6 exist. `turns.mana` is the snap's estimate at the start of main phase 1, before that turn's land drop, Treasures or rituals, so the ratio can exceed 1 (phase 3's pod: 0.98 to 1.2). |
| `cmdr_cast_rate` | Share of appearances with `cmdr_casts > 0`. |
| `median_cmdr_first_cast` | Median `cmdr_first_cast_own_turn` among appearances that cast their commander (`cmdr_casts > 0` and non-null turn); `NULL` when no appearance cast its commander. |
| `eliminated_first_rate` | Share of appearances with `eliminated_first = 1`. |

## Incremental runs

- `deck-tuner reduce` queries the existing `games.job_id` set (`KnownJobs`) and
  skips games whose `job_id` is already present in the database. Inserting a
  duplicate `job_id` is rejected by the primary key.
- Running `reduce --rebuild` opens the database with rebuild enabled, dropping
  every existing table and view and recreating the schema from scratch before
  re-importing all inputs.
- If a game's event stream appears more than once in the input files (for
  example after a killed `sim` run replayed a job), `reduce` keeps the last
  copy before writing it to `results.sqlite` (and can replace an existing game
  with `DeleteJob` followed by a fresh insert when needed).
- Opening an existing database whose `meta.schema_version` is not `1` fails
  with an error so callers do not silently read or write an incompatible schema.
