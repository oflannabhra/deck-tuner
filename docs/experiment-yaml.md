# `experiment.yaml` schema (schema_version 1)

Input to `deck-tuner plan`, which expands an experiment definition into a
deterministic `jobs.jsonl` file for `sim`. Two modes are supported:
`baseline` (a fresh balanced run across pods and seats) and `package` (an
A-versus-B run paired against an existing baseline's `jobs.jsonl`, with
optional canary replays).

Paths in `experiment.yaml` are copied verbatim into the generated jobs
(relative to the working directory) and are never rewritten. Unknown
top-level keys are rejected to catch typos.

## Examples

Baseline:

```yaml
schema_version: 1
experiment: council-base
mode: baseline
arm: A
test_deck: decks/json/the-council-of-four.deck.json
pods:
  - id: p1
    opponents:
      - decks/json/animar-soul-of-elements.deck.json
      - decks/json/pantlaza-sun-favored.deck.json
      - decks/json/extus-oriq-overlord.deck.json
seeds:
  start: 1
  count: 5000
turn_limit_rounds: 30
clock_sec: 600
ai_timeout_sec: 300
```

Package:

```yaml
schema_version: 1
experiment: council-pkg-ramp
mode: package
arm: B
test_deck: decks/json/the-council-of-four-pkg-ramp.deck.json
baseline_jobs: runs/council-base/jobs.jsonl
canary_every: 20
```

## Fields

Identifiers (`experiment`, `arm`, `pods[].id`) allow ASCII letters, digits,
`.`, `_`, and `-`.

| Field | Mode | Required | Type | Default | Meaning |
| --- | --- | --- | --- | --- | --- |
| `schema_version` | both | yes | integer | | Must be `1`. |
| `experiment` | both | yes | string | | Experiment identifier, copied to generated jobs and used as the `job_id` prefix. |
| `mode` | both | yes | string | | `baseline` or `package`. |
| `arm` | both | package: yes; baseline: no | string | `A` (baseline) | Arm label. Required in `package` mode and must not be `A` (reserved for canaries). |
| `test_deck` | both | yes | string | | Path to the `deck.json` under test. |
| `pods` | baseline only | yes | array of objects | | Non-empty list of opponent pods. Error in `package` mode. |
| `pods[].id` | baseline only | yes | string | | Pod identifier, unique within `pods`. |
| `pods[].opponents` | baseline only | yes | array of 3 strings | | Paths to the three opponent `deck.json` files in seat-fill order. |
| `seeds` | baseline only | yes | object | | Seed range `{start, count}`. Error in `package` mode. |
| `seeds.start` | baseline only | yes | integer (int64) | | Seed for game `0` (any signed 64-bit integer). |
| `seeds.count` | baseline only | yes | integer | | Total number of games; must be positive and a multiple of `4 x len(pods)`. |
| `turn_limit_rounds` | baseline only | no | integer | omitted | Optional positive override written to each job; when omitted, `sim`'s default applies. Error in `package` mode. |
| `clock_sec` | baseline only | no | integer | omitted | Optional positive override written to each job; when omitted, `sim`'s default applies. Error in `package` mode. |
| `ai_timeout_sec` | baseline only | no | integer | omitted | Optional positive override written to each job; when omitted, `sim`'s default applies. Error in `package` mode. |
| `baseline_jobs` | package only | yes | string | | Path to the baseline `jobs.jsonl` to pair against. Error in `baseline` mode. |
| `canary_every` | package only | no | integer | `20` | Write a baseline canary job every `N` baseline jobs (starting at index `0`). `0` disables canaries; negative values are an error. Error in `baseline` mode. |

## Generation rules

Output is deterministic: identical inputs produce byte-identical
`jobs.jsonl`. `plan` always sets `pod` and `test_seat` on every job it
writes, and sets `job_id` to `<experiment>-<arm>-<index>` where `<index>`
is zero-padded to 6 digits (for example `council-base-A-000042`).

### Baseline mode

`plan` loads `test_deck` and every opponent deck with `deck.json` schema-1
validation before writing any jobs so bad paths fail early.

For game index `i` (`0 <= i < seeds.count`):

- `seed` = `seeds.start + i`
- stratum `s = i mod (4 x len(pods))`
- `pod` = `pods[s / 4].id` (pods in listed order)
- `test_seat` = `(s mod 4) + 1` (seat `1` to `4`)
- `seats`: `test_deck` sits in `test_seat`, and the pod's three opponents
  fill the remaining three seats in listed order
- `job_id` = `<experiment>-<arm>-<i, 6 digits>`
- `turn_limit_rounds`, `clock_sec`, and `ai_timeout_sec` are written only
  when set in `experiment.yaml`

Because `seeds.count` is a multiple of `4 x len(pods)`, every `(pod, test_seat)`
stratum receives the exact same number of games.

### Package mode

`plan` reads `baseline_jobs`. Every baseline job must include `pod` and
`test_seat` (otherwise `plan` rejects the file as not written by `plan`),
and all baseline jobs must agree on the deck path sitting in their
`test_seat`.

Before writing jobs, `plan` checks the opponent deck files exist and loads
both the baseline test deck and the package `test_deck`:

- **Commander check (error):** refuses the run if the ordered list of
  commander `oracle_id`s differs between the baseline and package decks.
- **Slot drift check (warning on stderr, exit 0):** warns if more than 10
  library slots hold a different `oracle_id` than the baseline deck's same
  slot.
- **Slot reassignment check (warning on stderr, exit 0):** warns if any
  `oracle_id` present in both decks keeps fewer identical slot positions
  than `min(count in baseline, count in package)`, indicating the package
  deck was likely not built with `deck --base` (names up to five cards).

Jobs are emitted in two contiguous blocks:

1. **Arm-B jobs** (one per baseline job in baseline order, with 0-based
   index `i`): same `seed`, `pod`, `test_seat`, opponent seats (both `deck`
   and `ai_profile`), and job defaults as baseline job `i`; `test_deck`
   replaces the deck in `test_seat`; `experiment` and `arm` come from the
   package file; `job_id` = `<experiment>-<arm>-<i, 6 digits>`.
2. **Canary jobs** (when `canary_every > 0`, in baseline order): every
   baseline job whose index `i` satisfies `i mod canary_every == 0` is
   written again with every field unchanged except `job_id` =
   `<baseline job_id>-canary` and `experiment` = the package experiment
   (`arm` remains the baseline's arm, normally `A`).
