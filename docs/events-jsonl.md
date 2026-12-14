# Event records and the result line (schema_version 1)

`sim` writes two files per run:

- **events**: one JSON object per line, a game's records written together
  from its `game_start` to its `game_end` (a game is buffered and written
  only when it ends, so a killed run never leaves half a game; a run killed
  between writing a game's events and its result line replays that job, so
  its events can appear twice: readers keep the last copy). Plain, or
  gzipped when the file name ends `.gz`. Phase 4 shards these as
  `events/<exp>/<shard>.jsonl.gz`.
- **results**: one JSON line per game (below), including the SHA-256 of
  that game's event lines.

Nothing in either file names engine classes, engine zone or phase names,
or log wording. Wall-clock values appear only in the result line, so the
event lines of a game are a function of the job alone: same job, same
bytes. Keys are written in the order this document lists them, with no
spaces.

## Card refs

Events name cards by ref, never by an engine id (engine ids drift between
games in one process).

| Ref | Card |
| --- | --- |
| `"<seat>.<slot>"`, e.g. `"1.17"` | The card in `deck.json` slot 17 of seat 1's deck |
| `"<seat>.c1"`, `"<seat>.c2"` | Seat's commander (`c2` for a partner or background), in `deck.json` order |
| `"t<n>"` | A token, numbered 1, 2, ... in order of first appearance in the game |
| `"x<n>"` | Any other card not from a deck list (conjured, a copy of a card, a card from outside the game), numbered the same way |

A card keeps its ref for the whole game, through every zone. Names for
`<seat>.<slot>` refs come from the `deck.json` that `game_start` names
(`deck` and `deck_sha256`); commander names are in `game_start`. Every `t`
or `x` ref is introduced, with its name, by a `token` or `card` record
before any other record uses it.

Seats are 1 to 4. A target or defender that is a player is written as the
seat number (an integer); a card target as a ref (a string).

## Common fields

Every record except `game_start` and `game_end` has:

| Key | Meaning |
| --- | --- |
| `k` | Record kind (sections below). |
| `t` | Game turn number: 1 is the first player's first turn, 2 the next player's, and so on (one per player-turn). 0 during setup and mulligans. |
| `ph` | Phase or step when the record happened: `setup`, `untap`, `upkeep`, `draw`, `main1`, `combat`, `attack`, `block`, `first_strike`, `damage`, `combat_end`, `main2`, `end`, `cleanup`. |

## Records

### `game_start`

```json
{"k":"game_start","schema_version":1,"job_id":"phase3-aa-a-0042","seed":42,"turn_limit_rounds":30,
 "engine":{"name":"forge","version":"2.0.16-SNAPSHOT-11.11","build":"2026-11-11 01:23:23","java":"17.0.21.1"},
 "first_seat":3,
 "seats":[{"seat":1,"deck":"the-council-of-four","deck_sha256":"…","commanders":["The Council of Four"],
           "library":[17,4,88,"…"]}, "…"]}
```

`library` is the pinned order, top first, as slot numbers. `deck_sha256` is
the SHA-256 of the `deck.json` file bytes. Opening hands, mulligans and
setup shuffles are not written as records; `opening` gives the result.

### `opening`

At the start of turn 1, after mulligans: each seat's kept hand.
`{"k":"opening","t":1,"ph":"untap","hands":[["1.4","1.17"],[…],[…],[…]],"mulligans":[0,1,0,0]}`.
Hands are sorted refs.

### `turn`

`{"k":"turn","t":5,"ph":"untap","seat":1,"own":2}`: seat 1 begins its 2nd turn.

### `snap`

At the start of each player's first main phase, the active player's state:

```json
{"k":"snap","t":5,"ph":"main1","seat":1,"lands":3,"mana":4,"hand":["1.4","1.60"],"lib":89,
 "creatures":2,"power":5,"cmdr_castable":true,"life":[40,38,40,31]}
```

`mana` is the engine's estimate of mana the player could produce now.
`cmdr_castable`: a commander is in the command zone and `mana` is at least
its mana value plus commander tax. `life` lists every seat; a seat that has
lost shows `null`.

### `draw`

`{"k":"draw","t":5,"ph":"draw","seat":1,"c":"1.60"}`. A card drawn (the
engine counted it as a draw). `by`, when present, is the ref of the card
whose spell or ability was resolving; it is omitted for the draw step's
draw and anything else no resolving card caused. Every `by` key in this
schema follows that rule.

### `zone`

`{"k":"zone","t":7,"ph":"main1","c":"2.33","from":"battlefield","to":"graveyard","by":"1.12"}`.
Any other move between `library`, `hand`, `battlefield`, `graveyard`,
`exile`, `command` (and `other` for anything else). Not written: moves to
or from the stack (`cast` and `resolve` cover them), draws (`draw`), land
plays (`land`), token creation (`token`) and setup. A token leaving the
battlefield is written. `by` as in `draw`: absent for turn-based and
state-based moves (cleanup discard, a creature dying to damage) and for
costs paid outside a resolving spell.

### `card`

`{"k":"card","t":7,"ph":"main1","c":"x2","seat":3,"name":"Lightning Bolt"}`:
introduces an `x` ref (a card not from a deck list: a copy, a conjured
card) or a `t` ref first seen anywhere but its creation. `seat` is the
owner.

### `shuffle`

`{"k":"shuffle","t":3,"ph":"main1","seat":2,"by":"2.40"}`: a seat's library
was shuffled (after setup; the pinned order replaces the setup shuffle).

### `land`

`{"k":"land","t":3,"ph":"main1","seat":1,"c":"1.33"}`: a land played.

### `cast`

```json
{"k":"cast","t":5,"ph":"main1","seat":1,"c":"1.17","from":"hand","mv":3,"paid":3,"targets":[2,"3.c1"]}
```

A spell put on the stack. `from`: `hand`, `command`, `exile`, `graveyard`,
`library`, `other`. `mv`: mana value on the stack. `x`: the chosen X
(omitted when the spell has none). `paid`: total mana spent. `free`
(written only when `true`): cast without paying its mana
cost: cast by an effect (cascade, discover, "you may cast ... without
paying") with no mana spent. `copy` (written only when `true`): a copy of
a spell (`c` is then an `x` ref). `targets` is omitted when there are none.
When a target is another seat's commander, the record adds
`"cmdr_owner_hand":[refs]`, that seat's hand at that moment.

### `activate`

`{"k":"activate","t":6,"ph":"main1","seat":1,"c":"1.40","paid":2,"targets":[]}`:
a non-mana activated ability put on the stack. Same `targets` and
`cmdr_owner_hand` rules.

### `trigger`

`{"k":"trigger","t":6,"ph":"main1","seat":3,"c":"3.c1"}`: a commander's
triggered ability put on the stack. Other cards' triggers are not written
(they were 13% of a game's bytes); what they do shows as `by` on the
`draw`, `token`, `zone` and `life` records they cause.

### `countered` and `fizzled`

A spell resolves unless one of these follows its `cast`.
`{"k":"countered","t":5,"ph":"main1","c":"1.17"}`: removed from the stack
without resolving. `{"k":"fizzled","t":5,"ph":"main1","c":"1.17"}`: it
resolved with no legal target left and did nothing.

### `attack` and `block`

`{"k":"attack","t":9,"ph":"attack","seat":1,"attackers":[["1.17",2],["1.c1","3.40"]]}`:
each pair is attacker and what it attacks (a seat, or a planeswalker or
battle ref). `{"k":"block","t":9,"ph":"block","blocks":[["2.8","1.17"]]}`:
each pair is blocker and the attacker it blocks.

### `damage`

`{"k":"damage","t":9,"ph":"damage","src":"1.c1","to":2,"n":6,"combat":true}`:
damage dealt to a player. Commander damage is combat damage whose `src` is
a commander ref.

### `life`

`{"k":"life","t":9,"ph":"main1","seat":2,"from":38,"to":36,"by":"4.17"}`:
a life total changed. Not written when the `damage` record just before it
explains the change (same seat, life down by its `n`); every other change
is written: life gained, life lost without damage (drain), damage that
changed life by a different amount. `by` as in `draw`.

### `token`

`{"k":"token","t":8,"ph":"main1","seat":3,"c":"t4","name":"Treasure","types":"Artifact — Treasure","by":"3.51"}`.
`seat` is the controller; `types` is the token's type line.

### `counter`

`{"k":"counter","t":4,"ph":"main1","c":"2.c1","type":"p1p1","from":1,"to":2}`.
Types are lowercase with no punctuation (`p1p1`, `m1m1`, `loyalty`,
`charge`, ...). Counters on players are not written.

### `sacrifice`

`{"k":"sacrifice","t":10,"ph":"main1","seat":4,"c":"t7","cost":true}`. `cost`
is `true` when no spell or ability was resolving at the time (a cost being
paid), `false` during a resolution (an effect, including "you may
sacrifice ... if you do" costs inside an effect). The card's zone move is
written too.

### `lose`

`{"k":"lose","t":14,"ph":"damage","seat":2,"reason":"life"}`. Reasons: `life`,
`commander_damage`, `poison`, `draw_empty`, `conceded`, `other_won`,
`effect`, `other`.

### `game_end`

```json
{"k":"game_end","t":31,"end_reason":"win","winner":3,"places":[3,1,4,2],"rounds":8}
```

`end_reason`: `win`, `draw` (the rules ended it in a draw), `turn_cap`,
`stopped` (the run stopped it: wall clock or an error; the result line says
which). `winner` is a seat or `null`. `places` lists seats from first to
last: the winner, then the others in reverse order of elimination; seats
still alive at a draw, cap or stop share the top places in seat order.
`rounds` is `ceil(t / 4)`.

## The result line

```json
{"schema_version":1,"job_id":"phase3-aa-a-0042","experiment":"phase3-aa","arm":"A","seed":42,
 "status":"ok","end_reason":"win","winner":3,"places":[3,1,4,2],"turns":31,
 "censored":false,"censor_reason":null,"wall_ms":41234,"jvm_game_index":1,
 "events_sha256":"…","events_bytes":18342,"events_count":512,
 "engine":{"name":"forge","version":"…","build":"…","java":"…"}}
```

| Key | Meaning |
| --- | --- |
| `status` | `ok`, or `error` (the game threw; `error` holds the message, events are still written up to `game_end` with `end_reason: stopped`). |
| `winner` | `null` when censored or not a win. Never taken from a stopped game. |
| `censored` | `true` when the wall clock stopped the game (`censor_reason: clock`), any AI decision came within 10% of its deadline (`ai_deadline`; the engine can swallow an expiry silently, so near-misses count), or the game errored (`error`). |
| `jvm_game_index` | 1 for the first game the process played, 2 for the next, ... (for cross-position checks). |
| `events_sha256` | SHA-256 over the game's event lines after `game_start` (which names the job), exactly as written, each with its trailing `\n`, uncompressed. Two jobs with the same seed, seats and decks have the same hash; the A-versus-A and cross-position checks compare these. |
| `end_ms`, `host` | Bookkeeping for the workers' status report: when the line was written (Unix ms) and `sim --host` (omitted without it). Neither is hashed or compared; readers may ignore them. |
| `events_bytes`, `events_count` | Uncompressed size and line count of the game's records. Budget: 100 KB per game uncompressed, 15 KB gzipped (Ben, 2026-12-13; phase 3 measured 58-75 KB, about 9 KB gzipped). |

## Comparing two games

`deck-tuner events diff A B` pairs the games of two event files by `seed`
(each seed at most once per file). For a pair it compares `game_start` on
`seed`, `first_seat` and each seat's `library` only (the decks differ in an
A-versus-B pair), then every later line byte for byte. It reports the first
differing line, and with `--slot <seat>.<n>` the first line in either game
that mentions that ref, and the first `zone` record that moves one of that
seat's cards out of its library (a tutor, fetch, mill or cascade: the
player or engine saw more of the library than the top). An A-versus-B pair
passes when its first difference comes at or after the earlier of those
two lines; a pair in which neither line occurs must be identical after
`game_start`.

## Event names in the game plans

How the names in `decks/gameplans/*.yaml` (`rate:` and `also:`) and the
rubric's Tier 2 list map to records. `reduce` (phase 4) does the
derivations.

| Name | Records |
| --- | --- |
| `draw` | `draw` |
| `draw_from_commander` | `draw` with `by` a commander ref |
| `cast_free` | `cast` with `free: true` |
| `cast_from_exile` | `cast` with `from: exile` |
| `mana_paid` | `cast.paid` |
| `combat_damage_dealt` | `damage` with `combat: true`, to an opponent |
| `drain_dealt` | life lost by opponents not from combat: non-combat `damage` records plus `life` records with `to < from`; source from `src` / `by` |
| `life_gained` | `life` with `to > from` |
| `discard_at_cleanup` | `zone` `hand` to `graveyard` with `ph: cleanup` |
| `graveyard_to_hand_or_battlefield` | `zone` from `graveyard` to `hand` or `battlefield` |
| `sacrifice`, `sacrifice_artifact` | `sacrifice`; card type from `deck.json` or the `token` record's `types` |
| `token_created_by_commander` | `token` with `by` a commander ref |
| `token_created_treasure` | `token` whose `types` has the subtype Treasure (the engine names the token `Treasure Token`) |
| `treasures_on_battlefield` | `token` Treasures less their `zone` records leaving the battlefield |
| `discover` | Not a record. Approximated by `trigger` from Pantlaza (a commander; its only trigger is discover) followed by a `free` `cast`; exact counts need a keyword hook, not in schema 1 |
| counter placed (rubric) | `counter` |
| combat damage with trample excess (rubric) | Not in schema 1: damage to a player is written, the split over blockers is not |
| opponent targets the commander, protection in hand (rubric) | `cast`/`activate` with `cmdr_owner_hand`; roles from `deck.json` |
