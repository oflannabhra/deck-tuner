# Goldfish screen in `plan`

Task: `goldfish-in-plan` in `work.yaml`. Before `plan` writes a package
run, it plays the baseline test deck and the package deck solo on the
same shuffles (the `goldfish` library, in process) and says whether the
package moves anything goldfish can see. A package that swaps mana or
draw cards and moves nothing is refused unless Ben forces it; real games
show things goldfish cannot, so forcing is always one flag away.

Why: `docs/commander-deck-testing-plan.md` "Fast measures" ("A ramp
package that does not move mana by turn 5 is not worth the night") and
`docs/2026-12-12-rubric-and-role-balance-evaluation.md` ("How rubric
items speed up testing"). Goldfish itself: `docs/goldfish-json.md`,
`internal/goldfish`, facts in `STATE.md`. `plan` itself:
`docs/experiment-yaml.md`, `internal/plan/plan.go`, `runPlan` in
`cmd/deck-tuner/main.go`.

Exit: on Council, three package decks built with `deck --base` against a
small `plan` baseline give the three outcomes below, `--force` writes the
refused one's jobs, and the jobs files are byte-identical to the same
`plan` run with `goldfish_screen: off`.

## Decisions taken for this task (Ben, 2026-12-13)

- **Inside `plan`.** Package mode runs the screen itself through
  `internal/goldfish` and writes `goldfish.json` beside the jobs file.
  Baseline mode never screens. The screen never changes a job.
- **Visible.** A package is visible to goldfish when any slot that
  differs between the baseline and package decks holds, in either deck, a
  card whose goldfish kind is `land`, `source`, `ramp` or `draw`
  (`Profile.Kind()`). Otherwise it is outside goldfish's view.
- **Moves.** A paired metric moves when its 95% interval lies wholly
  beyond its floor (lower bound >= floor, or upper bound <= -floor). The
  floors are fixed in code, sized against the 36-vs-38 result (about 1.75
  points of commander-by-5 per land, `docs/2026-12-13-goldfish-results.md`):

  | Metric | Floor |
  | --- | --- |
  | `lands_main1_t3`, `_t5`, `_t7` | 0.05 lands |
  | `mana_t5` | 0.05 mana |
  | `spent_through_t6` | 0.25 mana |
  | `commander_turn` | 0.05 turns |
  | `missed_drops_through_t4` | 0.02 drops |
  | `commander_by_5`, `missed_drop_by_t4`, `colour_screw_by_t5`, `flood` | 0.01 (1 point) |

- **Outcomes.** `moves` (visible or not, at least one metric moves):
  jobs written, moved metrics printed. `moves nothing` (visible, no
  metric moves): refused, exit 1, unless `--force` or `goldfish_screen:
  warn`, which write the jobs and print a warning. `outside goldfish's
  view` (not visible, nothing moves): jobs written, one line printed,
  never refused.
- **Override.** `plan --force` for one run. `goldfish_screen: refuse |
  warn | off` in a package experiment.yaml (default `refuse`) for a
  standing choice; `off` skips the screen entirely (no bulk file needed,
  no `goldfish.json`).
- **Run shape.** 20,000 seeded games, seed 1, goldfish's default play
  rules (`goldfish.DefaultConfig()`), workers `GOMAXPROCS`. Seeded, not
  Forge deals: the baseline's events may not be on this machine, and the
  screen must be deterministic from its inputs alone. About 0.6 s.
- **Not in this task.** `odds` reusing the hypergeometric code in
  `internal/goldfish/run_test.go` stays with phase 6 (noted on
  `narrate-suggest`).

## Steps

### 1. Binary intervals in `goldfish.json`

Files: `internal/goldfish/report.go`, `internal/goldfish/run_test.go` (or
a new `report_test.go`), `docs/goldfish-json.md`.

Add `ci95` to `BinaryDiff`: paired difference of proportions, `diff =
(b_only - a_only) / n`, `se = sqrt(a_only + b_only - (b_only -
a_only)^2 / n) / n`, interval `diff ± 1.96 se`, rounded as the numeric
ones (`r4`). Additive field: `schema_version` stays 1 (as the `defence`
tag change did). Text output prints the interval beside `diff`. Document
the formula in the Paired section.

Verify: a unit test on hand-picked counts (a_only 120, b_only 340, n
10,000) against the formula worked by hand; `go test ./internal/goldfish/`
passes; `goldfish run` on the 36-vs-38 variants differs from the old
output only by the new field.

### 2. The screen: `internal/plan/screen.go`

Files: `internal/plan/screen.go`, `internal/plan/screen_test.go`,
`internal/plan/testdata/` (two or three tiny `deck.json` files plus a
cards `.jsonl`, or reuse `internal/goldfish/testdata/cards.jsonl`).

```go
type ScreenOutcome string // "moves", "moves nothing", "outside goldfish's view"

type ScreenResult struct {
    Outcome      ScreenOutcome
    Visible      []string // "slot 12: Island -> Counterspell (land -> plain)"
    Moved        []string // "commander_by_5 +0.018 [+0.015, +0.021]"
    Report       *goldfish.Report
}

func Screen(base, pkg *goldfish.Deck, games int, seed int64) (*ScreenResult, error)
```

Visible slots come from comparing `base.Cards` and `pkg.Cards` by slot
(name differs, or slot only in one). Floors are one table in this file,
keyed by the paired metric names in `docs/goldfish-json.md`; a paired
metric missing from the table is an error in a test, so a metric added
to goldfish later cannot slip past the screen unnoticed. No Forge names,
no Forge types.

Verify: tests with fixture decks give each outcome: a land swapped for a
plain spell (moves); a source swapped for an identical source (moves
nothing, `Visible` names the slot); a plain spell swapped for a plain
spell of the same cost (outside goldfish's view); floor edges (an
interval touching the floor does not move). Determinism: two calls give
identical results.

### 3. `goldfish_screen` in experiment.yaml

Files: `internal/experiment/experiment.go`, `experiment_test.go`,
`docs/experiment-yaml.md`.

Package-only field `goldfish_screen`: `refuse` (default), `warn`, `off`;
anything else, or the field in baseline mode, is an error (the existing
pattern for `canary_every`). Document it in the Fields table and a new
"Goldfish screen" subsection under "Package mode" carrying the visible
rule, the floors table, the three outcomes and `--force`.

Verify: `go test ./internal/experiment/` covers default, each value, a
bad value, and the field in baseline mode.

### 4. Wire it into `plan`

Files: `cmd/deck-tuner/main.go` (`runPlan`, `printPlanSummary`, usage
line), `cmd/deck-tuner/main_test.go`.

New flags on `plan`: `--bulk` and `--overrides-dir` (same defaults as
`goldfish`, via `addGoldfishInputs`), `--force`, `--goldfish-out PATH`.
In package mode with the screen on, after `plan.Package` succeeds and
before any jobs are written: load both decks with `goldfish.LoadDeck`,
run `plan.Screen`, write `goldfish.json` to `--goldfish-out`, else
`<jobs path without .jsonl>.goldfish.json`, else (jobs to stdout) skip
the file. A missing bulk file is an error naming `deck-tuner bulk fetch`
and `goldfish_screen: off`. `moves nothing` under `refuse` without
`--force`: print the screen and `refused: ... (rerun with --force, or set
goldfish_screen: warn)` on stderr, write neither file, exit 1. The
summary gains a `goldfish:` block: outcome, visible slots, moved metrics
(or the closest misses when nothing moved), and the `goldfish.json` path.

Verify: CLI tests with the fixture bulk
(`internal/cards/testdata/oracle-cards-fixture.jsonl.gz`) and hand-made
experiment files: refusal exits 1 and leaves no jobs file; `--force` and
`warn` write jobs identical to `off`; `off` needs no bulk; baseline mode
ignores `--force` and never screens. `go test ./...` and `go vet ./...`
pass.

### 5. Exit run

Files: `tools/goldfish/screen-exit.sh`, results in
`docs/YYYY-MM-DD-goldfish-screen-results.md` (dated by the day of the
run). Output under `build/goldfish-screen-exit/` (not in git).

The script builds the binary; plans a 16-game Council baseline (one pod,
the phase 3 pod); builds three package decks with `deck --base
decks/json/the-council-of-four.deck.json`:

- **moves**: Bennie Bracks, Zoologist becomes an Island (the 38-land
  variant of the goldfish exit run);
- **moves nothing**: Arcane Signet becomes Fellwar Stone (both a
  two-mana rock for either colour under goldfish's assumptions);
- **outside goldfish's view**: Path to Exile becomes Condemn;

then runs `plan` on each with the default (`refuse`), the refused one
again with `--force`, and each with `goldfish_screen: off`, and diffs
the jobs files.

Verify: the three outcomes come out as named; the refused run exits 1
and writes nothing; every written jobs file equals its `off` twin
byte for byte; the results doc quotes each screen block and the wall
time of the screen.
