# STATE

## What exists

- **Goldfish simulator: `deck-tuner goldfish`** (solo, no opponents;
  mana-base, ramp and draw-versus-ramp screens, never a verdict). `goldfish
  cards DECK.json...` prints each card's mana model and its gaps. `goldfish
  run [--games N] [--seed S] [--deals 'EVENTS-GLOB' --deck-name NAME]
  [--out goldfish.json] [--records FILE] A.deck.json [B.deck.json]` plays
  the decks on the same seeds, or on Forge's own deals; with two variants
  it reports paired differences. The mana model is inferred from the
  Scryfall bulk (`internal/goldfish`), plus per-deck overrides in
  `decks/goldfish/<deck>.yaml` (the four pod decks have one; Giada and
  Prosper do not). Contracts: `docs/goldfish-overrides.md`,
  `docs/goldfish-json.md` (play rules). Exit run: `tools/goldfish/exit.sh`,
  `tools/goldfish/compare_forge.py`. Results:
  `docs/2026-12-13-goldfish-results.md`. 100,000 games take about 2.7 s
  on the Mac.
- **Phase 4 core done: `plan` and `reduce` (offline).** `deck-tuner plan
  EXPERIMENT.yaml [-o jobs.jsonl]` (`docs/experiment-yaml.md`: baseline
  with distinct seeds balanced over (pod, test seat); package = an arm-B
  job per baseline job on the same seed plus canaries, every 20th
  baseline job again as arm A). `deck-tuner reduce --jobs ... --results
  ... --out results.sqlite [--rebuild] [--gameplan-dir DIR] EVENTS...`
  (`docs/results-sqlite.md`: `games`, `game_seats`, `game_cards`, `turns`,
  `milestones`, view `deck_health`; pure-Go `modernc.org/sqlite`;
  incremental by `job_id`, the last copy of a duplicated game wins).
  `internal/board` replays a game into zones and battlefield;
  `internal/milestone` evaluates the game plans. Exit run
  `tools/phase4/exit.sh` + `checks.sql`; results
  `docs/2026-12-13-phase-4-core-results.md`.
- **Phase 4 workers done: runs on forge-1/2/3.** `tools/workers/`:
  `stage.sh EXPERIMENT.yaml OUT_DIR [--push]` (Mac: plan, copy decks and
  game plans, split into 25-job chunks, rsync to forge-1), `run.sh RUN_DIR
  [--slots LIST] [--detach]` (coordinator forge-1: GNU parallel over SSH,
  default `4/:,4/forge-2,4/forge-3`, resumable; ends with status and
  reduce), `run-chunk.sh` (worker: one JVM per chunk, resumes, moves a
  torn chunk to `attempts/`), `status.sh`, `reduce.sh` (builds SQLite on
  local disk, runs `checks.sql` into `checks.txt`), `deploy.sh [HOST]`
  (clean tree only; linux binary, harness jar and scripts to
  `/srv/deck-tuner/bin/<sha>/`, repoints `current`). Run layout: plan
  "Layout on the share" (`plans/done/2026-12-13-phase-4-workers.md`); the
  share is `/srv/deck-tuner` on every forge CT (UNAS `decktuner`). Reach
  forge-1 from the Mac by IP, `forge@10.0.40.68`. Exit run `council-base`
  (5,000 games): `docs/2026-12-14-phase-4-workers-results.md`; its
  `results.sqlite` at `~/.local/share/deck-tuner/runs/council-base-2026-12-14/`,
  events on the share.
- **Goldfish screen in `plan` package mode.** Before writing a package
  run's jobs, `plan` plays the baseline and package test decks solo on
  20,000 seeded shuffles and writes `goldfish.json` beside the jobs
  (`<jobs>.goldfish.json`, or `--goldfish-out`). Outcomes `moves`,
  `moves nothing` (refused, exit 1), `outside goldfish's view`; `--force`
  for one run, `goldfish_screen: refuse|warn|off` in the experiment file.
  New `plan` flags: `--bulk`, `--overrides-dir`, `--force`,
  `--goldfish-out`. Rules and floors: `docs/experiment-yaml.md` ("Goldfish
  screen"); code `internal/plan/screen.go`. Binary paired metrics in
  `goldfish.json` carry `ci95` (schema still 1). Exit run
  `tools/goldfish/screen-exit.sh`; results
  `docs/2026-12-13-goldfish-screen-results.md`. The screen adds about
  1.8 s to `plan`, 1.2 s of it loading the bulk file.
- **Phase 3 done: `sim`.** In the Java harness: `harness sim --jobs
  JOBS.jsonl --events FILE[.gz] --results FILE [--deck-dir DIR]
  [--max-games N]` plays the jobs not yet in the results file, at most N
  (default 100) per JVM, and exits 3 while jobs remain; `make sim JOBS=...
  EVENTS=... RESULTS=...` loops over the recycles. Contracts:
  `docs/jobs-jsonl.md` (seed derivation, library pinning),
  `docs/events-jsonl.md` (records by deck-slot ref, the result line, the
  event-name table for the game plans). Go: `deck-tuner events
  check|hash|diff [--slot S]`. Exit runs: `tools/phase3/exit.sh`; results
  `docs/2026-12-13-phase-3-results.md`; raw files
  `~/.local/share/deck-tuner/runs/phase3-2026-12-13/` (not in git).
  `-Ddecktuner.gamelog=DIR` also saves Forge's text log per job (audit
  only).
- **Phase 2 done: `deck` and `preflight`.** Go CLI `deck-tuner`
  (`cmd/deck-tuner`, `internal/`; Go 1.27, stdlib plus `go.yaml.in/yaml/v3`)
  with `deck` (Moxfield list -> `decks/json/<deck>.deck.json` and
  `decks/forge/<deck>.dck`; `deck diff`; `--base` keeps slots) and `bulk
  fetch`. Java harness `harness/` (plain `javac` against the Forge jar,
  `make harness`, self-test `make harness-test`) with `preflight` ->
  `decks/preflight/<deck>.preflight.json`. `make preflight` reruns both on
  every list. Schemas: `docs/deck-json.md`, `docs/preflight-json.md`,
  `docs/gameplan-schema.md`. Results: `docs/2026-12-12-preflight-results.md`.
- **Scryfall card data** (not in git): `oracle_cards` bulk at
  `~/.local/share/deck-tuner/scryfall/oracle-cards.jsonl.gz` (symlink to the
  dated file, `index.json` beside it), 39,412 cards as of 2026-12-12.
  Refresh with `deck-tuner bulk fetch`.
- **Phase 1 done on the Mac.** Throwaway tools in
  `tools/phase1/` (`txt2dck.py`, `repeat.py`, `tally.py`, and the Java
  probe `probe/SimProbe.java`; see its README). Results:
  `docs/2026-12-12-phase-1-results.md`, `docs/2026-12-12-pilot-audit.md`.
  Raw logs (44 MB, not in git): `~/.local/share/deck-tuner/runs/phase1-2026-12-12/`.
- **Forge on the Mac**: 2.0.16 at `~/.local/share/deck-tuner/forge-2.0.16/`
  (release tarball, sha256 checked), Java Homebrew `openjdk@17` 17.0.21.1
  at `/opt/homebrew/opt/openjdk@17/bin/java`. Not installed on the
  homelab: `homelab-bench` staged it in a throwaway directory per node
  (Temurin 17.0.21.1 tarball) and removed it; results
  `docs/2026-12-13-homelab-bench.md`, raw runs (90 MB, not in git)
  `~/.local/share/deck-tuner/runs/homelab-bench-2026-12-13/`.
- **Decklists** in `decks/`, raw Moxfield text exports, one file per deck.
  Test deck: `the-council-of-four.txt` (Azorius, The Council of Four).
  Gauntlet opponents: `animar-soul-of-elements.txt` (Temur),
  `pantlaza-sun-favored.txt` (Naya dinosaurs), `giada-font-of-hope.txt`
  (mono-white angels), `extus-oriq-overlord.txt` (Mardu aristocrats),
  `prosper-tome-bound.txt` (Rakdos exile and Treasures; not in the pod).
  Forge copies in `decks/forge/*.dck`, now written by `deck-tuner deck`
  (byte-identical to phase 1's `txt2dck.py` output).
  Game plans (schema 1) in `decks/gameplans/`, one per deck.
  - `docs/commander-deck-testing-plan.md`: the plan of record (engine
    choice, module architecture, pairing design, log reduction, analysis,
    LLM use, risks, build phases).
  - `docs/engine-and-pilot-findings.md`: the Forge seams the harness needs
    (classes, files, flags), player-control notes, engines and platforms
    ruled out, and what was not verified.
  - `docs/2026-12-12-hosting-evaluation.md`: homelab vs cloud for the
    sim workers.
- **Remote**: `git@github.com:oflannabhra/deck-tuner.git`.

## Decisions

- 2026-12-12 Engine is Forge (`sim` mode semantics, driven from a small
  Java harness). Alternatives and why they lost: design "Engine choice",
  findings §1.
- 2026-12-12 Ten subcommands in two binaries (a Java harness for `sim` and
  `preflight`; a Go CLI for the rest, `stats` possibly Python via uv),
  joined by five versioned file contracts (`deck.json`, `jobs.jsonl`,
  sharded event JSONL, the SQLite schema, `report.json`); no UI, no daemon.
  Nothing Forge-specific leaks past the Java harness.
- 2026-12-12 Unit of testing is a package of five to ten cards judged on
  paired deck win rate; per-card numbers come from 17Lands-style stats on
  the same games. Single-card forced placement only for contested slots.
- 2026-12-12 `narrate` is the only LLM call; the verdict and its decision
  rule are fixed in code before a run. No LLM pilots.
- 2026-12-12 No importers for Ben's own game logs from online play sites
  (Ben ruled it out). No dependency on Manabrew, gorge, phase.rs,
  Ironsmith, DeepScry, Moxgate or Endstep.
- 2026-12-12 One JVM per worker process, recycled every 50 to 100 games;
  workers per mini set by the phase 1 benchmark; `-mc` off for paired runs.
- 2026-12-12 Deterministic turn limit alongside the `-c 600` wall clock;
  pairs are dropped only on wall-clock timeouts.
- 2026-12-12 Paper-game win rates are not a calibration source; pilot
  audits (phase 1 by hand, phase 6 automated) and paired digests are.
- 2026-12-12 Initial testing uses one four-player pod: the test deck
  (`the-council-of-four`) with `animar-soul-of-elements`,
  `pantlaza-sun-favored` and `extus-oriq-overlord`. `giada-font-of-hope`
  stays in `decks/` but is out of the pod for now.
- 2026-12-12 Same-seed pairing stands: with `game.AI_TIMEOUT` raised to
  300 s, 49 of 49 comparable pairs play the same game (stock 5 s: 82% at
  2 workers, 76% at 4). The phase 3 harness raises it and marks games
  censored on any wall-clock stop (requirements in `sim-harness` notes).
- 2026-12-12 Pilot audit: all four pod decks are pilotable, no swap; the
  cards Forge never casts are listed per deck in the audit and cannot be
  judged by the tool.
- 2026-12-12 Each deck is also scored against a rubric (basics, its own game
  plan in `decks/gameplans/<deck>.yaml`, how games end), split into
  opportunity (the deck) and execution (the pilot). It is diagnosis beside
  the paired win/place verdict, never a composite score. Role balance is
  diagnosed by dose-response and confirmed by package tests
  (`docs/2026-12-12-rubric-and-role-balance-evaluation.md`).
- 2026-12-12 Design docs live in `docs/`, not `plans/`, so per-phase plans
  can follow the plans/ lifecycle.
- 2026-12-12 Role tags come from each game plan's `groups` (Ben), through a
  `roles:` map from group to the fixed vocabulary (land, ramp, draw,
  removal, wipe, counter, protection, defence, threat, engine,
  utility_land). Only `land` is inferred, from the type line. Groups stay
  deck-specific beside the tags in `deck.json`.
- 2026-12-13 Ben reviewed the role maps: `defence` added to the vocabulary
  (pillowfort, attack taxes, fogs, blockers kept back; schema version
  unchanged, the change only adds a tag), Council `tax_opponents` is draw + engine and
  both defence groups are `defence`; removal groups added to Extus, Giada
  and Pantlaza, plus ramp and card_draw groups to Extus and own_wipes groups to
  Council and Pantlaza. Ungrouped cards left now are deliberate: tutors,
  stax and odd engines (`deck-tuner deck decks/<x>.txt` lists them).
- 2026-12-13 Event size budget is 100 KB per game uncompressed, 15 KB
  gzipped (Ben; the design's 30 KB was set before measurement, phase 3
  measured a 58 KB median, ~8 KB gzipped).
- 2026-12-13 An event hash covers a game's lines after `game_start`, so
  two jobs replaying a seed hash the same; a game is censored on a clock
  stop, an AI decision within 10% of `AI_TIMEOUT`, or a recorder error.
- 2026-12-12 A `deck.json` slot (1 to 99, list order) is a card's identity
  for pairing; rebuild a changed list with `deck --base old.deck.json` so
  surviving cards keep their slots. `deck.json` holds Scryfall names only;
  the harness maps them to Forge cards (`CardResolver`: full name, faces
  joined, each face), and phase 3 builds its decks from `deck.json`.

- 2026-12-13 Goldfish card model (Ben): mana is inferred from Scryfall
  for lands, rocks and dorks; ramp spells, draw and corrections go in
  `decks/goldfish/<deck>.yaml`. Draw comes only from overrides, never
  from oracle text. Override rule: model what a solo game can show
  (unconditional draw, draw you trigger, lands you fetch). Effects that
  wait on opponents, combat, deaths or the board are `none:` with a
  reason. Play defaults: the seat comes from the seed, keep 7 with 2 to 5
  lands, a free first mulligan then London, turns 1 to 10.
- 2026-12-13 Goldfish numbers are the deck's opportunity (rocks cast on
  curve); Forge's numbers are opportunity minus execution. On phase 3's
  Council deals, lands agree within 1 in 86–100% of deals; goldfish mana
  and commander turn run about a turn ahead, because Forge casts its rocks
  late (`docs/2026-12-13-goldfish-results.md`).
- 2026-12-13 Goldfish screen (Ben): runs inside `plan`, never changes a
  job, and refuses only a package that touches a land, source, ramp or
  draw slot and moves no metric past its floor. Refusal is always one
  flag away, because real games show what goldfish cannot. Floors are
  fixed in code, sized against the 36-versus-38 result.

## Quirks

- Forge casts mana rocks late: in phase 3, Council's Decanter of Endless
  Water, Mind Stone and Arcane Signet went out about 4 turns after being
  drawn. Its mana estimate (`turns.mana`) does count a rock once it's out,
  but runs a little below the land count (non-land mana −0.19 at own turn
  5).
- Forge mulligans often, and the first is free: over 5,000 games Council
  mulligans in 50% but keeps 7 in 75%, Animar mulligans in 20% and keeps 7
  in 96%. The decision follows the land count of the first seven (always at
  0-1 lands, almost never at 4); at 2 lands it depends on the deck
  (Council 84%, Extus 66%, Pantlaza 57%, Animar 4%). "Keeps 7" (audit,
  rubric doc) means kept size, not no mulligan.
- Scryfall oracle text says "This land enters tapped." (or the card's own
  name, as on Minas Tirith), and gives a basic land's mana as reminder text
  in parentheses. Goldfish's inference reads both forms.

- `reduce` numbers (M1 Mac, phase 3's pod): 4.5 s and 5.8 MB per 100
  games (400 cards and about 47 `turns` and 36 `milestones` rows a game).
  The board replay agrees with the engine's snaps on lands, library and
  life always; creature counts are off on 1.6% of snaps (phasing and
  control changes the events do not carry), hands on 0.1% (countered
  spells returned to hand), corrected from the snap. At 5,000 games on
  forge-1: 432 s, 371 MB. A countered spell returned to hand and recast
  before the next snap is marked in hand by the cast (`ce3c2dd`).
- Events past the 100 KB budget: 229 of council-base's 5,000 games (4.6%),
  largest 192 KB; median 58 KB, 8.5 KB gzipped.
- Event data quirks `reduce` relies on: Treasure tokens are named
  `Treasure Token` (match the subtype); a spell's cost sacrifices are a
  run of `sacrifice cost:true` records right before its `cast`, mixed with
  Treasures sacrificed for mana; Awaken the Blood Avatar casts show mana
  value 8. Discover is approximated (Pantlaza trigger then a free cast);
  game-plan `sources: {keyword: ...}` is unsupported (no keywords in
  deck.json; only Giada's `air-pressure` uses it).
- Pantlaza's commander median is own turn 6 over 5,000 games (quartiles 5
  and 8); the audit's 5 and phase 3's 7 were small samples inside that
  spread. Extus's Awaken rarely sacrifices two creatures (3% of games):
  Forge pays with mana.
- The pod over 5,000 games (council-base): wins Pantlaza 43%, Extus 21%,
  Council 20% (17.7-22.7% by seat), Animar 16%. Council draws 24.6 cards
  a game from effects and decks itself in 5.9% of games (Pantlaza 2%).
  Median 12 rounds, max 21. Details and the dead cards per deck:
  `docs/2026-12-14-phase-4-workers-results.md`.
- Phase 1 numbers (M1 Mac, this pod): about 100 games an hour at 2 to 4
  workers; game time median 42 to 74 s, p90 140 to 273 s; 126 KB of
  text log per game. Phase 3 harness: 116 games an hour at 4 JVMs, median
  56 s, p90 137 s, max 492 s; events median 58 KB (max 100.7 KB), ~8 KB
  gzipped. Minis (i5-10500T, probe with fresh JVM per game, AI deadline
  300 s): 4 workers per mini is the knee (games/h 49 at 2, 75 at 4, 80 at
  5, 82 at 6; game median 67/96/113/138 s). Measured with the harness
  (council-base, 2026-12-14): 346 games an hour on the three minis at 4
  workers each (116-121 per mini; game median 72 s, p90 226 s), so a
  5,000-game baseline takes about 14.5 h, evening to next afternoon;
  1.2% censored at a 900 s clock. Same-seed games are
  identical across the Mac and all three minis (only seed 13's protection
  label differs, as within one machine); pairs may span nodes. Stock 5 s
  deadline on a mini at 4 workers: 66% of pairs match. Pkg max 85 C, no
  throttling. Details `docs/2026-12-13-homelab-bench.md`.
- Forge's event bus (Guava) logs and drops exceptions thrown by a
  listener; the recorder catches its own and fails the game instead.
- Forge raises a player's per-turn draw count only after posting the
  library-to-hand move, posts `GameEventSpellResolved` before removing the
  spell from the stack, and keeps `isResolving()` true while the stack is
  already empty (so `peekAbility()` can throw).
- `AITimeoutTracker` slots are a static map keyed by
  `key(game.getId(), player.getId())`, readable from any thread
  (`getRemainingFraction`); that is how the harness sees deadline
  near-misses Forge would hide.
- Forge's AI decision deadline (`Game.AI_TIMEOUT`, 5 s wall clock) breaks
  repeatability under load and can expire silently (`AiController`
  catches `AITimeoutTracker.Expired`). It is a public field per `Game`.
- Stock `sim` prints its game log only after the game ends; lines above
  the first `Mulligan:` are AI diagnostics. `Match Duration` is wall clock.
- A game the clock stops is scored badly by Forge (every player "has won",
  a winner named anyway): treat it as censored.
- `forge.view.Main` starts Sentry crash reporting (hard-coded DSN,
  `sentry.asgardsrealm.net`) before `sim`. Driving Forge directly needs
  `GuiBase.setInterface(new GuiDesktop())` before `FModel.initialize`.
- Forge logs Animar's protection keywords in an order the seed does not
  fix (`Replacement Effect: Protection from white/black`).
- Forge's AI almost never casts an `AI:RemoveDeck:All` card from hand.
  Over 5,000 games most of their casts come from other zones or free
  casts: Marauding Raptor was cast 450 times, 1 from hand (Pantlaza's
  discover), and Tranquil Frillback 484 times, 12 from hand. Unflagged
  cards (Peregrine Drake, The One Ring) are never cast either, so the
  flag is weak evidence of a dead card.
- Driving Forge from any working directory: override
  `GuiDesktop.getAssetsDir()` to the install path before `FModel.initialize`
  (`harness/.../ForgeBoot.java`). Forge reports its version as
  `2.0.16-SNAPSHOT-11.11`.
- Scryfall's bulk-data index offers only `jsonl_download_uri` (gzipped JSON
  lines), no JSON-array `download_uri` (checked 2026-12-12).
- Forge sorts a deck by card before shuffling, so a swap shifts other
  cards' library slots; the harness must pin library order at the
  game-started event.
- Forge's text log omits draws; record engine events instead.
- Moxfield's text export lists the 99, then an optional `SIDEBOARD:`
  block (the maybeboard, not in the deck), then the commander alone after
  a blank line. `deck` must take the trailing block as the command zone.
  Multi-face cards come either as the front face only (MDFCs such as
  Extus, Oriq Overlord) or as both faces joined by a single `/`
  (`Funeral Room/Awakening Hall`), not Scryfall's ` // `.
- Forge is GPL-3: fine for personal use; distributing the harness needs a
  GPL-compatible licence.

## Secrets

- None yet. When `narrate` or a `suggest` adapter needs a key, add
  `secrets.enc.yaml` + `.sops.yaml` (mac and lxc recipients) and `.envrc`
  from flanhub `templates/envrc`.
