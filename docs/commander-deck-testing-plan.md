# Commander deck testing tool: plan

As of 2026-12-12. Companion file: `engine-and-pilot-findings.md`.

## Bottom line

The tool is buildable on Forge with a small Java harness, no LLM inside the game loop, and roughly 10,000 to 15,000 LLM tokens per experiment for the write-up.

- **Engine.** Forge's headless `sim` mode plays 4-player Commander AI against AI and accepts an RNG seed (`-s`). Both are in the source at the `forge-2.0.16` tag, dated November 11, 2026.
- **Unit of testing.** Packages of five to ten cards, not single cards. Eight cards worth 3 points each when seen show up in about 2,300 total games (or about 1,150 new Arm B games when reusing a baseline). Note that 3 points on a 25% baseline is a 12% relative jump (clear upgrades or bad cuts); subtle sidegrades near 1 point per card need roughly 19,600 games, so lean on finishing place and fast metrics for fine tuning. One 3-point card needs 6,800 games even when every game is forced to see it.
- **Per-card detail.** A baseline of 5,000 to 10,000 games scores all 99 cards at once with 17Lands-style statistics (centred on opening-7 and in-hand-by-turn-6 win rates, which survive mulligans and early shuffles). That sorts a deck into over-performers, under-performers and an unresolved middle.
- **Same-seed pairing.** Two runs with the same seed stay identical until a swapped card is first seen. That saves 3 to 6 times the games for one card and about 15% for a package of eight, and lets package runs reuse Arm A games straight from the baseline.
- **Logs.** Skip the text log. Forge builds it from structured engine events, and it omits card draws entirely. Subscribe to the event bus, snapshot turn-level board and mana state inside the listener, write sharded compact JSONL, and reduce each game to one row plus one row per card.
- **Existing tools.** DeckCheck rates a deck by having a model read the list. TopDecked offers probability charts and a hand-operated simulator. Neither runs games or measures a swap, so they supply suggestions and this tool tests them.
- **Shape.** Two CLI binaries (a Java harness for `sim` and `preflight`, plus a Go — or Go and `uv`/Python — CLI for the rest) exposing ten subcommands joined by files. No UI.
- **Biggest risk.** Forge's AI pilot, not the engineering. Forge's own docs rate it best with aggro and midrange and "pretty bad for most combo decks", and heuristic AIs also underplay instant-speed interaction, threat assessment and mulligans. Run a lightweight pilot audit in Phase 1 before building the harness.
- **Not confirmed here.** Forge could not be executed in this workspace, so determinism under a fixed seed (including across games in a looping JVM) and seconds per game are unmeasured. They are the first things to test.

## What is verified

The Forge claims below were read directly from Forge source: the master branch on December 12, 2026, and the `forge-2.0.16` tag. Nothing was executed.

| Claim | Status | Where |
| --- | --- | --- |
| `sim -d d1 d2 d3 d4 -f Commander -n N` plays a 4-player pod headlessly | Verified in source; a third party ran it on 2.0.15 | `SimulateMatch.java` |
| Flags `-s` (seed), `-a` (AI profile per player), `-c` (per-game clock, default 120 s) exist in 2.0.16 | Verified. The wiki page does not list `-s` or `-a` yet | `SimulateMatch.java` |
| Shuffles, first-player choice and AI dice rolls draw from one seeded stream | Verified | `MyRandom.java`, `Player.java`, `Aggregates.java` |
| The seed is set once per run, not once per game | Verified | `SimulateMatch.java` |
| Libraries are built in sorted card order, then shuffled | Verified. A swap shifts other cards' slots | `Match.preparePlayerZone` |
| The text log is rendered from engine events and drops all zone changes except battlefield to graveyard or exile, so draws never appear | Verified | `GameLogFormatter.java` |
| `Game.subscribeToEvents` is public; events cover zone changes, casts, resolutions, damage, life, attackers, blockers, mulligans, outcome | Verified | `Game.java`, `game/event/` |
| The game-started event fires after the opening shuffle and before hands are drawn | Verified | `GameAction.startGameLocked` |
| Game-state (puzzle) files only address a `human` and an `ai` player | Verified. They cannot set up a 4-player pod | `GameState.java` |
| AI decisions carry wall-clock timeouts (5 s default) | Verified. Effect on repeatability unmeasured | `AiController.java`, `Game.java` |
| Trigger IDs come from a static counter shared by all threads | Verified. Use one JVM per worker | `Trigger.java` |
| 32,479 unique cards implemented; 46 Commander-legal cards missing, all sticker cards | Verified in Forge docs | `Missing-Cards-in-Forge.md` |

**Measured by someone else, not reproduced.** The open-source MagicBracketSimulator project runs Forge Commander pods in bulk. Its code comments report, for Forge 2.0.15 in October and November 2026: about 7 s for Java and the card database to start, about one CPU core per game, 0.6 to 1.2 GB per JVM with peaks to 1.7 GB, and raw logs near 100 KB per game.

**One real log, measured here.** That project's test fixture is a full 4-player Commander game on Forge 2.0.15: 34 player turns, 31.6 s of wall time, 67.6 KB, 1,053 lines. Phase markers are 42% of the lines. Dropping phase and mana lines leaves 35 KB. It also contains 26 "unsupported card" loader errors, meaning a deck played without some of its cards.

**Not confirmed.**

- That the same seed reproduces the same game at runtime.
- Seconds per game for your decks on your hardware.
- Whether XMage offers a seed option or a batch AI-versus-AI command.
- An official EDHREC API. Third-party tools describe reading public JSON from `json.edhrec.com` without a key.

## Engine choice

Forge is the engine to build on: it is the only option where the pod, the seed and the event stream were all confirmed.

| Option | 4-player Commander, AI vs AI, headless | Seeded RNG | Cost per game | Verdict |
| --- | --- | --- | --- | --- |
| [Forge](https://github.com/Card-Forge/forge/wiki/ai) `sim` mode | Yes, one command | Yes, `-s` | CPU only, about 1 core for 30 s or more | Use this |
| XMage with built-in CPU players | Yes, but through a server plus one headless client per seat | Not confirmed | CPU only | Fallback if Forge's AI proves unusable for a deck |
| XMage with LLM pilots ([mage-bench](https://mage-bench.pages.dev/about), [Commander Bench](https://commander-bench.pages.dev/about)) | Yes | Not confirmed | An LLM call per decision, four pilots per game | Rules out the token budget |
| Custom goldfish simulator | No opponents | Trivial | Thousands of games per second | Add later for mana-base questions only |

The LLM-pilot route is the tempting one, since a model plays more like a person than Forge's heuristics do. It does not scale to this job. mage-bench's whole second season was 214 games across 36 models, and one experiment here needs a few thousand.

Forge is GPL-3. A harness that links against it is fine for personal use and would need a GPL-compatible licence if distributed.

## Comparable tools: DeckCheck and TopDecked

Neither product plays games automatically or measures whether a swap worked. DeckCheck has a model read the list; TopDecked offers probability charts and a hand-operated simulator. That makes both of them inputs to this tool, not substitutes for it.

The address deckcheck.com did not load. The product reviewed is at deckcheck.co. Findings come from each vendor's own pages; neither product was used hands-on. TopDecked's site needs JavaScript, so its details come from its App Store listing and a 2021 Card Kingdom write-up.

|  | DeckCheck | TopDecked |
| --- | --- | --- |
| How a deck is evaluated | A model reads the list against a [rubric](https://deckcheck.co/rubric) and estimates turns to win against three opponents of equal power. No simulation or game data is described. | Charts, mana curve, hypergeometric odds by card type. Card and synergy suggestions come from analysis of other users' decks and tournament results. |
| What comes back | [Threat Index](https://deckcheck.co/articles/howto) from 0 to 96, bracket 1 to 5, twelve benchmarks graded S to F, the cards behind each grade, a written synopsis | Charts and probabilities, bracket detection and rule checks |
| Suggested changes | PowerTune toward a target bracket, ManaTune for lands and ramp, DeckTrim for cuts. Each suggestion carries a reason. | Recommended cards and "Ideas" |
| Playtesting | Manual goldfish with hotkeys, sample opening hands, a Draw Odds calculator | Manual drag-and-drop battlefield, up to four decks on one device |
| Automated games, win statistics | None described | None described |
| Programmatic access | Read-only [API](https://deckcheck.co/docs/api). `/deck` returns the Threat Index, benchmark grades, written analysis and card list with Scryfall IDs. 10 requests per second by default. | None found |
| Cost | 5 free credits a day; one Threat Index scan costs 5 | Free tier; [paid tiers](https://apps.apple.com/us/app/topdecked/id1173388234) at $2.99, $4.99 and $8.49 a month |

DeckCheck reports 170,000 users and 3.96 million analyses, so demand for deck evaluation is proven. All of it is list reading.

### What the plan takes from them

1. **Use them to propose, then test.** PowerTune, DeckTrim and EDHREC all produce swaps with reasons. None checks the result. A `suggest` module collects candidates and the simulator measures them.
2. **A shared vocabulary for card roles.** DeckCheck groups its benchmarks as Resources, Access, Pressure, Interaction and Resilience. Tagging each card with one of those roles lets the analysis report lift by role and test a card against a replacement in the same role.
3. **An `odds` module.** Both products ship a draw-odds calculator, because exact math answers many questions with no games at all. It also predicts how often a card will be seen, which sets the sample size for an experiment.
4. **Treat model scores as noisy.** DeckCheck averages repeat scans into an "Omni-Score", and its rubric allows about half a point of movement between runs. That supports keeping the verdict in code. If the narrator ever emits a rating, average several runs.
5. **Three kinds of evidence, compared.** Math from `odds`, a list reading such as DeckCheck's key cards and weaknesses, and simulated play. Report where they disagree. A "key card" with no measured lift is either a card the AI cannot pilot or a wrong read, and both are worth knowing.

### Limits on using DeckCheck's API

The terms allow read-only integrations that display or reference public deck data. They bar bulk downloading, model training, and building a competing recommendation or analytics product without written permission. Fetching your own public deck and its grades into a personal tool is the narrow case; ask for a key before doing more. Keep it an optional adapter so everything else runs without it.

## Technical architecture

The tool is ten subcommands packaged into two CLI binaries (a Java harness for Forge and a Go — or Go plus `uv`/Python — CLI for everything else), joined only by files, with no UI and no shared service. Each subcommand is useful alone, and a model runs in exactly one of them.

```text
Main chain (every box is a command or a file; files are the only interface)

deck  ->  plan  ->  jobs.jsonl
                        |
                        v
          sim worker (one JVM per physical core, recycled periodically)
            sim harness  <->  Forge engine
                        |
                        v
          events/<exp>/<shard>.jsonl.gz  (batched per worker/shard)
                        |
                        v
reduce  ->  results.sqlite  ->  stats  ->  report.json
                                               |
                                               v
                          narrate (optional, the only LLM call)
                                               |
                                               v
                                           report.md

Side modules (each reads the same files and runs alone)

preflight  can Forge play this deck?             -> gates sim (Java harness)
odds       exact draw odds from deck.json        -> informs plan (optional)
suggest    candidate swaps                       -> informs plan (optional)
digest     paired-game text from two event files -> feeds narrate
```

`narrate` is the only place a model runs. The four side modules read the same files and feed the chain: `preflight` gates `sim`, `suggest` and `odds` inform `plan`, and `digest` feeds `narrate`.

| Module | Reads | Writes | Useful alone as |
| --- | --- | --- | --- |
| `deck` | A pasted list or export file; Scryfall bulk data | `deck.json` with Scryfall IDs, a slot number and a role tag per card; a Forge `.dck` | A list normaliser and differ |
| `odds` | `deck.json` | Exact probabilities: a card seen by turn N, lands by turn N, cards of a role in the opening hand | A draw-odds calculator |
| `preflight` | `deck.json`, a Forge install | Cards Forge cannot resolve; cards flagged as unplayable by the AI | A check that Forge can play a deck |
| `suggest` | `deck.json`; optional adapters for EDHREC, DeckCheck and Commander Spellbook | `candidates.json`: proposed swaps with source and reason | A swap shortlist |
| `plan` | `experiment.yaml`: arms, pods, seeds, mode | `jobs.jsonl`, one line per game | A job generator for any runner |
| `sim` | One job line, or a file of them | Sharded gzipped event records per game, plus a result line | A seeded, repeatable replacement for Forge's own `sim` command |
| `reduce` | Event files | `results.sqlite` with `games`, `game_cards`, `turns` | An events-to-tables converter |
| `stats` | `results.sqlite`, the experiment file | `report.json` | A paired-comparison calculator for any outcome table |
| `digest` | Two event files from the same seed | A short text comparison of the two games | A game summariser |
| `narrate` | `report.json`, digests | `report.md` | The one LLM step |

**Contracts.** Five file formats are the whole interface: `deck.json`, `jobs.jsonl`, event JSONL, the SQLite schema and `report.json`. Each carries a schema version. Any module can be rewritten, skipped, or fed hand-made input without touching the others.

**Running it.** There is no daemon. A Makefile or shell loop chains the commands on one machine. Across several machines, workers claim lines of `jobs.jsonl` through a small jobs table or GNU parallel over SSH.

**Output without a UI.** `report.json` for other programs, `report.md` for reading, `results.sqlite` for ad hoc SQL. Because every step is a command over files, an agent such as Claude Code can drive the chain with no extra integration.

**Real games in the same tables.** `stats` does not care where rows come from, so logging paper games into `games` is free. Do not rely on paper win rates for statistical calibration, however: dozens of real Commander games a year carry ±15 to ±20 point confidence intervals. Use pilot audits and paired-game digests to judge whether simulator findings match your table.

**Why a harness instead of the stock command.** Four things the CLI cannot do: reseed inside the game thread before every game (the CLI seeds once per run, and `master` uses per-thread RNG inside `TimeLimitedCodeBlock.runWithTimeout`), pin library order so a swapped card keeps its slot, enforce a deterministic turn limit alongside the wall-clock cap, and capture draws plus turn-level board snapshots. Paying 7 s of startup per game would add 10% to 20% overhead, so the harness boots once, loops for a batch (for example, 50 to 100 games), and recycles the JVM to limit memory growth and static-counter drift.

**Languages.** `sim` and `preflight` belong together in one Java harness binary because both depend on Forge's card database and loader (`AI:RemoveDeck:All` metadata and exact name resolution). Everything else fits in one Go binary (matching your price tracker and reusing its Scryfall ingestion), with `stats` optionally written in Python (`uv` + `scipy`) so exact McNemar, Wilcoxon signed-rank with ties, stratified permutation tests and Empirical Bayes shrinkage do not have to be hand-rolled. Keeping two or three binaries instead of ten avoids schema-sync boilerplate while preserving the file contracts.

**Capacity, as an estimate.** Three i5-10500T minis give 18 physical cores. At one core per game and 30 to 90 s per game, that is roughly 700 to 2,100 games per hour. At the reported 1.3 GB budget per JVM, 18 workers need about 23 GB. Two caveats to measure in Phase 1: 35W TDP minis thermal-throttle under sustained 6-core load (benchmark 4 or 5 workers per mini against 6 to ensure GC/CPU contention does not trigger Forge's 5 s `AI_TIMEOUT`), and long tail games (board wipes, lifegain, token stalls) can raise average game time well above the single 31.6 s fixture.

**Supporting data.**

- [Scryfall bulk data](https://www.scryfall.com/docs/api/bulk-data) for card types, mana values and name resolution. The [API rate limits](https://scryfall.com/docs/api/rate-limits) make bulk files the right source for this.
- [Commander Spellbook](https://github.com/SpaceCowMedia/commander-spellbook-backend), which exposes combos over a REST API including a find-my-combos endpoint. Use it to flag decks whose win condition is a combo the AI will not assemble.
- EDHREC for candidate swaps. It [collects decks from Archidekt, Moxfield and Scryfall](https://edhrec.com/guides/how-to-use-edhrec). Treat access as unofficial.

## Making the comparison 1:1

A same-seed pair of games is identical only until the swapped card is first seen, and the design is built around that fact.

**What a pair shares.** The seed fixes the first player, all four opening library orders and every AI dice roll. The opponents' decks and AI profiles are the same. The new card sits in the exact library slot the old card occupied.

**Why the harness must pin library order.** Forge sorts a deck by card before shuffling it. Replacing Cultivate with Rampant Growth moves every card that sorts between those names one slot over, so the same seed deals a different library. At the game-started event the harness overwrites each library with an order computed from the seed and the slot list, then re-seeds `MyRandom` with a deterministic derived seed (for example `hash(seed, "post-setup")`) so differences in setup (such as swapping a single commander for partner commanders) cannot shift the downstream RNG stream. Forge has already shuffled by then and has not yet dealt hands.

**What happens after the card appears.** The AI now holds a different card and chooses differently. It consumes the random stream differently, so later shuffles and AI rolls differ too. From that turn the two games are separate games that share an opening. That is expected and still useful.

**Why this helps anyway.** A given card is seen in about 17% to 27% of games, since a player sees 17 to 27 of 99 cards. In every other game the two arms produce the same result and add no noise. Only pairs with different winners carry information.

| Mode | Setup | Question it answers | Pairs for 80% power |
| --- | --- | --- | --- |
| Natural pairing | Same seed, pinned slots | Does this swap change the deck's win rate as it would really be drawn? | About 1,700 if the card adds 10 points when seen |
| Forced placement | Same, plus the swap slot moved to a chosen depth: opening hand, about turn 4, about turn 8 | How much better is the new card than the old one when it shows up? | About 330 for the same 10 points |
| A-versus-A control | Same deck, same seed, run twice | How often does the engine fail to repeat itself? | 200, expecting zero mismatches |

Forced placement measures one card directly. It gives the effect when the card arrives by that depth; multiply by the seen rate to get the natural effect. Spread placements across depths, because opening-hand tests flatter cheap cards. Note one caveat for turn-4 and turn-8 placement: any mulligan or early shuffle (fetchlands, land ramp, tutors) will shuffle a mid-library card away before it is drawn, so record actual delivery rate and analyse mid-game forced placement as intent-to-treat. It is the tool for a single-card question that justifies 2,500 to 7,000 games. Routine testing uses packages.

**Threats to repeatability.**

- AI decisions time out on a wall clock (`Game.AI_TIMEOUT = 5` s). Benchmark worker concurrency per mini (4 to 5 vs 6 workers) to avoid thermal throttling, leave the `-mc` Monte Carlo option off since it budgets by elapsed time, and consider bumping `AI_TIMEOUT` if Phase 1 traces mismatches to it.
- On Forge `master`, `MyRandom` is thread-local while `SimulateMatch` runs `startGame` inside `TimeLimitedCodeBlock.runWithTimeout` on a worker thread. Call `MyRandom.setRandom` *inside* the game thread, not before spawning it.
- Static ID counters (`Trigger.maxId`, card IDs) advance across games in a looping JVM and desktop-oriented Forge can leak memory over long runs. Test cross-position A-versus-A repeatability (same seed run as game #1 vs game #50 in a worker) in Phase 3, and recycle each worker JVM every 50 to 100 games.
- Pin the exact Forge build, JVM version, OS/arch and flags for the life of an experiment, and run cross-machine A-versus-A checks across all three minis.
- Wall-clock game timeouts (`-c 600`) are non-deterministic under CPU load, and dropping timed-out pairs biases against slower strategies (board wipes, stax, lifegain) that stall more often. Enforce a **deterministic turn limit** (for example, scoring a draw after 30 full turn cycles) alongside `-c 600` as an infinite-loop safety net. Report both turn-cap draws and wall-clock timeouts by arm; drop pairs only on wall-clock timeouts.
- Keep 5% of jobs as A-versus-A controls. Their mismatch rate is the noise floor for every result.

**Seats and opponents.** Seat order follows deck order and the first player comes from the seed, so rotate the test deck through all four seats. Use a gauntlet of three to five fixed pods built from your other decks and comparable precons. Run `preflight` and a quick pilot audit on the **gauntlet opponent decks too**: opponents crippled by `AI:RemoveDeck:All` cards or combo-only plans distort the meta. Report results per pod: a swap that helps against only one pod is a meta call, not an upgrade.

**Packages.** Eight swaps put a changed card in 85% of games, so pairing saves only about 15% of the games and the result cannot be pinned on one card. That is acceptable. The package verdict comes from deck win rate, and per-card detail comes from the card statistics under Analysis. Reuse seeds regardless.

## From game logs to compact records

Record engine events instead of log text, and reduce each game to about 100 database rows, so that nothing an LLM reads grows with the number of games.

**Why not parse the text log.**

- It has no draws, so it cannot say which games a card was in.
- It is 68 to 100 KB per game, roughly 17,000 to 25,000 tokens, and 42% of its lines are phase markers.
- Its wording changes between releases. MagicBracketSimulator's parser notes that cast lines carried card IDs in Forge 2.0.10 and lost them by 2.0.12.
- Events carry card IDs. Log text carries names, which collide for tokens and copies.

**Layer 1: events.** Compact JSON lines, gzipped and sharded by experiment and worker batch (`events/<exp>/<shard>.jsonl.gz`, avoiding tens of thousands of loose files in one directory), kept for audit and replay.

- Keep: game start with seed, seats, first player and each library's order by slot; mulligans; turn starts (with a live snapshot from `Game` state for lands, estimated mana available, hand size, life, and creature count/power); zone changes (enriched with current phase/stack context so draw-step draws vs spells/tutors can be distinguished); land plays; casts and activations with mana paid and targets (including whether the controller is an opponent); resolutions and fizzles; attackers and blockers; damage to players with source card; life changes; tokens; game outcome with each player's loss reason.
- Drop: phase changes, mana pool updates, priority passes, tap and untap. Because these are dropped and raw `EventBus` payloads do not carry board totals or available mana, the Java listener must read those summaries from live `Game` state at turn boundaries and cast/activation events rather than trying to reconstruct them later in `reduce`.
- Size: the first budget, 30 KB per game before compression, did not survive measurement. Phase 3 measured 58 to 75 KB per game (about 9 KB gzipped), and cutting to 30 KB would drop records `reduce` needs. Budget since 2026-12-13: 100 KB uncompressed, 15 KB gzipped per game (`docs/2026-12-13-phase-3-results.md`).

**Layer 2: rows.** This is what the statistics run on.

| Table | One row per | Main columns |
| --- | --- | --- |
| `games` | Game | Experiment, seed, pod, seat, arm, winner, test deck's finishing place, final turn, end reason (win, turn cap, wall-clock timeout), timeout flag, wall time, Forge build, event-file hash |
| `game_cards` | Slot in the test deck, per game | Card name and slot, starting library depth, in-hand-by-turn-6 flag, turn drawn, how drawn, turn first cast, mana spent, still in hand at the end, turns on the battlefield, damage dealt, times targeted by opponents, how it left |
| `turns` | Test deck's own turn, per game | Lands, mana available, mana spent, hand size, life, creature count and power, each opponent's life |

Duplicate cards (basic lands, relentless-style cards) keep one row per physical slot in `game_cards` for auditability, and `stats` aggregates them by card name and copy count in hand (for example, 0 vs 1 vs 2+ Forests) rather than scoring individual basic-land slots. A 3,400-game experiment is about 340,000 rows, which SQLite handles without tuning.

**Layer 3: report.** One JSON document per experiment holding the outputs listed under Analysis. Target 2,000 to 4,000 tokens.

**Paired-game digest.** For a pair with different winners, code renders a short text: the shared opening, the turn the games split, then one line per turn for each arm with the test deck's plays, life totals and eliminations. Budget 400 to 600 tokens each. Templates produce it; no model is involved.

**Integrity.** The event-file hash in `games` is what the A-versus-A control compares.

## Analysis

The unit of testing is a package of five to ten cards judged on deck win rate. Individual cards are scored with 17Lands-style statistics from the same games.

### Why packages, not single cards

| Test | Total games (both arms) | New Arm B games (reusing baseline) | Time on the three minis (new games) |
| --- | --- | --- | --- |
| One card worth 3 points when seen, drawn naturally | About 34,000 | About 17,000 | 8 to 24 hours |
| The same card, placed so every game sees it | 6,800 | 6,800 (fresh placement) | 3 to 10 hours |
| Eight cards each worth 3 points when seen | 2,300 | About 1,150 | 0.5 to 2 hours |
| Eight cards each worth 1 point when seen | 19,600 | About 9,800 | 5 to 14 hours |

A single card moves a deck by a fraction of a point, because it is seen in one game in five. Eight 3-point cards add up to about 5 points of win rate, which is cheap to detect. Be realistic about effect sizes: +3 points on a 25% baseline is a 12% relative increase (roughly +6 points in 2-player 50%-baseline Magic), typical of cutting weak cards or fixing structural flaws. Subtle sidegrades in an already-tuned deck are closer to +0.5 to +1.5 points when seen and need far more games — lean on finishing place (1 to 4) and fast proxy metrics for those. Times use the unmeasured estimate of 700 to 2,100 games an hour.

Same-seed pairing matters less for a package's variance reduction (with eight cards changed, 85% of games see at least one of them, saving about 15% of the games), **but reusing the baseline's seeds cuts package compute nearly in half** because Arm A has already been simulated.

Build each package around one question, such as more ramp or cheaper removal, so the verdict means something.

### The loop

1. **Baseline.** Run the unchanged deck for 5,000 to 10,000 games across the gauntlet. One overnight run.
2. **Signal check.** Compute the lift of all 99 cards, then recompute it 200 times with the game labels shuffled **within each `(pod, seat)` stratum** (so pod win-rate and game-length differences do not distort the null). Continue with card statistics only if the real spread is clearly wider than the shuffled spread.
3. **Card table.** Sort the cards into over-performers, under-performers and an unresolved middle (aggregating duplicate cards such as basic lands by name and copy count).
4. **Package.** Replace five to ten under-performers with candidates from `suggest` (or hand-curated lists). Keep role counts the same unless a role count is the question.
5. **Package run.** Run Arm B on the same seeds and pods as the baseline, reusing Arm A's stored results from Step 1 (plus 5% A-versus-A canary jobs to confirm nothing drifted). Apply the decision rule. You can also test multiple competing packages (B, C, D) against the same baseline for 1x cost each.
6. **Read the new cards.** The package arm's own card table scores each new card (topping up the winning arm to 5,000 games if it becomes the new baseline). Any that under-perform go into the next package.

One iteration costs roughly one overnight baseline plus a few hours per candidate package.

### Package verdict

- **Primary outcome.** Win rate under A and under B on the same seeds, tested with an exact McNemar test on the pairs with different winners.
- **Secondary outcome.** Finishing place from 1 to 4, compared with a Wilcoxon signed-rank test. It carries more information than win or loss and is especially valuable for smaller effect sizes.
- **Decision rule.** Fix the run size and threshold before running, for example: adopt if the 90% two-sided interval on the change excludes zero on the positive side (a one-sided 5% test, so one equal package in twenty will be a false winner). Re-run anything surprising on fresh seeds.

Total games (both arms combined; divide by 2 for new Arm B games when reusing a baseline) for 80% power at two-sided 5% significance (95% CI, slightly more conservative than the 90% adoption rule above):

| Cards swapped | Each worth 1 point when seen | 2 points | 3 points | 5 points |
| --- | --- | --- | --- | --- |
| 5 | 40,300 | 10,300 | 4,600 | 1,700 |
| 8 | 19,600 | 5,000 | 2,300 | 860 |
| 10 | 13,500 | 3,500 | 1,600 | 600 |

Assumptions: a 25% baseline (higher baselines near 50% need up to ~32% more games due to larger binomial variance), 20 of 99 cards seen per game, effects that add, and games that are independent once a swapped card appears.

### Card statistics

The per-card table adapts the measures Limited players know from [17Lands](https://mtgazone.com/17lands-in-defense-of-the-data/) to a 99-card deck with mulligans and frequent shuffles.

| Statistic | Definition | How far to trust it here |
| --- | --- | --- |
| In hand by turn 6 (lift) | Win rate when the card reached hand by turn 6 minus when it did not, restricted to games lasting at least 6 turns | **Main ranking measure.** Avoids GIH's long-game survivorship bias (nearly all Commander games reach turn 6) and survives mulligans and early fetch/ramp shuffles. |
| Opening hand (pre-mulligan) win rate | Win rate when the card is in the initial dealt seven | Strictly random (no selection or shuffle bias). Small sample: 7% of games per card. |
| Top-15 starting depth lift | Win rate when the card starts in the top 15 of the library, minus deeper | **Secondary check only.** Mulligans and turn 1–3 fetchlands, land ramp and tutors reshuffle positions 8–15, attenuating signal in shuffle-heavy decks. |
| Game in hand (GIH) win rate | Win rate when the card was in hand at any point | Largest sample, but favours cards seen in long games. |
| Improvement when drawn (IWD) | GIH win rate minus the rate when never seen | Inherits GIH's long-game tilt. Reported because it is familiar. |

Aggregate duplicate cards (basic lands, etc.) by card name and copy count (for example, 0 vs 1 vs 2+ copies in hand) rather than scoring individual slots.

These numbers are cleaner here than in 17Lands' own data in one respect. Every game uses the same deck and the same pilot, so deck quality and player skill cannot leak into a card's score.

They are noisier in another: volume. The 95% range on a card's lift (25% baseline):

| Baseline games | Opening hand (7%) | In hand by turn 6 (~13%) | Game in hand (~20%) |
| --- | --- | --- | --- |
| 5,000 | 4.7 points either way | 3.6 | 3.0 |
| 10,000 | 3.3 | 2.5 | 2.1 |
| 20,000 | 2.3 | 1.8 | 1.5 |

Read the table as three bins. Shrink every estimate toward zero (Empirical Bayes), act on the clear ends, and do not rank the middle.

### Role pooling

Every card carries a role tag, so cards can be scored as a group. With ten ramp cards, 54% of games have at least one in the opening hand, which gives tight estimates from a single baseline. Pooled results answer ratio questions such as 10 versus 12 ramp pieces or 36 versus 38 lands. Those are package tests by nature.

### Fast measures

Some numbers move within a few hundred games, long before win rate does:

- Per card: cast rate when drawn, turn cast against mana value, share of games it ended stranded in hand, damage dealt, how often opponents targeted it.
- Per deck: lands in play on turns 3, 5 and 7, mana spent as a share of mana available, mulligan rate, turn the commander was first cast, share of games eliminated first.

Use them to screen a package with a 500-game run before paying for a full one. A ramp package that does not move mana by turn 5 is not worth the night. They show mechanism, not winning; the package verdict still comes from win rate.

### Single-card tests

Forced placement remains for the occasional question about one card: 1,250 pairs detect a 5-point effect and 3,400 pairs detect 3 points. Reserve it for a contested slot or an expensive purchase.

### Validity checks on every report

- A-versus-A mismatch rate.
- Timeouts and dropped pairs by arm.
- Results split by pod and by seat, to catch an average that hides opposite effects.
- Unresolved cards: zero, or the report is void.

## Where an LLM fits

The verdict needs no LLM; one call per experiment, of about 10,000 to 15,000 tokens, turns the report into an explanation.

| Input to the call | Tokens |
| --- | --- |
| Report JSON: verdict, intervals, validity checks, deck health, top and bottom 15 cards | 2,000 to 4,000 |
| Oracle text for the swapped cards and the commander, plus the list diff | 500 to 1,000 |
| Six to ten paired-game digests | 3,000 to 6,000 |
| Instructions | 500 |
| Written answer | 1,000 to 2,000 |

Feeding raw logs for a 3,400-game experiment would cost 60 to 85 million tokens. One experiment a week through the report path stays under 800,000 tokens a year.

**What the model is asked to do.**

1. Explain the mechanism: what the new card did in the pairs B won, and what the old card did in the pairs A won.
2. Flag pilot artefacts: a card the AI held and never cast, a combo it never assembled, a removal spell it aimed badly. These mean the result reflects the pilot, not the card.
3. Propose the next experiment from the bottom-ten list and the suggest module's candidates.

**What it is not asked to do.** Compute statistics, restate numbers that are not in the report, or decide adopt versus reject. The decision rule is fixed in code before the run.

**Digest selection is code.** Pick pairs with different winners, balanced between both directions and spread across pods, so the model never sees only the favourable games.

**Pilot audit, early and once per deck.** Run a lightweight manual or LLM pilot audit on 3 to 5 stock `sim` logs right in **Phase 1** (for both your test deck and gauntlet decks) so you know immediately whether Forge can pilot your decks before building the harness. Later in Phase 6, automate this using five full-game digests (about 10,000 to 15,000 tokens per new deck), specifically checking commander usage, mulligans, instant-speed interaction, and core synergies.

## Risks and limitations

The statistics can be made as tight as you have CPU for; what they measure is how a card performs for Forge's AI, and that is the limit on every conclusion.

| Risk | Evidence | Mitigation |
| --- | --- | --- |
| The AI pilots some archetypes badly | Forge's docs: untrained, heuristic, best with aggro and midrange, poor to OK with control, "pretty bad for most combo decks"; heuristic AIs also underplay instant-speed interaction, holding up mana, mulligans and commander-damage lines | Lightweight pilot audit in Phase 1 for both test and gauntlet decks. Trust results for creature and value decks first. Read results as new card versus old card, not as absolute win rates. |
| Some cards are blanks for the AI | Source comments: cards scripted `AI:RemoveDeck:All` are ones the AI does not know how to play, and its play loop drops them | Preflight lists every flagged card for both test and gauntlet decks. Do not test a flagged card or include crippled gauntlet opponents. |
| No table politics | AI opponents pick targets by heuristic, not by threat reading or deals | Compare arms inside the same pods only. Calibrate findings with pilot audits and paired-game digests rather than noisy low-volume paper win rates. |
| Games stop repeating under a fixed seed | Wall-clock AI timeouts (`Game.AI_TIMEOUT = 5` s), static counters across games in a looping JVM, thread-local RNG under `runWithTimeout` on `master`, thermal throttling on 35W minis | A-versus-A controls (including cross-position game #1 vs #50 and cross-machine checks). Seed inside the game thread, recycle JVMs every 50–100 games, benchmark worker count per mini. Fall back to unpaired batches if mismatches persist. |
| A deck silently plays short | 26 unsupported-card lines in one real log | Preflight (inside the Java harness) fails the run on any unresolved name. |
| Long games are cut off or bias results | Default clock is 120 s and a timed-out game is a draw; dropping wall-clock timed-out pairs censors slower strategies (wipes, stax, lifegain) | Add a deterministic turn limit (for example, 30 turn cycles) alongside `-c 600` as an infinite-loop safety net. Report turn-cap draws and wall-clock timeouts separately by arm. |
| Results shift with Forge versions | Log text changed between 2.0.10 and 2.0.12; the RNG moved from one shared stream in 2.0.16 to per-thread streams on master | Pin the build and JVM per experiment. Re-run baselines after any upgrade. |
| The gauntlet is not your playgroup | Design choice | Build pods from your own decks (or AI-friendly precons). Report per pod. |
| Decklist sources break | No official EDHREC API confirmed | Import pasted or exported lists. Treat EDHREC and DeckCheck as optional enrichment. |

## Build phases

The first phase decides whether both repeatability and Forge's AI pilot are good enough to justify building the harness, so it comes before any code.

1. **Prove repeatability and run a quick pilot audit.** Install Forge 2.0.16 or later. Convert one of your decks and three gauntlet opponents to `.dck`. Run `sim -d a b c d -f Commander -n 1 -s 42 -c 600` twice and diff the output, then repeat for 50 seeds (and across minis). Benchmark 4, 5 and 6 concurrent workers on an i5-10500T mini to check thermal throttling and `AI_TIMEOUT` impact. Read 3 to 5 full logs (or send them to an LLM) to audit how Forge pilots your deck and gauntlet opponents.
   - Exit: same seed gives the same log in at least 99% of pairs, seconds per game and safe worker count per mini are measured, and the AI plays your target deck and gauntlet without fatal blind spots.
   - If it fails: diagnose non-determinism (most likely `AI_TIMEOUT`) or plan on unpaired batches; swap out gauntlet decks that Forge cannot pilot.
2. **`deck` and `preflight`.** Useful on day one with no simulation: normalise lists (handling MDFCs, split cards, partners, basic lands) into `deck.json` and `.dck`, and run `preflight` (in the Java harness) against Forge's actual loader and `AI:RemoveDeck:All` tags. Defer `odds` until after the core loop works.
   - Exit: all your test decks and gauntlet decks pass `preflight` or have a known list of problem cards.
3. **`sim` (Java harness).** Per-game reseeding inside the game thread, library pinning + post-setup RNG reseed at `GameEventGameStarted`, deterministic turn limit alongside `-c 600`, event recorder with live `Game` state snapshots for turn/mana/target fields, and worker JVM recycling every 50–100 games.
   - Exit: A-versus-A event hashes match both on fresh JVMs and cross-position (game #1 vs game #50), an A-versus-B pair is identical up to the turn the swapped card is seen, and event size is within budget (revised after measurement to 100 KB uncompressed, 15 KB gzipped per game).
4. **`plan` and `reduce`.** Job generation (including reusing stored Arm A baseline seeds for package runs), sharded event storage (`events/<exp>/<shard>.jsonl.gz`), workers across the three minis, and the SQLite schema.
   - Exit: a 5,000-game baseline for one deck completes overnight and the deck-health numbers look like the deck.
5. **`stats` and `digest`.** Package tests (McNemar + Wilcoxon), stratified `(pod, seat)` permutation signal check, 17Lands-style card statistics (`in-hand-by-turn-6`, opening-7, duplicate/basic-land aggregation, Empirical Bayes shrinkage), role pooling, forced placement (with delivery-rate reporting), validity checks, `report.json`.
   - Exit: known-answer tests pass. Replacing eight ramp cards with cards that do nothing is detected as a package, and each blank shows negative lift. Swapping Llanowar Elves for Fyndhorn Elves is not detected.
6. **`narrate`, `suggest` and `odds`.** The single LLM call, automated digest-based pilot audit, draw-odds calculator, and optional adapters for EDHREC, DeckCheck and Commander Spellbook.
   - Exit: a report reads correctly to you for a swap whose answer you already know.

## Sources

- Forge source code, [Card-Forge/forge](https://github.com/Card-Forge/forge): master at commit 27f78f5 (December 12, 2026) and the `forge-2.0.16` tag (November 11, 2026). Files are named in the verification table.
- [Forge AI and simulation mode documentation](https://github.com/Card-Forge/forge/wiki/ai), also in the repository as `docs/AI.md`.
- MagicBracketSimulator by TytaniumDev on GitHub, at commit 5348e2c (December 11, 2026): `DATA_FLOW.md`, `sim_runner.dart`, `sim_capacity.dart`, and the Forge 2.0.15 game-log test fixture.
- [mage-bench](https://mage-bench.pages.dev/about) and [Commander Bench](https://commander-bench.pages.dev/about) for LLM pilots on XMage.
- [Scryfall bulk data](https://www.scryfall.com/docs/api/bulk-data) and [rate limits](https://scryfall.com/docs/api/rate-limits).
- [Commander Spellbook backend](https://github.com/SpaceCowMedia/commander-spellbook-backend).
- [How to Use EDHREC](https://edhrec.com/guides/how-to-use-edhrec).
- [17Lands: In Defense of the Data](https://mtgazone.com/17lands-in-defense-of-the-data/) for the win-rate-in-hand metrics.
- Sample sizes: computed for this plan with the standard two-proportion and McNemar formulas, and checked by simulation.

* DeckCheck: [home page](https://deckcheck.co/), [About](https://deckcheck.co/about), [rating rubric](https://deckcheck.co/rubric), [How to Use DeckCheck](https://deckcheck.co/articles/howto), [External API](https://deckcheck.co/docs/api).
* TopDecked: [App Store listing](https://apps.apple.com/us/app/topdecked/id1173388234) and [Card Kingdom's 2021 write-up](https://blog.cardkingdom.com/card-kingdom-partners-with-topdecked/).
