# STATE

## What exists

- **Design only.** No code, no Forge install.
- **Decklists** in `decks/`, raw Moxfield text exports, one file per deck.
  Test deck: `the-council-of-four.txt` (Azorius, The Council of Four).
  Gauntlet opponents: `animar-soul-of-elements.txt` (Temur),
  `pantlaza-sun-favored.txt` (Naya dinosaurs), `giada-font-of-hope.txt`
  (mono-white angels), `extus-oriq-overlord.txt` (Mardu aristocrats).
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
- 2026-12-12 Design docs live in `docs/`, not `plans/`, so per-phase plans
  can follow the plans/ lifecycle.

## Quirks

- Unverified at runtime (nothing was executed during design): that the same
  seed reproduces the same game, and seconds per game. Phase 1 measures both.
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
