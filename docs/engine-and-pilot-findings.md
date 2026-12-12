# Engine alternatives, pilot interface and online platforms: findings

Date: 2026-12-12
Companion to: "Commander deck testing tool: plan" (the main plan document).
Audience: a coding session implementing the plan. This file records what was checked, what was decided, and what was not verified, so the session does not have to redo the research.

Verification labels used below:

- **[source]** read directly in Forge source (master at commit 27f78f5, 2026-12-12, and tag `forge-2.0.16`, 2026-11-11). Nothing was executed.
- **[vendor]** stated on the project's own page or README. Not independently tested.
- **[third-party]** stated by someone other than the project.
- **[estimate]** my own rough estimate.
- **[unverified]** not checked.

---

## 1. Decisions for the implementer

1. The `sim` backend is **Forge**, called directly from a small Java harness. No other engine met all four needs: 4-player Commander, AI in every seat, a seed, and near-complete card coverage.
2. The JVM is confined to one Java harness binary exposing `sim` and `preflight` subcommands. Everything else stays outside the JVM (one Go CLI, with `stats` optionally in Python via `uv` + `scipy` so statistical tests do not have to be hand-rolled).
3. Keep the engine behind the file contract: `jobs.jsonl` in, sharded event JSONL out. No Forge types, class names or log wording may leak into `reduce`, `stats`, `digest` or `narrate`. A second backend later should mean rewriting the Java harness (`sim` and `preflight`) only.
4. Leave a **pilot seam** in the harness (section 3), default off. The default pilot is Forge's own AI.
5. Do not depend on Manabrew, gorge, phase.rs, Ironsmith, DeepScry, Moxgate or Endstep.
6. Do not build importers for the user's own game logs from online play sites. The user ruled this out.
7. Run one JVM per worker process, and recycle each worker JVM every 50 to 100 games. Do not run concurrent games in one JVM (section 2, static state), and verify cross-position repeatability (game #1 vs game #50 in a looping JVM) in Phase 3 to catch static-counter drift or memory leaks.

---

## 2. Forge seams the harness needs

All **[source]**. Paths are relative to the Forge repository root.

| Need | Where | Notes |
| --- | --- | --- |
| Reference for a headless match | `forge-gui-desktop/src/main/java/forge/view/SimulateMatch.java` | The stock `sim` command. Copy its setup sequence. |
| Boot | `FModel.initialize(null, null)` | Loads the card database once. Third-party measurement: about 7 s with JVM start. |
| Rules | `new GameRules(GameType.Commander)`, `rules.setAppliedVariants(EnumSet.of(type))`, `rules.setSimTimeout(seconds)` | Default sim timeout is 120 s per game; a timed-out game is scored a draw. Add a deterministic turn limit (e.g., 30 full turn cycles) in the harness alongside `-c 600` to avoid wall-clock censoring bias against slower strategies. |
| Seats | `RegisteredPlayer.forCommander(deck)`, then `rp.setPlayer(GamePlayerUtil.createAiPlayer(name, index, profile))` | `GamePlayerUtil` is in `forge-gui/src/main/java/forge/player/`. Seat order follows list order. |
| AI profiles | `forge-gui/res/ai/*.ai` | Files present: Default, Cautious, Reckless, Experimental, Hard, Hardest. Selected per player. |
| Match and game | `new Match(rules, players, "Test")`, `match.createGame()`, `game.setNoGUIUser()`, `match.startGame(game)` | The stock code wraps `startGame` in `TimeLimitedCodeBlock.runWithTimeout` (which runs on a worker thread). |
| Seed | `MyRandom.setRandom(new Random(seed))` in `forge-core/src/main/java/forge/util/MyRandom.java` | Per-thread on `master`; one shared static stream in 2.0.16. On `master`, call it **inside** the runnable passed to `runWithTimeout` (on the game thread), not on the caller thread, and re-seed deterministically inside `GameEventGameStarted` after pinning libraries. Shuffles, first-player choice and AI dice all draw from it. |
| Events | `game.subscribeToEvents(Object)` in `forge-game/src/main/java/forge/game/Game.java` | Guava `EventBus`. Event classes are in `forge-game/src/main/java/forge/game/event/`. Raw payloads omit board totals, mana available, and draw source, so the listener must snapshot live `Game` state at turn hooks and capture mana paid + targets on cast/activation events. |
| Hook for pinning library order | `GameEventGameStarted`, fired in `GameAction.startGameLocked` | Fires after the opening shuffle and before opening hands are drawn. Re-seed `MyRandom` deterministically after pinning so single-commander vs partner decks do not shift the RNG stream. |
| Why pinning is needed | `Match.preparePlayerZone` | Sorts the deck by card before shuffling, so a swap shifts other cards' slots. |
| First player | `Aggregates.random(game.getPlayers())` | Drawn from the seeded stream. |
| AI decision timeout | `Game.AI_TIMEOUT = 5` (seconds), used in `forge-ai/.../AiController.java` | Wall-clock. Can break repeatability under CPU load or thermal throttling on 35W minis; consider raising or patching if Phase 1 traces mismatches to it. |
| Monte Carlo AI option | `-mc` flag, `forge-ai/.../simulation/FlatMonteCarloPicker.java` | Budgets by elapsed time. Leave off for paired runs. |
| Static state | `Trigger.maxId` in `forge-game/src/main/java/forge/game/trigger/Trigger.java` | Shared across threads and increments across games in a looping JVM. Reason for one JVM per worker, periodic JVM recycling (every 50–100 games), and cross-position repeatability checks. |
| Cards the AI cannot play | Card scripts flagged `AI:RemoveDeck:All` | Source comments say the AI's play loop drops them. `preflight` must report them. |
| Game-state files | `forge-game/src/main/java/forge/game/GameState.java` | Address only a `human` and an `ai` player. Not usable to set up a 4-player pod. |

Stock CLI flags, for reference: `-d` decks, `-D` deck directory, `-f` format, `-n` games, `-m` match size, `-s` seed, `-a` AI profile per player, `-c` per-game clock, `-mc` Monte Carlo AI, `-q` quiet.

### Player control in Forge

- `forge-game/src/main/java/forge/game/player/PlayerController.java` is an abstract class with **113 abstract methods**. Every player decision goes through it: abilities to play, targets, attackers and blockers, cost payment, mulligans, choices for effects.
- Two implementations ship: `forge-ai/src/main/java/forge/ai/PlayerControllerAi.java` and `forge-gui/src/main/java/forge/player/PlayerControllerHuman.java`.
- A seat gets its controller from a factory. `forge-ai/src/main/java/forge/ai/LobbyPlayerAi.java` implements `IGameEntitiesFactory`; its `createIngamePlayer(Game, int)` builds the `Player` and calls `setFirstController(new PlayerControllerAi(...))`.
- There is no plugin registry and no external protocol. A new pilot is a new subclass plus a factory, wired in by the harness.
- `PlayerControllerAi` is not final. The practical route is to subclass it, override only the decisions of interest, and inherit Forge's heuristics for the rest.

---

## 3. Pilot interface (proposed, optional, not in the first build)

### Background

- There is no open standard for Magic pilots. **[unverified beyond the projects reviewed here]**
- Other games have them: UCI for chess engines, GTP for Go engines, and the Gymnasium reset/step interface with PettingZoo for multi-agent reinforcement learning. (General knowledge, not looked up for this file.)
- The Magic projects reviewed converge on one shape: the engine lists the legal actions and the pilot returns an index. managym does this with `env.reset(setup)` and `env.step(index)`, returning `obs, reward, terminated, truncated, info`. **[vendor]**
- Moxgate's learned pilot is a working precedent for a partial override: its neural network picks spells, abilities and mulligans, and Forge's AI still handles combat and targeting. **[vendor]**

### Proposed contract, version 0

Transport: JSON lines over stdin/stdout of a child process, one process per seat that uses an external pilot.

Request, engine to pilot:

```json
{
  "schema_version": 0,
  "game_id": "exp12-seed42-A",
  "seat": 2,
  "decision": "play_or_pass",
  "observation": { "turn": 5, "phase": "main1", "life": [40, 37, 40, 31], "hand": ["..."], "battlefield": { "...": "..." }, "stack": [] },
  "legal_actions": [
    { "index": 0, "kind": "pass" },
    { "index": 1, "kind": "cast", "card": "Cultivate", "card_id": 118 }
  ],
  "deadline_ms": 2000
}
```

Response, pilot to engine:

```json
{ "choice": 1 }
```

Rules:

1. **Fallback.** On timeout, malformed output or an out-of-range index, the harness calls the inherited Forge AI method and records that it did.
2. **Scope.** Start with two decision types: mulligan, and which spell or ability to play at priority. Everything else stays with Forge's AI. The exact `PlayerControllerAi` method names to override were not mapped; read the class before designing the overrides, noting that `AiController.chooseSpellAbilityToPlay()` often bundles target and mode choices with spell selection, so cleanly isolating `play_or_pass` from targeting may require extra care.
3. **Hidden information.** The observation contains only what that seat can legally see. Never include other hands or any library order.
4. **Determinism.** A pilot must give the same answer for the same request, or same-seed pairing breaks. For a language model that means temperature zero and a fixed seed. Record the pilot's name and version in the `games` table.
5. **Wall clock.** A slow pilot must not interact with Forge's own 5-second AI timeout. Give the pilot call its own deadline and keep it outside the inherited AI code path.

### What an external pilot is for

- A pilot audit on a new deck.
- One seat in a few dozen games.
- Labelling decisions on sampled game states to train something small.

It is not for bulk simulation. **[estimate]** A small language model on an M-series Mac would take several seconds per decision and several hundred decisions per 4-player game, so tens of minutes per game.

---

## 4. Engines reviewed

| Engine | Language | Confirmed | Blockers for this project | Status and licence |
| --- | --- | --- | --- | --- |
| Forge | Java | 4-player Commander AI vs AI headless, seed flag, event bus, 32,479 unique cards with 46 Commander-legal cards missing **[source]** | AI quality; wall-clock AI timeouts | Active. GPL-3. |
| XMage | Java | Player types are plugin JARs registered under `playerTypes` in `config.xml`; ships a minimax bot ("Computer - mad"), a Monte Carlo tree search bot and a draft bot **[third-party doc mirror]**. LLM pilots run against it through a headless client in mage-bench and Commander Bench **[vendor]** | Needs a server plus a client session per seat. Seed option and batch AI-vs-AI command not confirmed | Active. |
| gorge | Go | `cmd/mtgsim` plays headless bot-vs-bot games; two to eight seats including Commander; deterministic, hash-chained event log that replays byte for byte; card scripts fetched from Forge **[vendor]** | README says it is not at rules parity with mature engines and not ready for production use; being deprecated in favour of a successor named gaussian, which was not reviewed | Deprecated. Apache-2.0. Version dated 2026-12-08. |
| phase.rs | Rust | 34,300+ cards parsed from MTGJSON; AI with per-card logic and game tree search **[vendor]** | README says thousands of cards are unimplemented. Headless AI-vs-AI, multiplayer AI and seeding are not stated | Alpha. MIT or Apache-2.0. README copy from 2026-09-18. |
| Ironsmith | Rust, WASM | Deterministic engine; claims every Commander-legal card works as of 2026-10-20 **[vendor, self-claim]** | No strategic AI: the other seat passes priority and answers required choices. Terminal build is two-player | Active. Licence not identified. |
| managym / manabot | Rust engine, Python agent | Deterministic from a seed; many games at once; about 25.3M-parameter policy; 64.4% wins against its strongest heuristic bot on a held-out set; trained on a Colab L4; forward-only Metal path through MLX **[vendor]** | 1,569 deck-eligible cards; two seats; multiplayer and Commander explicitly out of scope | Active research. MIT. v0.3.2, 2026-12-05. |
| Manabrew | TypeScript client, Rust, Java Forge | Client and multiplayer layer for Forge; documented decision protocol (game view, prompts for choices, priority and costs, mulligan, combat and targeting) **[vendor]** | Its Rust rules engine and parity harness are deprecated; games no longer run on the Rust engine (README indexed about 2026-12-08). Adds a relay and a protocol without adding seeding, event capture or library pinning | Pre-release. AGPL-3.0-or-later; Forge-derived parts GPL-3.0-or-later. |
| DeepScry (deepscry.net) | Rust | Research engine aimed at tree search; deterministic simulation and undo-log rewind as design goals; card data from Forge; site claims about 4 million game-actions per second per core **[vendor]**. Bug-report URLs show `heuristic` and `mcts` controllers and a `seed=` parameter | Only two seats observed (`p1`, `p2`), even with Commander decks. An open rules deviation: engine auto-picks targets for triggered abilities (bug tracker issue 167, reopened 2026-09-23). Card coverage, headless batch runner, source visibility and licence unknown | Experimental. |

Notes:

- Manabrew's earlier README mentions compiling Forge with GraalVM `native-image` for a native engine. If that works for headless simulation it would cut JVM startup and memory while keeping Forge's rules and AI. **[unverified]**
- A different project also uses the name Deepscry: a Next.js deck lab that simulates opening hands and shows mana curve and draw probabilities. It has no game simulation and overlaps only the `odds` module.
- Argentum (a Kotlin engine with a built-in search AI) appeared in search results and was not reviewed.

---

## 5. Online play platforms

| | Moxgate | Endstep (endstep.cc) |
| --- | --- | --- |
| Engine | Forge runs the match in its Rules Enforced mode **[vendor]** | Forge runs headless on their server **[vendor]** |
| AI seats | Forge's AI. A "Beta AI" neural network exists for solo games against one AI opponent with a Commander, PDH or Duel Commander deck | Forge's AI can take any seat, in a duel or a pod of three or four |
| Learned pilot | Small neural network trained on thousands of games; picks spells, abilities and mulligans; Forge's AI does combat and targeting; rated by Moxgate as about as strong as the regular AI for now | None mentioned |
| Game records | A player can download their own game record; opponents' hidden cards appear as "a card" | Replays, history and export not mentioned on the About page |
| Data use | "Help train the Moxgate AI" is on by default and records Rules Enforced games; can be turned off | Not described on the About page; privacy policy not read |
| API | A "Developer API" link exists in the menu; documentation not found | None mentioned |

Implications:

1. Forge is the de facto shared engine of the community platforms. A deck that works in the simulator behaves the same on those sites, and the reverse.
2. Bulk logs of other players' games are not available from either site.
3. Moxgate's result is a benchmark for learned pilots: thousands of human games produced parity with Forge's heuristics in one-on-one play, not an improvement. Four-player pods would need more.

---

## 6. Small local models

- Fine-tuning small open models on Apple silicon is practical with MLX LM and LoRA. One guide puts 4-bit LoRA on a 7B model within 16 GB of unified memory. **[third-party]**
- One write-up from November 2026 measured a 4B model at 37 tokens per second on an M4. **[third-party]**
- Two model types are possible:
  - A small policy network, as in manabot. Millisecond inference, fits bulk simulation, needs a training pipeline and an engine that exposes actions.
  - A fine-tuned small language model. Easy to train, too slow for bulk simulation (section 3).
- Training data is the constraint, not hardware:
  - Forge self-play teaches a model to play like Forge.
  - Labels from a larger model on sampled states are a possible teacher signal.
  - 17Lands publishes anonymised game and replay datasets, but only for Arena Limited. **[third-party]**
  - No public Commander play dataset was found. This was not searched thoroughly.

---

## 7. Licence and policy constraints

- Forge is GPL-3. A harness that links Forge is fine for personal use and needs a GPL-compatible licence if distributed.
- Wizards of the Coast's Fan Content Policy requires fan content to be free to access and to carry an "unofficial" notice. This matters only if the tool is ever shared.
- DeckCheck's API terms are covered in the main plan.

---

## 8. Revisit triggers

Re-open the engine decision if any of these becomes true:

1. DeepScry supports four seats and publishes card coverage and a headless runner. Its claimed speed would cut a multi-hour run to seconds, and an MCTS pilot could beat Forge's heuristics.
2. gorge's successor (gaussian) reaches rules parity. A Go engine with deterministic event logs would remove the JVM, the harness and the GPL linkage.
3. A GraalVM native build of Forge is shown to run headless simulation.
4. Moxgate publishes Developer API documentation that includes game data.

---

## 9. Not verified

- That Forge reproduces a game exactly under a fixed seed — both across fresh processes and across positions in a looping JVM (game #1 vs game #50), and across machines. Read from source only. This is the first test in the main plan.
- Seconds per game, memory growth over 50–100 games, and safe worker count per 35W mini PC (4–5 vs 6 workers) without triggering `Game.AI_TIMEOUT`. Third-party figures only.
- Exact `EventBus` event fields and `Game` state snapshot hooks needed to populate all Layer 2 columns (`mana available`, `mana spent`, `how drawn`, `times targeted by opponents`).
- XMage: seed option, batch AI-vs-AI command.
- DeepScry: multiplayer, coverage, licence, source visibility.
- The exact `PlayerControllerAi` methods for mulligan and play-or-pass decisions (and how tightly spell selection is coupled to targeting).
- The successor to gorge.
- Moxgate's Developer API.

---

## 10. Sources

- Forge source: https://github.com/Card-Forge/forge (master at 27f78f5, tag `forge-2.0.16`)
- Forge AI and simulation docs: https://github.com/Card-Forge/forge/wiki/ai
- XMage AI players (third-party doc mirror): https://mintlify.wiki/magefree/mage/development/ai-players
- mage-bench: https://mage-bench.pages.dev/about
- Commander Bench: https://commander-bench.pages.dev/about
- gorge: https://pkg.go.dev/github.com/adams-shaun/gorge
- phase.rs (fork page read): https://github.com/lgray/phase
- Ironsmith: https://github.com/Chiplis/ironsmith/wiki
- manabot and managym: https://pypi.org/project/manabot/
- Manabrew repository: https://github.com/witchesofthehill/manabrew
- Manabrew docs: https://docs.manabrew.app/
- DeepScry: https://deepscry.net/
- DeepScry bug tracker, issue 167: https://github.com/DeepScryAI/DeepScry_bugs/issues/167
- Moxgate FAQ: https://www.moxgate.com/faq/
- Endstep About: https://endstep.cc/about
- MLX fine-tuning guide: https://levelup.gitconnected.com/fine-tuning-llms-locally-using-mlx-lm-a-comprehensive-guide-6049fd3014bb
- 17Lands public data walkthrough: https://joelnitta-home.pages.dev/posts/2023-12-31_17lands-intro
- Wizards of the Coast Fan Content Policy: https://company.wizards.com/en/legal/fancontentpolicy
- MagicBracketSimulator by TytaniumDev on GitHub (commit 5348e2c, 2026-12-11), for the startup and memory figures
