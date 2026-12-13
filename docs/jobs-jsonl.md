# `jobs.jsonl` schema (schema_version 1)

One line per game for `sim` to play. Phase 4's `plan` writes these files;
phase 3 tests write them by hand. Nothing here names an engine: another
`sim` backend reads the same lines.

Files are UTF-8, one JSON object per line, no blank lines. Unknown fields
are ignored so later phases can add fields without breaking older readers.

```json
{"schema_version":1,"job_id":"phase3-aa-a-0042","experiment":"phase3-aa","arm":"A","seed":42,
 "seats":[{"deck":"decks/json/the-council-of-four.deck.json"},{"deck":"decks/json/animar-soul-of-elements.deck.json"},
          {"deck":"decks/json/pantlaza-sun-favored.deck.json"},{"deck":"decks/json/extus-oriq-overlord.deck.json"}],
 "turn_limit_rounds":30,"clock_sec":600,"ai_timeout_sec":300}
```

| Field | Required | Type | Default | Meaning |
| --- | --- | --- | --- | --- |
| `schema_version` | yes | integer | | Must be `1`. |
| `job_id` | yes | string | | Unique within an experiment. `sim` uses it to resume: a job whose id is already in the results file is skipped. Letters, digits, `.`, `_`, `-`. |
| `experiment` | no | string | `""` | Free label, copied to the result line. |
| `arm` | no | string | `""` | Free label (`A`, `B`, `control`), copied to the result line. |
| `seed` | yes | integer (int64) | | The game seed. Same seed, same seats, same decks: same game. |
| `pod` | no | string | `""` | Written by `plan`: the experiment's pod id. `sim` ignores it. |
| `test_seat` | no | integer | `0` | Written by `plan`: the seat holding the deck under test, `1` to `4`. `sim` ignores it. |
| `seats` | yes | array of 4 objects | | Seat 1 to 4 in order. Seat order is turn order; the first player comes from the seed. |
| `seats[].deck` | yes | string | | Path to a `deck.json` (schema 1), relative to the working directory or `sim --deck-dir`. |
| `seats[].ai_profile` | no | string | `""` | Engine AI profile name; `""` is the engine default. |
| `turn_limit_rounds` | no | integer | `30` | Deterministic cap: the game ends as a draw (`end_reason: turn_cap`) when a turn would start past `4 x turn_limit_rounds` game turns. |
| `clock_sec` | no | integer | `600` | Wall-clock safety net per game. A game it stops is censored. |
| `ai_timeout_sec` | no | integer | `300` | Wall-clock deadline for one AI decision. Phase 1: 5 s breaks repeatability, 300 s does not. |
| `pilot` | no | string | `"forge"` | Who plays every seat. Schema 1 accepts only `forge` (the engine's own AI). |
| `placements` | no | array | | Reserved for forced placement (phase 5). `sim` schema 1 rejects a job that sets it. |

## Determinism

The game seed drives everything through three derived values. `mix(parts...)`
is SHA-256 over the parts joined with `/` as UTF-8 text (integers in
decimal), read as a big-endian signed 64-bit integer from the first 8 bytes.

| Use | Value |
| --- | --- |
| Engine RNG at game start (before the engine shuffles and picks the first player) | `seed` |
| Seat `s`'s library order (seat 1 to 4) | `java.util.Collections.shuffle(slots, new java.util.Random(mix(seed, "library", s)))` over that deck's slot numbers in ascending order; the first element is the top card |
| Engine RNG after libraries are pinned, before opening hands | `mix(seed, "post-setup")` |

Pinning puts each card in the library position its slot draws, so a swap
that keeps the slot (`deck --base`) leaves every other card where it was.
Copies of one card (basic lands) are interchangeable.
