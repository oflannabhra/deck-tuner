# `goldfish.json` schema (schema_version 1)

Output of `deck-tuner goldfish run`: one or two deck variants played solo
over the same seeds (or the same Forge deals), aggregated per variant,
with paired differences when there are two. It describes; it never
decides. Win rate and place come only from Forge games and `stats`.

Optionally, `--records FILE.jsonl` writes one line per variant per game
(the per-game record below), for comparisons outside the tool.

Files are UTF-8 JSON indented with two spaces and a trailing newline.
Output is deterministic: the same inputs and flags (any `-j`) give
byte-identical files.

## Play rules

These are the rules the numbers mean. Flags change the parameters, not
the rules.

- **Seeds.** `mix(parts...)` as in `docs/jobs-jsonl.md`. Game `i`
  (0-based) of a run with `--seed S` draws everything from
  `rand.New(rand.NewPCG(uint64(mix(S, "goldfish", i)), 0))`. The first
  draw picks the seat, `1 + IntN(4)`; seat 1 is on the play. Then the
  deck's slots, ascending, are shuffled with `Shuffle`; the first element
  is the top card. Later shuffles use the same stream. Two variants on
  the same seed get the same slot order.
- **Deals** (`--deals EVENTS... --deck-name NAME`). Each `game_start`
  gives the library order (slot numbers, top first) and `first_seat` for
  the seat whose `deck` is NAME; the deck is on the play when that seat
  went first. The stream for later shuffles is seeded from
  `mix(seed, "goldfish-deal")`. A repeated `(seed, deck_sha256)` deal
  plays once.
- **Mulligan** (`keep-2-5`, the default). Keep a hand with 2 to 5 cards
  that can be played as a land. The first mulligan is free (draw 7, keep
  7). Each later one draws 7 and puts one more card on the bottom
  (London): lands while more than 3 remain, otherwise the highest mana
  value spells. A 5-card hand is always kept. `never` keeps any 7.
- **Turn** (own turns 1 to `turns`). Untap; upkeep (`each_turn` effects);
  draw (skipped on own turn 1 on the play); **snapshot**; land drop; cast;
  end-of-turn activations with leftover mana; discard to 7 unless a
  `no_max_hand` permanent is out (lands first while more than one land is
  in hand, then the highest mana value).
- **Land drop.** For each land in hand (each face of a land//land card,
  the land face of a spell//land card), the simulator plays out the cast
  step and picks the land that casts the most mana value this turn; ties
  go to a land that enters tapped, then to one that adds a colour not yet
  available, then to a land that is not a spell//land card, then to the
  lowest slot. Fetches are cracked at once. A spell//land card is played
  as a land only when no other land is in hand.
- **Cast.** Repeatedly cast what is payable, in this order: mana sources
  and ramp (most net mana first, then lowest cost); the commander (or
  commanders) from the command zone; cards with a `draw` effect; other
  spells, highest mana value first. If casting sources first would leave
  a castable commander uncast this turn, the commander goes first. X is
  0. Hybrid pips are paid by either half, Phyrexian pips with life (free),
  `{S}` as generic. Payment is an exact matching of coloured pips to
  available mana, using the narrowest sources first.
- **Assumptions** for text about opponents are listed in `assumptions`.

## Top level

```json
{
  "schema_version": 1,
  "run": {"games": 10000, "seed": 1, "turns": 10, "mulligan": "keep-2-5",
          "draw_model": true, "sources": true, "deals": null},
  "card_data": {"bulk_type": "oracle_cards", "updated_at": "2026-12-12T22:02:43.775+00:00"},
  "assumptions": ["three opponents", "..."],
  "variants": [ { } ],
  "paired": null
}
```

| Field | Meaning |
| --- | --- |
| `run` | The flags. `deals` is `null` or `{"files": [...], "deck_name": "...", "deals": N}`; with deals, `games` and `seed` are the deal count and `0`. |
| `card_data` | From the bulk file's `index.json`. |
| `assumptions` | Fixed play assumptions, plus one line per card with `assume: true`. |
| `variants` | One or two Variant objects, in argument order. |
| `paired` | `null` for one variant; otherwise a Paired object (B minus A). |

## Variant

| Field | Meaning |
| --- | --- |
| `deck` | `deck.json` path as given. |
| `name`, `deck_sha256` | Deck name and SHA-256 of the `deck.json` bytes. |
| `overrides` | Overrides file used, or `null`. |
| `models` | Per card (commanders first, then slots): `{"slot", "name", "kind", "from", "detail"}`. `kind`: `land`, `source`, `ramp`, `draw`, `plain` (a card can be both `ramp` and `draw`; `kind` names the first that applies). `from`: `inferred`, `override`, `plain`. |
| `gaps` | Strings, as `goldfish cards` prints them. |
| `games` | Games played. |
| `on_play_share` | Share of games on the play. |
| `mulligan_rate` | Share of games with at least one mulligan. |
| `turns` | Array of Turn objects, own turns 1 to `turns`. |
| `land_drops_hit_through` | Map `"2"`..`"6"` to the share of games with a land played on every own turn up to that one. |
| `commander` | `{"cast_by": {"4": p, "5": p, "6": p}, "never": p, "median": t, "q1": t, "q3": t}`. Quartiles over games that cast it; `never` is the share with no cast by the last turn. |
| `mana_use_t6` | `{"forge": spent / mana_main1, "post_drop": spent / mana}`, summed over own turns 1 to 6 across games. `forge` matches `results.sqlite`'s `deck_health.mana_use_t6`. |
| `flood_rate` | Share of games with a land discarded by own turn 6, or 2+ lands in hand at the end of own turn 6. |

### Turn

| Field | Meaning |
| --- | --- |
| `turn` | Own turn. |
| `lands_main1`, `mana_main1` | Lands, and mana available, at the start of main phase 1 before the land drop (as `results.sqlite` `turns.lands` and `turns.mana`). |
| `lands`, `mana` | After the land drop, before casting. |
| `spent` | Mana spent this turn (spells and activations). |
| `hand_end` | Cards in hand after the discard. |
| Each of the above | `{"mean": x, "q1": x, "median": x, "q3": x}`. |
| `missed_drop` | Share of games with no land played this turn. |
| `colour_screw` | Share of games where, after casting, a spell in hand cost no more than the unspent mana but could not be paid for colour reasons. |

## Paired

Present with two variants, which must have the same commanders. Pairs are
game `i` of each variant (same seed or deal).

```json
{"games": 10000, "slots_differing": 2,
 "numeric": {"lands_main1_t5": {"mean_diff": 0.21, "ci95": [0.19, 0.23]}, "...": {}},
 "binary": {"commander_by_5": {"a_only": 120, "b_only": 340, "diff": 0.022, "ci95": [0.0178, 0.0262]}, "...": {}}}
```

| Metric | Kind | Per game |
| --- | --- | --- |
| `lands_main1_t3`, `_t5`, `_t7` | numeric | lands at main phase 1 |
| `mana_t5` | numeric | mana after the land drop on own turn 5 |
| `spent_through_t6` | numeric | mana spent on own turns 1 to 6 |
| `commander_turn` | numeric | first cast, `turns + 1` when never cast |
| `missed_drops_through_t4` | numeric | own turns 1 to 4 with no land played |
| `commander_by_5` | binary | commander cast by own turn 5 |
| `missed_drop_by_t4` | binary | any missed drop in own turns 1 to 4 |
| `colour_screw_by_t5` | binary | any colour screw in own turns 1 to 5 |
| `flood` | binary | as `flood_rate` |

Numeric: `mean_diff` is the mean of B minus A, `ci95` is that mean ±1.96
standard errors. Binary: `a_only` and `b_only` count games where only A
or only B has it, `diff` is `(b_only - a_only) / games`, and `ci95` is
the paired difference-of-proportions 95% interval `diff ± 1.96 * se`
where `se = sqrt(a_only + b_only - (b_only - a_only)^2 / games) / games`.

## Per-game record (`--records`)

```json
{"variant": 0, "game": 41, "seed": 1, "on_play": false, "mulligans": 0,
 "commander_turn": 5, "flood": false,
 "turns": [{"turn": 1, "lands_main1": 0, "mana_main1": 0, "lands": 1, "mana": 1, "spent": 1,
            "hand_end": 6, "missed_drop": false, "colour_screw": false, "land_discards": 0}]}
```

`commander_turn` is `null` when never cast. With `--deals`, `seed` and
`job_id` name the deal.
