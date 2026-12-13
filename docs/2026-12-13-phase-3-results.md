# Phase 3 results: the `sim` harness

Task `sim-harness`, plan `plans/done/2026-12-12-phase-3.md`. Contracts:
`docs/jobs-jsonl.md`, `docs/events-jsonl.md`. Exit runs:
`tools/phase3/exit.sh`, raw files in
`~/.local/share/deck-tuner/runs/phase3-2026-12-13/` (not in git, with
`summary.txt`).

## Bottom line

- **Every exit check passes.** A-versus-A on fresh JVMs: 20 of 20 seeds
  give byte-identical events. Cross-position: seed 42 hashes the same as
  game 1 and game 50 of one JVM. A-versus-B (one card swapped in its slot):
  20 of 20 pairs identical up to the first record that mentions the swapped
  slot or a library search by its seat.
- **Size misses the original budget; Ben revised it.** Median 58 KB per
  game uncompressed (p90 75 to 82 KB, max 100.7 KB), about 8 KB gzipped.
  The 30 KB budget was set before measurement; terse keys would cut only
  17%, so meeting it meant dropping records `reduce` needs. Budget since
  2026-12-13: 100 KB uncompressed, 15 KB gzipped. The largest of 110 games
  sits just under the uncompressed limit; the gzipped limit has twice the
  room needed.
- **Speed on the M1** at 4 JVMs: 110 games in 57 min (about 116 an hour),
  game time median 56 s, p90 137 s, max 492 s. No game was censored; none
  hit the turn cap (median 47 game turns, max 63, cap 120).

## Exit runs

Pod in seat order: `the-council-of-four`, `animar-soul-of-elements`,
`pantlaza-sun-favored`, `extus-oriq-overlord`. Defaults: turn cap 30
rounds, clock 600 s, `AI_TIMEOUT` 300 s, Forge's AI in every seat. Forge
2.0.16, `openjdk@17` 17.0.21.1, Apple M1, four `sim` processes at once.

| Check | Jobs | Result |
| --- | --- | --- |
| A-vs-A, fresh JVMs | seeds 1-20, two separate runs (`aa1`, `aa2`) | 20 identical of 20 |
| Cross-position | one JVM, 50 jobs: seed 42 first and last, seeds 101-148 between | game 1 and game 50 hash `31e3134a…7947` |
| A-vs-B | seeds 1-20, seat 1 Council with Arcane Signet (slot 2) replaced by Fellwar Stone (`deck --base`) vs `aa1` | 20 pass: 17 identical, 3 diverge after the slot or a seat-1 library move (seeds 3, 8, 16, at game turns 20, 28, 36) |
| Size | all 110 games | median 58 KB, max 100.7 KB uncompressed; 7.8 to 8.2 KB gzipped per game |

In A-vs-B, 10 pairs stayed identical even though the swapped card was
drawn or tutored (two had it in the opening hand): Forge plays Fellwar
Stone and Arcane Signet the same way here. Only pairs with a different
line of play carry information, as the design expects.

## What the harness does (and what it found on the way)

- **Seeding and pinning** as `docs/jobs-jsonl.md` "Determinism" documents:
  the game seed on the game thread, each library overwritten at
  `GameEventGameStarted` (hands are still empty there) with an order from
  `mix(seed, "library", seat)` over the deck's slots, then the RNG reseeded
  with `mix(seed, "post-setup")`. The self-test pins both derived values so
  another engine can reproduce them.
- **AI deadline**: `AI_TIMEOUT` from the job (300 s). Forge swallows an
  expiry, so a watchdog polls `AITimeoutTracker` (its slots are a static
  map keyed by game and player id) and censors a game whose decision came
  within 10% of the deadline. At `AI_TIMEOUT=3` it fired; at 300 it never
  did in these runs.
- **Turn cap and clock**: a turn past 4 x 30 game turns ends the game as
  `turn_cap`; a clock stop is `stopped`, censored, with no winner, and the
  JVM exits after it (a stopped game's thread can keep running and share
  Forge's static RNG). `sim` plays at most `--max-games` (100) per JVM and
  exits 3 while jobs remain; `make sim` loops.
- **Event records** name cards by deck slot, never by Forge's ids, which
  drift between games in one JVM. Draws are told from tutors by Forge's
  per-turn draw count, which it raises only after posting the move, so the
  recorder decides at the next event. Checked against Forge's text log in
  four games: each seat's draw-step draws equal its turns, engine draws
  carry their source (Council's commander, Beast Whisperer), and a Remand
  on Chaos Warp is a `countered` record.
- **Size cuts** made after the first measurement (74 KB): no setup-phase
  moves (the `opening` record has the kept hands), no slot names in
  `game_start` (they are in the `deck.json` it names), triggers from
  commanders only, no `resolve` record (a cast resolves unless `countered`
  or `fizzled` follows), no `life` record that the `damage` before it
  explains, default-valued fields omitted.
- **A silent failure, fixed**: Forge's event bus logs and drops any
  exception thrown by a listener. The first exit run hit one
  (`MagicStack.peekAbility()` on a stack Forge had just emptied) and lost
  records without failing. Every recorder handler now records its first
  exception and the game is reported `status: error`, censored. The rerun
  had none.

## Not covered by schema 1

- Discover is approximated (Pantlaza's trigger plus a free cast).
- Combat damage split over blockers (trample excess) is not written.
- A library look that moves nothing (scry kept on top, a search that finds
  nothing) is invisible to the A-vs-B rule; no pair failed because of it
  here.
- Cross-machine repeatability and the minis' speed: `homelab-bench`
  (homelab repo).
