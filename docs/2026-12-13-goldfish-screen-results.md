# Goldfish screen in `plan`: exit results (2026-12-13)

Task `goldfish-in-plan`. In package mode, `plan` now plays the baseline
test deck and the package deck solo on the same 20,000 seeded shuffles
before writing jobs. It refuses a package that changes a land, source,
ramp or draw slot but moves no goldfish metric beyond its floor. Rules,
floors and overrides: `docs/experiment-yaml.md` ("Goldfish screen").
Binary paired metrics in `goldfish.json` now carry a `ci95`
(`docs/goldfish-json.md`, "Paired"). Reproduce with
`tools/goldfish/screen-exit.sh`, which writes to
`build/goldfish-screen-exit/` and runs offline.

All exit checks pass.

## Setup

- Baseline: `plan` on a 16-game Council baseline, one pod (Animar,
  Pantlaza, Extus: the phase 3 pod), seeds 1 to 16.
- Three package decks were built with `deck --base
  decks/json/the-council-of-four.deck.json`. The swapped card takes the
  old card's place in a copy of the game plan, so every other card keeps
  its roles. Each changes one slot.
- `plan` ran on each package with the default (`refuse`), then with
  `goldfish_screen: off`. The refused package also ran with `--force` and
  with `goldfish_screen: warn`.

## Outcomes

| Package | Swap | Outcome | Exit |
| --- | --- | --- | --- |
| moves | slot 8: Bennie Bracks, Zoologist → Island | `moves` | 0 |
| nothing | slot 2: Arcane Signet → Fellwar Stone | `moves nothing`, refused | 1 |
| outside | slot 64: Path to Exile → Condemn | `outside goldfish's view` | 0 |

The `moves` screen block (the same swap as the 38-land variant in
`docs/2026-12-13-goldfish-results.md`):

```
goldfish: moves (20000 games, seed 1)
  visible:
    slot 8: Bennie Bracks, Zoologist -> Island (plain -> land)
  moved:
    commander_by_5 +0.018 [+0.015, +0.020]
    commander_turn -0.060 [-0.067, -0.053]
    flood +0.018 [+0.015, +0.020]
    lands_main1_t7 +0.061 [+0.056, +0.066]
    missed_drop_by_t4 -0.017 [-0.019, -0.015]
    missed_drops_through_t4 -0.024 [-0.027, -0.021]
```

`lands_main1_t3`, `lands_main1_t5`, `mana_t5` (+0.049 [+0.044, +0.054])
and `spent_through_t6` also differ from zero, but not past their floors.
One land is worth 1.76 points of commander-by-5 here, the same as the
100,000-game 36-versus-38 run (3.52 points for two lands).

The refused run (stderr; no jobs file and no `goldfish.json` written):

```
goldfish: moves nothing (20000 games, seed 1)
  visible:
    slot 2: Arcane Signet -> Fellwar Stone (source -> source)
  moved: none
  closest misses:
    colour_screw_by_t5 +0.000 [+0.000, +0.000] (floor 0.01)
    commander_by_5 +0.000 [+0.000, +0.000] (floor 0.01)
    commander_turn +0.000 [+0.000, +0.000] (floor 0.05)
refused: package changes mana/draw slots but moves no goldfish metric (rerun with --force, or set goldfish_screen: warn)
```

Goldfish models the two rocks the same way (a two-mana rock for either
colour), so every game plays identically and every difference is exactly
zero. Phase 3 played this same swap in Forge (`docs/2026-12-13-phase-3-results.md`).
`--force` writes the jobs, prints `warning: goldfish screen: ... (--force)`
and the same block, and writes `goldfish.json`.

The outside package prints one line:
`goldfish: outside goldfish's view (report: .../default.jobs.goldfish.json)`.

## Jobs unchanged

Every jobs file written with the screen on is byte-identical to its
`goldfish_screen: off` twin: `moves` and `outside` under the default,
and `nothing` under both `--force` and `warn`.

## Time

`plan` takes about 1.8 s with the screen on and 15 ms with it off. Of
that, about 1.2 s is loading the Scryfall bulk file (`goldfish cards`
alone takes the same time) and about 0.6 s is the 20,000 paired games,
as planned.

## Interval field

Rerunning the 100,000-game 36-versus-38 comparison with the new binary
gives the same `goldfish.json` as before, plus `ci95` on the four binary
metrics. For example, `commander_by_5` +0.0352 [+0.0338, +0.0367].
