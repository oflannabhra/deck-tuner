# deck-tuner

Commander deck testing: Forge plays seeded four-player pods AI against AI,
and swaps are judged on paired win rate.

State: `STATE.md` (facts), `work.yaml` (tasks; status lives only here),
`plans/` (how-to per task). The session brief is injected at start.

Design (plan of record): `docs/commander-deck-testing-plan.md`. Forge seams
and the implementer's decisions: `docs/engine-and-pilot-findings.md`. Each
build phase gets its own dated plan in `plans/` before it starts.

## Conventions

- Modules are separate commands joined only by files; each file format
  carries a schema version. Any module must run alone on hand-made input.
- Java only in `sim` and `preflight`. No Forge types, class names, or log
  wording in any other module.
- Other modules in Go (stdlib-first, as in longbox) unless a phase plan
  says otherwise. Python tooling, if any, is uv.
- Tests run offline against fixtures. Card data comes from Scryfall bulk
  files, never per-card API calls in a loop.
- Pin the Forge build and Java version for the life of an experiment.
- The verdict is computed in code; `narrate` explains it and never decides.
