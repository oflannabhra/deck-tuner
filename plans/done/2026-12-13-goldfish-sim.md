# Goldfish simulator: `deck-tuner goldfish`

Task: `goldfish-sim` in `work.yaml`. A solo, opponent-free simulator for
mana-base and ramp questions: land count, ramp density, taplands, colour
sources, and (through a simple draw model) draw-versus-ramp trades. It
answers in seconds what would otherwise cost a night of Forge games, and
screens a package before it goes to `plan`. It is not a verdict: win
rate and place still come only from paired Forge games and `stats`.

Design of record: `docs/commander-deck-testing-plan.md` ("Engine choice":
"Custom goldfish simulator ... add later for mana-base questions only").
Why now: `docs/2026-12-12-rubric-and-role-balance-evaluation.md` step 3
("Land count and ramp density are pilot-free questions: the
`goldfish-sim` idea answers them in seconds"). Contracts it reads:
`docs/deck-json.md`, `docs/events-jsonl.md` (`game_start` for replaying
Forge's deals). It needs nothing from the homelab.

Exit (Ben, 2026-12-13):

1. With mana sources and draw switched off, lands by turn N match exact
   hypergeometric odds within sampling error.
2. On phase 3's own deals, Council's lands at own turns 3, 5 and 7 and its
   commander turn come out near phase 3's Forge numbers, and every gap is
   explained.
3. A 36-land versus 38-land Council comparison runs on paired seeds and
   reports paired differences.

Results go to `docs/YYYY-MM-DD-goldfish-results.md` (dated by the day of
the run).

## Decisions taken for this task

- **Go, in the existing binary**: `deck-tuner goldfish`, package
  `internal/goldfish`. Stdlib only (`math/rand/v2`, `crypto/sha256`); the
  YAML dependency is already in `go.mod`. No Java, no Forge, no jobs, no
  workers. It runs on the Mac.
- **Card model: inferred from Scryfall, plus an overrides file** (Ben,
  2026-12-13). Lands, mana rocks and mana dorks are inferred from the
  Scryfall oracle bulk (`produced_mana`, `mana_cost`, `oracle_text`,
  `type_line`, per face). Ramp spells, odd sources and anything the
  inference gets wrong go in `decks/goldfish/<deck>.yaml` (new contract,
  schema 1). Every other card is a plain spell: it costs its mana cost and
  does nothing.
- **Card draw comes only from the overrides file** (Ben, 2026-12-13): `draw
  N` on cast or on entering, or `draw 1` each of your turns (Howling
  Mine style). No oracle-text inference for draw. The report lists every
  `draw`-tagged card with no draw entry, so the gaps are visible.
- **`deck.json` does not change.** Goldfish reads the bulk file itself
  through `internal/cards`, which gains fields (below). `deck` output must
  stay byte-identical.
- **Play defaults** (Ben, 2026-12-13): each game's seed decides the seat,
  so the deck is on the play in 1 game in 4 (seat 1 of 4) and on the draw
  otherwise. Keep 7 with 2 to 5 lands (a modal DFC with a land back face
  counts as a land). The first mulligan is free (draw 7, keep 7), later
  ones are London (draw 7, bottom one card per mulligan after the
  first). Always keep at 5 cards. Turns 1 to 10. All of these are flags.
- **Opponent-dependent text has fixed assumptions**, written into the
  report's `assumptions` list:
  - Three opponents.
  - "Two or more opponents" conditions are true (crowd lands).
  - Exotic Orchard and Fellwar Stone make any colour in the deck's colour
    identity.
  - "If an opponent controls more lands than you" is false, unless the
    override sets `assume: true`.
  - Nothing is removed, countered or attacked.
- **Seeds**: `mix(parts...)` is the one in `docs/jobs-jsonl.md` (SHA-256
  over the parts joined with `/`, the first 8 bytes read as a signed
  big-endian int64).
  - Game `i` of a run with `--seed S` uses
    `rand.New(rand.NewPCG(uint64(mix(S, "goldfish", i)), 0))` for
    everything in that game.
  - The seat is `1 + r.IntN(4)`. Then the 99 (or 98) slots, in ascending
    order, are shuffled with `r.Shuffle`.
  - Later shuffles (fetches, tutors) use the same stream.
  - This does not reproduce Java's shuffle and does not need to. Two
    variants on the same seed get the same slot order, so lists built with
    `deck --base` differ only in the swapped slots: the comparison is
    paired.
- **Turn snapshots match Forge's `turns` table.** `lands_main1` and
  `mana_main1` are taken at the start of main phase 1, before the land
  drop, as `docs/results-sqlite.md` defines them. The post-drop values sit
  beside them. Without that, exit check 2 would compare different things.
- **A deal mode for exit check 2**: `--deals EVENTS... --deck-name NAME`
  takes each `game_start`'s pinned `library` and `first_seat` for the
  seat whose `deck` is NAME, instead of random seeds. Repeated
  `(seed, deck_sha256)` deals play once.
- **The policy is greedy and fixed, so it is the same for both arms.**
  Each own turn runs in this order:
  1. Untap.
  2. Upkeep: draw effects.
  3. Draw step, skipped on own turn 1 when on the play.
  4. Snapshot.
  5. Land drop. Pick the land that makes a spell castable this turn,
     preferring untapped lands and needed colours. Otherwise play a
     tapped land first. Crack fetches at once.
  6. Cast, in this order: mana sources by net mana gained, the commander
     (or commanders) as soon as affordable, draw cards, then other spells
     from the highest mana value down while mana lasts.
  7. Discard to 7 at end of turn unless a no-maximum-hand-size card is on
     the battlefield (the game plan's `no_max_hand` group does not matter
     here; only an override `no_max_hand: true` does).

  A modal DFC spell//land is played as a land when there is no other land
  in hand, otherwise held as a spell. Coloured payment is a small
  exhaustive matching over the sources (at most about 20).
- **The report describes; it does not decide.** Paired differences come
  with intervals. No pass/fail verdict, in line with "the verdict is
  computed in code" belonging to `stats`.

## Packages and commands

```
internal/cards       + ManaCost, OracleText, ProducedMana on Card and each face
internal/goldfish    model.go     (card -> mana profile, inference + overrides)
                     overrides.go (decks/goldfish/<deck>.yaml schema 1)
                     game.go      (one game: state, mulligan, turn loop, payment)
                     run.go       (seeds or deals, workers, aggregation)
                     report.go    (goldfish.json schema 1, text table)
cmd/deck-tuner       goldfish cards DECK.json            (model table + gaps)
                     goldfish run [flags] DECK.json [DECK_B.json]
docs/goldfish-overrides.md, docs/goldfish-json.md
decks/goldfish/<deck>.yaml   (one per pod deck; Giada and Prosper optional)
```

`goldfish run` flags: `--games N` (default 10000), `--seed S` (default 1),
`--turns T` (10), `--mulligan keep-2-5|never`, `--draw-model on|off`,
`--sources on|off` (off makes every non-land card a plain spell, for exit
check 1), `--overrides-dir` (default `decks/goldfish`), `--bulk` (default
`cards.DefaultBulkPath()`), `--deals EVENTS... --deck-name NAME`, `--out
goldfish.json` (default: text table only), `-j` workers (default
GOMAXPROCS; results must not depend on it).

## Steps

### 1. Card data fields

Add `ManaCost`, `OracleText`, `ProducedMana []string` to the raw and public
card structs in `internal/cards/cards.go`, top level and per face
(`card_faces[].mana_cost`, `.oracle_text`; `produced_mana` is top level
only in Scryfall's data). Nothing in `deck` reads them.

Verify: `go test ./...` passes; `make preflight` then
`git status decks/` shows no change to any `deck.json` or `.dck`; a new
test in `internal/cards` checks Sol Ring, Hallowed Fountain and Glasspool
Mimic // Glasspool Shore fields from a fixture line.

### 2. Contracts

Write `docs/goldfish-overrides.md` and `docs/goldfish-json.md`, both schema
1, before any engine code.

The overrides file is keyed by card name as in `deck.json`. Each entry
holds one or more of:

- `land: {produces, amount, enters, types, bounce}`. `enters` is one of
  `untapped`, `tapped`, `untapped_if_types: [Plains, Island]`,
  `untapped_if_lands_at_most: 2`, `untapped_if_lands_at_least: 2`.
- `source: {produces, amount, cost, sick, sacrifice}`: a rock or dork.
  `cost` is the activation's generic mana (a Signet's `{1}`). `sick`:
  summoning sickness. `sacrifice`: one use.
- `fetch: [{find: basic | types: [...] | land, to: battlefield |
  battlefield_tapped | hand, count}]`, on cast, on entering, or on an
  `activate: {cost, sacrifice}`.
- `untap_lands: N`, `treasures: N`.
- `draw: {on_cast: N} | {on_enter: N} | {each_turn: N}`.
- `no_max_hand: true`.
- `assume: true`, for an opponent-conditional effect taken as true.
- `none: "<reason>"`, an explicit plain spell, which silences the gap
  warning.

`produces` is a list of `W U B R G C` or `any` (any colour in the
identity).

The report (`goldfish.json`) holds:

- Header fields: schema, run parameters, card data date, `assumptions`,
  `models` (per variant: slot, name, model kind, source `inferred` /
  `override` / `plain`), `gaps`.
- Per variant: `games`, `mulligan_rate`, `on_play_share`.
- Per turn 1..T: mean and quartiles of `lands_main1`, `lands`,
  `mana_main1`, `mana`, `spent`, and `hand_end`; the rate of a missed land
  drop; and the rate of colour screw (a spell in hand affordable by total
  mana but not by colours, and nothing else castable).
- `land_drops_hit_through` for turns 2 to 6, and commander first-cast turn
  (median, quartiles, P(by 4/5/6), P(never by T)).
- `mana_use_t6`, both Forge's definition (spent over `mana_main1`) and
  spent over post-drop mana.
- Flood: the share of games with a land discarded, or 2+ lands in hand at
  the end of own turn 6.
- With two variants, `paired` holds, per numeric metric, the mean of the
  per-game differences with a 95% interval (normal approximation; game
  counts are large). Per binary metric it holds the discordant counts
  `b`, `c` and their difference.

Verify: both docs have a worked example that the step 6 tests load as a
fixture.

### 3. Inference

`internal/goldfish/model.go` maps a `deck.json` card plus its bulk record
to a profile. Families, each with a test on the real bulk record (copy
the six decks' land and mana cards from the bulk file into
`internal/goldfish/testdata/cards.jsonl`, about 150 lines, so tests stay
offline):

- **Basics and typed lands**: colours from `produced_mana`; basic land
  types from the type line (triomes, shocks and typed duals count for
  check lands and fetches).
- **Enters tapped** from the oracle text:
  - Unconditional: tapped.
  - "unless you control a Plains or an Island" (check lands): checked
    against the lands on the battlefield.
  - "two or fewer other lands" (fast lands).
  - "two or more other lands" (slow lands).
  - "two or more opponents" (crowd lands): untapped.
  - "you may pay 2 life" (shocks): untapped.
  - Any other "enters tapped unless" goes in as tapped, with a gap
    warning.
- **Fetches**: "search ... for a basic land card" (Evolving Wilds style,
  tapped) and "a Plains or Island card" (Flooded Strand style, untapped;
  finds typed non-basics too).
- **Bounce lands**: "return a land you control to its owner's hand", with
  two mana.
- **Pathways and other land//land MDFCs**: choose the face when played.
- **Spell//land MDFCs**: the back face is the land, read the same way.
- **Any-colour lands** (Command Tower, Exotic Orchard, Path of Ancestry,
  Plaza of Heroes and the like): `any`.
- **Colourless utility lands**: `C`. Their abilities are ignored.
- **Rocks**: a non-land artifact with "{T}: Add". Amount and colours come
  from the text: `{C}{C}` is 2, "one mana of any color" is `any`. A cost
  before `{T}` makes a Signet-style filter.
- **Dorks**: the same, on a creature, with `sick: true`.

Anything tagged `ramp`, `land` or `utility_land` that matches no family
becomes a gap.

`deck-tuner goldfish cards DECK.json` prints slot, name, kind, details and
source, then the gaps: unmodelled `ramp`/`land`, `draw`-tagged cards
without a draw entry, and "enters tapped unless" conditions it could not
read.

Verify: `go test ./internal/goldfish/...`; every land in the six decks gets
a land profile; run `goldfish cards` on all six and read the tables. Spot
checks: Azorius Chancery bounce W+U tapped, Glacial Fortress check land,
Deserted Beach slow land, Spectator Seating untapped, Sol Ring +2 C,
Azorius Signet filter, Llanowar Elves sick G.

### 4. Override files

Write `decks/goldfish/{the-council-of-four,animar-soul-of-elements,
pantlaza-sun-favored,extus-oriq-overlord}.yaml` from `goldfish cards`
gaps and the game plans' `ramp`, `group_draw`, `card_draw` (and similar)
groups. Known entries:

- Council: Navigation Orb, Archaeomancer's Map, Gleaming Splendor, Howling
  Mine and Kami of the Crescent Moon (each turn), Words of Wisdom,
  Thought Vessel / Decanter / Reliquary Tower (`no_max_hand`), Gond Gate
  and Citadel Gate if inference misses them.
- Pantlaza: Cultivate, Kodama's Reach, Farseek, Nature's Lore, Rampant
  Growth, Three Visits, Thunderherd Migration.
- Animar: Cultivate, Peregrine Drake, Solemn Simulacrum, Rishkar.
- Extus: Treasure makers if they matter.

Giada and Prosper are optional (not in the pod).

Verify: `goldfish cards` on the four pod decks shows no unmodelled `ramp`
or `land` gap. Every remaining `draw`-tagged gap has either a `draw`
entry or `none:` with a reason. List the `none:` reasons in the results
doc for Ben to read.

### 5. One game

`internal/goldfish/game.go` implements the turn loop, mulligan and payment
from "Decisions" for one game from a slot order and seat, returning a
per-game record (mulligans, on the play, per turn the snapshot fields,
missed drop, colour screw, spent, hand at end, discards, commander turn).

Verify: unit tests on hand-made `deck.json` fixtures (in
`internal/goldfish/testdata/`):

- An all-basics deck with vanilla 2-drops plays a land every turn while it
  has one.
- Sol Ring on turn 1 gives `mana` 4 on turn 2 (two lands plus 2).
- A Signet needs 1 to activate and nets 1.
- A check land enters tapped with no Plains or Island in play and untapped
  with one.
- A bounce land returns a tapped land if one is out.
- A tapland is played before an untapped land when no spell needs the
  mana.
- A fetch finds a needed colour.
- The commander is cast on the first turn its cost is payable in colours.
- `draw: {each_turn: 1}` adds a card each upkeep after it lands.
- The discard to 7 is skipped with `no_max_hand`.
- Same input, same record.

### 6. Runs, report, CLI

`run.go`: seeds or deals, a worker pool keyed by game index (records
written in index order, so `-j` does not change output), aggregation into
the report, text table. With two variants:

- Refuse different commanders.
- Warn when more than 10 slots differ or slots were reassigned, as `plan`
  does.
- Pair by game index.

Verify:

- **Known answer (exit 1)**: 37 basics plus 62 vanilla spells,
  `--sources off --draw-model off --mulligan never`, 200,000 games. For
  N = 1 to 7, P(lands in hand + battlefield at own turn N >= k) for k = 2
  to 5 is within 4 standard errors of exact hypergeometric odds. Compute
  the exact values in the test (not hard-coded), separately on the play
  and on the draw.
- **Paired sanity**: two variants that differ in one slot give identical
  per-game records in every game where that slot was not seen by turn T.
- **Determinism**: output is identical with `-j 1` and `-j 8`.
- **Speed**: 100,000 Council games in under 30 s on the Mac (the idea's
  "thousands a second"); record the actual figure.
- **Schema**: `goldfish.json` matches the doc's example fields.

### 7. Exit run

1. Exit 1 is the step 6 known-answer test. Also run it through the CLI on
   the fixture and paste the table into the results doc.
2. Exit 2:
   - Regenerate phase 3's database with `tools/phase4/exit.sh` (offline;
     it writes `build/phase4-exit/results.sqlite`).
   - Read Council's per-game numbers: `turns.lands` and `mana` at own
     turns 3/5/7, `game_seats.cmdr_first_cast_own_turn` and `mulligans`
     for the deck `the-council-of-four`.
   - Run `goldfish run --deals ~/.local/share/deck-tuner/runs/phase3-2026-12-13/*.events.jsonl
     --deck-name the-council-of-four decks/json/the-council-of-four.deck.json`
     using phase 3's Council `deck.json` (`git show
     ef57c6f:decks/json/the-council-of-four.deck.json`, so slots match).
   - Compare per deal and in aggregate.
   - "Near" means medians within 1 land and 1 turn. Explain every gap by
     cause: Forge's mulligans and keeps, Forge spending mana on other
     spells before the commander, fetch shuffles after which the deals
     part, draw the model lacks (the Council's own triggers, conditional
     draw), and ramp Forge never casts (the audit's never-cast list).
   - Then a 100,000-game seeded run for the deck's full numbers.
3. Exit 3:
   - Build two variants in `build/goldfish-variants/` (not committed)
     with `deck-tuner deck --base decks/json/the-council-of-four.deck.json`
     from edited copies of `decks/the-council-of-four.txt`. The 36-land
     copy replaces one Island with Counterspell (a plain spell for the
     model). The 38-land copy replaces Oblation with an Island.
   - Run `goldfish run --games 100000` on the pair.
   - Report the paired differences in lands and mana at turn 5, commander
     turn, missed drops through turn 4, colour screw and flood.
4. Write `docs/YYYY-MM-DD-goldfish-results.md` with the three checks, the
   speed figure, and the `none:` list from step 4.

## After this task

- STATE.md "What exists" gains `goldfish` (commands, contracts, override
  files, speed), and "Decisions" gains the card-model and draw decisions
  above.
- Follow-ups go in `work.yaml` as ideas, not built here. Candidates:
  - A goldfish screen step in `plan`'s package workflow.
  - `odds` (phase 6) sharing the exact hypergeometric code from the step 6
    test.
  - The Council draw-versus-ramp screen from the rubric doc, as its own
    run.
