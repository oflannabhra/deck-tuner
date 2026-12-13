# Phase 4 core: `plan` and `reduce`

Task: `plan-reduce-core` in `work.yaml`. Phase 4 is split in two. This
task is the offline half: `plan` (experiment file to jobs) and `reduce`
(event files to `results.sqlite`, including the `milestones` table), built
and tested on fixtures and on phase 3's run. The other half,
`plan-reduce`, is workers on the minis, sharded event storage and the
overnight 5,000-game exit. It waits on `homelab-bench` (homelab repo) and
gets its own plan once that closes.

Design of record: `docs/commander-deck-testing-plan.md` ("Making the
comparison 1:1", "From game logs to compact records" layer 2, "Analysis"
for what `stats` will need, "Build phases" item 4). Contracts it builds
on: `docs/jobs-jsonl.md`, `docs/events-jsonl.md` (including "Event names
in the game plans", which says how `reduce` derives each name),
`docs/deck-json.md`, `docs/gameplan-schema.md`. Rubric requirements:
`docs/2026-12-12-rubric-and-role-balance-evaluation.md` (phase 4 row: new
snapshot columns in `turns`, a `milestones` table). Carried-in notes: the
`plan-reduce` task's `notes` in `work.yaml`.

Exit: `plan` writes balanced baseline jobs and package jobs that reuse a
baseline's seeds, one `sim` game plays from a `plan` job, and `reduce`
turns phase 3's 110 games into a database whose consistency checks pass
and whose deck-health numbers match the pilot audit. Results go to
`docs/2026-12-13-phase-4-core-results.md` (dated by the day of the run).

## Decisions taken for this phase

- **Go, as the rest of the non-Java modules.** One new dependency:
  `modernc.org/sqlite` (pure Go, no cgo, so `go build` cross-compiles for
  the minis and LXCs; Ben, 2026-12-13). No other new dependencies.
- **`experiment.yaml` is a new contract**, `schema_version: 1`, documented
  in `docs/experiment-yaml.md`. Modes: `baseline` and `package`. The
  A-versus-A control in a package run is canary jobs (below), not a mode.
- **Distinct seeds, balanced strata** (Ben, 2026-12-13). Game `i`
  (0-based) of a baseline gets seed `seeds.start + i` and stratum
  `i mod (4 x pods)`: pod `stratum / 4` (in listed order), test seat
  `stratum mod 4 + 1`. The pod's three opponents fill the other seats in
  listed order. A count that is not a multiple of `4 x pods` is an error,
  so every stratum has the same number of games.
- **Jobs gain two optional fields**, `pod` (string) and `test_seat` (1 to
  4). `docs/jobs-jsonl.md` already says readers ignore unknown fields, so
  this stays schema 1. Step 1 confirms that `sim` ignores them in practice.
- **Package mode reuses the baseline's jobs.** It reads the baseline's
  `jobs.jsonl` and writes, for every baseline job, an arm-B job with the
  same seed, pod, test seat and opponents and the package `deck.json` in
  the test seat. It also writes canaries: every baseline job whose index
  is a multiple of 20 (5%) is written again unchanged as arm `A`, with
  `-canary` added to its `job_id`. `plan` refuses a package deck whose
  commanders differ from the baseline deck's, and warns when more than 10
  slots differ or when slots were reassigned (the package deck was not
  built with `deck --base`).
- **`job_id`** is `<experiment>-<arm>-<index, 6 digits>`, e.g.
  `council-base-A-000042`. Canaries keep their baseline id plus `-canary`.
- **`reduce` writes rows for every seat, not only the test deck.** That's
  about four times the rows (roughly 2 M `game_cards` rows for 5,000
  games, which SQLite handles), and it gives gauntlet health and
  milestones for every deck with a game plan without a second pass. A
  `test` column (from the job's `test_seat`) marks the test deck. Phase 3
  jobs have no test seat, so `test` is 0 everywhere for them.
- **"Turn" in rows means the seat's own turn** (`turn.own`), as the
  rubric and the game plans' `by_turn` use it. `game_turn` (the event's
  `t`) is kept alongside where it helps joins.
- **In hand by turn 6** = the card was in hand at any point up to the end
  of the seat's own turn 6. That counts the opening hand, draws, and
  moves to hand. A card cast from hand in that window counts too.
  **Pre-mulligan seven** = starting library depth 1 to 7 (hands are dealt
  from the pinned library, so the top seven are the dealt seven).
- **The battlefield is reconstructed**, because events don't write stack
  moves. A resolved `cast` of a permanent card (type line from
  `deck.json`, or `card`/`token` records for `x`/`t` refs) enters the
  battlefield. So do a `land` record, a `token` record, and a `zone` record
  to `battlefield`. A `zone` record from `battlefield` removes it. A cast
  followed by `countered` or `fizzled` does not enter.
- **Deck identity is checked by content, not by hash alone.** For each
  seat, `game_start` gives `deck_sha256`. If the `deck.json` the job names
  has a different hash, but every slot still holds the same `oracle_id`
  (only groups or roles changed, as in the 2026-12-13 role review),
  `reduce` warns once per deck and uses the current tags. If any slot's card
  differs, the game is refused (exit 1, naming the deck).
- **Unsupported metrics are explicit.** A milestone or modifier that
  schema 1 events cannot measure (trample excess, discover exactly)
  writes `status = 'unsupported'` with a reason, never a guessed value.
- **`results.sqlite` is a contract**, schema 1, documented in
  `docs/results-sqlite.md`. A `meta` table holds `schema_version`, the
  `reduce` build, and input file hashes.
- **Incremental by `job_id`.** `reduce` skips games whose `job_id` is
  already in the database (`--rebuild` drops and rewrites). A game whose
  events appear twice in the inputs keeps the last copy
  (`docs/events-jsonl.md`).

## Packages and commands

- `internal/jobs`: the `jobs.jsonl` line type (read and write) and the
  result-line type (read). Shared by `plan` and `reduce`.
- `internal/experiment`: parse and validate `experiment.yaml`.
- `internal/plan`: experiment to `[]jobs.Job` (baseline and package).
- `internal/board`: replays one game's records into per-seat state (zones
  per ref, battlefield, counters, life, own-turn index), with callbacks at
  each record. Both `reduce` and the milestone evaluator use it.
- `internal/milestone`: evaluates a `gameplan.Plan`'s milestones over a
  replayed game.
- `internal/reduce`: one game plus its job, result line and deck.jsons to
  rows. `internal/store`: SQLite schema, migrations-free create, batched
  inserts in one transaction per input file.
- CLI: `deck-tuner plan <experiment.yaml> [-o jobs.jsonl]` and
  `deck-tuner reduce --jobs <file>... --results <file>... --out
  <results.sqlite> [--rebuild] <events file or dir>...` (a directory is read
  for `*.jsonl` and `*.jsonl.gz`, so phase 4's
  `events/<exp>/<shard>.jsonl.gz` layout works unchanged).

## Steps

### 1. Jobs and experiment contracts

- Write `docs/experiment-yaml.md`: fields `schema_version`, `experiment`,
  `mode`, `arm` (default `A` for baseline, required for package),
  `test_deck`, `pods` (list of `{id, opponents: [3 deck.json paths]}`),
  `seeds` (`{start, count}`, baseline only), `baseline_jobs` (package
  only), `canary_every` (default 20), and job defaults (`turn_limit_rounds`,
  `clock_sec`, `ai_timeout_sec`). Include one baseline and one package
  example.
- Add `pod` and `test_seat` to `docs/jobs-jsonl.md`'s table as optional
  fields written by `plan`.
- Build `internal/jobs` and `internal/experiment` with table tests (good
  file; each missing or bad field; count not a multiple of `4 x pods`;
  package without `baseline_jobs`).
- Verify: `go test ./internal/jobs ./internal/experiment`
  passes. Then read the harness's job parser (`harness/` source, search
  for `schema_version`) and confirm it ignores unknown keys; if it
  rejects them, stop and raise it with Ben (a Java change is outside this
  task's scope).

### 2. `plan`

- `internal/plan`: baseline generation as in the decisions; package
  generation from a baseline `jobs.jsonl` plus canaries; checks on the
  package deck (commanders equal; slot drift warning).
- `deck-tuner plan` writes `jobs.jsonl` (stdout by default) and prints a
  summary to stderr: games per (pod, test seat), seed range, canary count.
- Tests: a 2-pod, 16-game baseline gives 2 games in each of the 8 strata,
  seeds 1 to 16, and the test deck in the right seat with opponents in
  order. A package run from it gives 16 arm-B jobs with matching seed,
  pod and seat, plus one canary (index 0). Package deck checks: different
  commander refused; a hand-built deck with reassigned slots warns.
- Verify: `go test ./internal/plan ./cmd/deck-tuner`; then
  `deck-tuner plan` on a one-pod, four-game experiment (Council as test
  deck, the phase 3 pod as opponents), and play its first job with `make
  sim JOBS=… EVENTS=… RESULTS=…`. The game must play, and its result
  line must carry the `job_id`.

### 3. Fixtures

- Copy four phase 3 games into `internal/reduce/testdata/` as gzipped
  events plus their job and result lines. Use `aa1` seeds 1 and 3, the
  `ab` game for seed 3 (a swapped card), and the longest game by
  `events_bytes`. Source: `~/.local/share/deck-tuner/runs/phase3-2026-12-13/`.
- Add the four `deck.json` files those games name, taken from git at the
  phase 3 commit (`git show ef57c6f:decks/json/<deck>.deck.json`) so their
  hashes match `game_start`. Rewrite the jobs' deck paths to the testdata
  copies. Also add the four game plans as they are now, plus one
  hand-made, tiny event file per tricky case: a countered permanent
  spell, a token leaving the battlefield, a duplicated game (two copies,
  last one kept), and a seat that loses mid-game.
- Verify: `deck-tuner events check` passes on every fixture file.

### 4. Board replay

- `internal/board`: per game, track each ref's zone, the battlefield per
  seat (with the decisions' rule for resolved permanent casts), counters
  per ref, life per seat, own-turn index per seat, and hand contents
  (opening, then draws and moves in and out). Expose `Replay(game, decks,
  onRecord func(state, rec))`.
- Tests on the hand-made fixtures (each case above), and on a phase 3
  fixture: at every `snap` record, the replayed hand equals `snap.hand`,
  the replayed land count equals `snap.lands`, and the creature count
  equals `snap.creatures`. Mismatches on lands or creatures from
  animated lands or similar are listed in the test as known exceptions
  with the card named, never silently ignored.
- Verify: `go test ./internal/board`; every `snap` in the four fixtures
  agrees on hand, with any land or creature exceptions listed.

### 5. `reduce`: games, game_cards, turns

- Schema (exact columns go in `docs/results-sqlite.md`):
  - `games`: `job_id` (PK), experiment, arm, seed, pod, test_seat,
    status, end_reason, censored, censor_reason, winner seat, places
    (JSON), turns, rounds, wall_ms, engine version and build,
    events_sha256, and test deck's place (null without a test seat).
  - `game_seats`: job_id, seat, deck name, deck path, deck_sha256, test
    flag, place, mulligans, lose reason and turn, commander first cast
    own turn, commander casts.
  - `game_cards`: job_id, seat, slot (0 for commanders, with
    `commander_index`), name, start_depth, in_opening_7,
    in_hand_by_turn_6, own turn drawn, how drawn (`draw_step`, `effect`
    with the `by` ref's name, `opening`), own turn first cast, casts,
    mana spent, in hand at end, own turns on battlefield, damage dealt to
    players, times targeted by opponents, how it left the battlefield
    first (`destroyed_or_died`, `sacrificed`, `exiled`, `bounced`,
    `countered`, or null).
  - `turns`: job_id, seat, own turn, game turn, lands, mana, mana spent
    that own turn (casts and activations by the seat from its `turn`
    record to the next seat's `turn`), hand size, library size,
    creatures, power, cmdr_castable, life (own), opponents' life (JSON),
    and hand counts by role (`hand_ramp`, `hand_draw`, ..., one column per
    vocabulary tag, from the deck.json roles of the refs in `snap.hand`).
  - `meta`.
- Views: `deck_health` (per deck and test flag: games, win rate,
  mulligan rate, median lands on own turns 3, 5 and 7, mana spent as a
  share of mana available through own turn 6, median commander first
  cast own turn, share eliminated first) as design "Analysis" lists.
- Tests: exact rows for the hand-made fixtures; on phase 3 fixtures,
  the consistency checks from step 7 run as tests.
- Verify: `go test ./internal/reduce ./internal/store`.

### 6. `milestones`

- Table `milestones`: job_id, seat, deck, milestone_id, kind, status
  (`reached`, `not_reached`, `value`, `unsupported`), own_turn (when
  reached), value (REAL, for `rate` and `also`), part (`''`, a
  `split_by` key, or `also`), reason (for `unsupported`).
- Evaluate all nine check kinds and their modifiers as used in
  `decks/gameplans/*.yaml` today: `by_turn`, `from_turn`, `while`,
  `while_not` (a milestone id means "after that milestone was reached and
  while its condition still holds"), `when: {opponents_left_at_most}`,
  `with: {x_at_least, sacrificed_as_cost_at_least}`, `cards`, `sources`,
  `split_by`, `count`, `on`, `rounds`, `per`. Event names map as
  `docs/events-jsonl.md` "Event names in the game plans" says;
  `discover` uses its documented approximation and the reason column
  says so.
- `sacrificed_as_cost_at_least`: first look at how Extus's Awaken casts
  appear in phase 3 events (sacrifice records with `cost: true` next to
  the `cast` of `<seat>.c1`'s back face). If the count can't be tied to
  the cast reliably, mark it `unsupported` and note it in the results doc.
- Tests: one hand-made game per check kind with the expected status and
  turn, plus every milestone in all six game plans evaluated on the
  phase 3 fixtures without an error (the four pod decks get rows; Giada
  and Prosper are checked against a synthetic game only).
- Verify: `go test ./internal/milestone`; no milestone in the four pod
  plans returns an evaluator error on the fixtures.

### 7. Exit run on phase 3's games

- Check out the phase 3 deck.json files into a scratch directory (step
  3's method), point copies of the phase 3 job files at them, and run
  `deck-tuner reduce` over all 110 games in
  `~/.local/share/deck-tuner/runs/phase3-2026-12-13/`.
- Consistency checks, written as a SQL file (`tools/phase4/checks.sql`)
  and run by `sqlite3`:
  - 110 rows in `games`, unique by seed within each run.
  - `events_sha256` in `games` equals the result line's hash for every
    game.
  - For each seat, draw-step draws equal its own turns (multiplayer has
    no first-turn skip; phase 3 checked the same against Forge's log).
  - The two A-versus-A runs (`aa1`, `aa2`) give identical `game_cards`,
    `turns` and `milestones` rows per seed.
  - Every `game_cards` row with a cast has a draw or opening entry for
    the same card (no casts from nowhere), commanders excepted.
- Deck health: compare `deck_health` with the pilot audit
  (`docs/2026-12-12-pilot-audit.md`: commander cast rate and median first
  cast own turn per deck, rounds per game). Phase 3 used the same pod
  under the same Forge build, so medians within a turn are expected; any
  larger gap gets an explanation in the results doc before the task
  closes.
- Write `docs/2026-12-13-phase-4-core-results.md` (dated by the day of
  the run): the checks, the deck-health table beside the audit's, row
  counts and database size per 100 games, `reduce` time per 100 games,
  and the list of `unsupported` milestones.
- Verify: every check returns its expected count; the results doc names
  each gap.

## After this task

`plan-reduce` keeps what needs the minis: worker LXCs and how they claim
jobs, sharding `jobs.jsonl` and writing `events/<exp>/<shard>.jsonl.gz`,
cross-node A-versus-A, and the overnight 5,000-game baseline with its
deck-health read. It needs `homelab-bench`'s safe workers per mini and
cross-node mismatch rate.
