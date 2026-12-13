# Phase 4 core results: `plan` and `reduce` (2026-12-13)

Task `plan-reduce-core`, plan `plans/done/2026-12-13-phase-4-plan-reduce-core.md`.
Exit run: `tools/phase4/exit.sh` (reduces phase 3's raw files from
`~/.local/share/deck-tuner/runs/phase3-2026-12-13/` into
`build/phase4-exit/results.sqlite`, then runs `tools/phase4/checks.sql`).

## What was built

- `deck-tuner plan <experiment.yaml> [-o jobs.jsonl]`: `docs/experiment-yaml.md`
  (schema 1, modes `baseline` and `package`). Baseline: distinct seeds,
  strata balanced over (pod, test seat). Package: an arm-B job per
  baseline job with the same seed, pod, seat and opponents, plus canaries
  (every 20th baseline job again as arm A). Jobs gain the optional fields
  `pod` and `test_seat` (`docs/jobs-jsonl.md`; the harness ignores unknown
  keys, checked in `harness/.../Job.java`).
- `deck-tuner reduce --jobs ... --results ... --out results.sqlite
  [--rebuild] [--gameplan-dir DIR] EVENTS...`: `docs/results-sqlite.md`
  (schema 1: `games`, `game_seats`, `game_cards`, `turns`, `milestones`,
  `meta`, `inputs`, view `deck_health`). Rows for every seat; incremental
  by `job_id`; a game duplicated in the inputs keeps its last copy.
- `internal/board`: replays a game's records into zones, battlefield,
  counters, life, own turns and hands (the battlefield is reconstructed:
  events carry no stack moves). `internal/milestone`: all nine check kinds
  and their modifiers as the six game plans use them.

## Smoke test of `plan`

A one-pod, four-game baseline (Council as test deck, the phase 3 pod) gave
one job per test seat, seeds 1 to 4. Its first job, `smoke-A-000000`,
played in `make sim` (212 s, win for seat 3 in 63 turns) and its result
line carries the `job_id`. Its event hash equals phase 3's `aa1-1` (same
seed, same seats): the 2026-12-13 role-tag edits to the deck.json files did
not change play.

## Checks on phase 3's 110 games

| Check | Got | Expected |
| --- | --- | --- |
| games reduced (a hash mismatch with the result line refuses the game) | 110 | 110 |
| seeds repeated within a run | 1 (xpos seed 42, first and last game of a JVM, on purpose) | 1 |
| xpos seed-42 games with distinct hashes | 1 | 1 |
| seats whose draw-step draws differ from their own turns | 0 | 0 |
| seats that lost in their own turn before its draw step (info) | 1 | |
| aa1 vs aa2 rows differing per seed: `game_cards`, `turns`, `milestones` | 0, 0, 0 (8000, 990, 760 rows each side) | 0 |
| cards cast from hand that were never in hand | 0 | 0 |

`reduce` refused nothing, warned nothing (the phase 3 deck.json files from
`ef57c6f` match `game_start`'s hashes) and dropped no duplicates.

### Board replay against the engine's snapshots

Every `snap` (5,130) was compared with the replay before the replay
resyncs the hand from it:

- lands, library size and life: agree on all 5,130.
- hand: agrees on all but 5. Each is a countered spell that went back to
  its owner's hand (Remand); stack moves are not written, so the replay
  had it in the graveyard. The snap resync corrects it; `turns` reads
  hands from the snap anyway.
- creature count: off on 84 snaps (1.6%). Named causes: phasing (Ripples
  of Potential phases out Animar's creatures; schema 1 has no phasing
  record) and control changes the events do not carry. Two control rules
  close most of the rest: activating or attacking with a permanent marks
  its controller, and a card reanimated from a graveyard enters under the
  control of whoever controls the resolving card. `turns.creatures` comes
  from the snap, so only battlefield milestones (`on_battlefield`,
  `together`, `survives`, `creatures_on_battlefield`) see the gap.

## Deck health beside the pilot audit

`deck_health` over the 110 games (Council in seat 1 throughout, as in the
audit's fixed-seat games; the arm-B Council is its own row) next to
`docs/2026-12-12-pilot-audit.md`:

| Deck | Commander cast (here) | (audit) | Median first cast, own turn (here) | (audit) | Win rate (here) | (audit) |
| --- | --- | --- | --- | --- | --- | --- |
| Council | 0.94 (B: 0.95) | 0.94 | 6 (B: 6) | 6 | 0.11 (B: 0.10) | 0.10 |
| Animar | 0.98 | 0.92 | 5 | 4 | 0.25 | 0.10 |
| Pantlaza | 0.90 | 0.92 | **7** | 5 | 0.52 | 0.54 |
| Extus | 0.99 | 0.96 | 5 | 5 | 0.13 | 0.26 |

Rounds per game: median 12 (audit 12), max 16 (audit 21).

Other columns (lands at own turns 3/5/7, mulligan rate, mana use, first
eliminated) are in the view; mana use through own turn 6 runs 0.98 to
1.2 because a snap's `mana` is the estimate before that turn's land drop
and Treasures.

**Pantlaza's gap (two turns).** Not a `reduce` error: computing the first
cast straight from the raw events gives the same median (7 over 99 casts),
and the audit's `tally.py` counts own turns the same way. It holds on
distinct games only (aa1: 7 over 18; xpos: 6.5 over 44), so it is not the
repeated seeds of aa1/aa2/ab. The spread is wide (quartiles about 5 and
8), and the two samples were played differently: phase 1 under stock
Forge (5 s AI deadline, Forge's own shuffle), phase 3 with a 300 s
deadline and pinned libraries. The likeliest reading is that a longer
deadline and the different deals change how early the AI commits six
mana to Pantlaza. The overnight 5,000-game baseline (`plan-reduce`) will
settle Pantlaza's real median. Animar's one-turn gap and the win-rate
moves (Animar up, Extus down) sit within what 50-game samples allow.

## Milestones

- 3,940 rows (about 36 per game across four seats).
- Unsupported in the six plans: Giada's `air-pressure` (sources by
  keyword: deck.json carries no keywords). Giada is not in the pod, so no
  row was written.
- Approximated: Pantlaza's `discover-engine` (a commander trigger
  followed by a free cast; the reason column says so).
- Extus's `avatar` (`sacrificed_as_cost_at_least: 2`): the sacrifices
  paid for Awaken the Blood Avatar appear as a run of `sacrifice` records
  with `cost: true` immediately before its `cast` (mana value 8 marks the
  back face), so the count is tied to the cast. Only creatures count,
  because Treasures sacrificed for mana sit in the same run. Awaken was
  cast 36 times in 26 games; only 2 games reached two creature
  sacrifices. Forge mostly pays with mana and Treasures instead of
  sacrificing fodder, which is itself a pilot finding for Extus.
- Other first numbers, for scale: Council `commander-early` 36 of 90,
  `engine` 29 of 90; Extus `engine-online` 16 of 110; Pantlaza
  `big-board` 46 of 110.

## Size and time

| Per 100 games | |
| --- | --- |
| `game_seats` | 400 rows |
| `game_cards` | 40,000 rows |
| `turns` | about 4,660 rows |
| `milestones` | about 3,580 rows |
| database | 5.8 MB |
| `reduce` time (M1 Mac, plain JSONL inputs) | 4.5 s |

At 5,000 games: about 290 MB and four minutes.

## Contract fixes found on the way

- `docs/events-jsonl.md`: Treasure tokens are named `Treasure Token`; the
  event table now matches by the Treasure subtype in `types`.
- `docs/results-sqlite.md`: `mana_use_t6` explains why it can exceed 1.
