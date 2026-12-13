# Goldfish overrides (`decks/goldfish/<deck>.yaml`, schema_version 1)

Input to `deck-tuner goldfish`. The goldfish simulator infers each card's
mana behaviour from the Scryfall oracle bulk (lands, mana rocks, mana
dorks). This file adds what inference does not cover: ramp spells, draw,
odd sources, and corrections. One file per deck, named after the deck
(`deck.json`'s `name`); a deck without a file uses inference alone.

Unknown keys are rejected to catch typos. Card names must match a card in
the deck (`deck.json` `name`, the commander included); an unknown name is
an error.

## Example

```yaml
schema_version: 1
deck: the-council-of-four
cards:
  Navigation Orb:
    activate: {cost: 2, sacrifice: true,
               fetch: [{basic: true, to: battlefield_tapped}, {basic: true, to: hand}]}
  Archaeomancer's Map:
    on_cast: {fetch: [{basic: true, types: [Plains], count: 2, to: hand}]}
  Howling Mine:
    each_turn: {draw: 1}
  Words of Wisdom:
    on_cast: {draw: 2}
  Thought Vessel:
    no_max_hand: true
  Exotic Orchard:
    land: {produces: "{W/U}"}
  Mystic Remora:
    none: "draws only off opponents' noncreature spells"
```

## Card entry

Every key is optional. An entry is merged over the inferred profile: a
key given here replaces the inferred value for that key, and inferred
keys not named here stay. `none` replaces everything.

| Key | Type | Meaning |
| --- | --- | --- |
| `land` | Land | The card is (or its land face is) a land with this behaviour. Replaces the inferred land model. |
| `source` | Source | A non-land permanent that taps for mana (rock, dork). Replaces the inferred source. |
| `on_cast` | Effect | Happens when the spell resolves; for a permanent, its enters trigger. |
| `each_turn` | Effect | Happens in each of your upkeeps while the permanent is on the battlefield. |
| `activate` | Activation | A one-use or repeatable ability used with mana left over at the end of your turn. |
| `no_max_hand` | bool | While on the battlefield, you skip the discard to seven. |
| `extra_land_drops` | integer | While on the battlefield, you may play this many more lands each turn. |
| `assume` | bool | An opponent-conditional effect is taken as true (default false). The report lists every card with `assume: true`. |
| `none` | string | The card is a plain spell (it costs its mana cost and does nothing); the reason silences the gap warning. |
| `note` | string | Keeps the rest of the model but accepts its role gaps (a `ramp` card modelled only for draw, say); the reason silences them. |

### Mana strings

`produces` is written in mana symbols, one symbol per mana made by one
activation:

| Symbol | Mana |
| --- | --- |
| `{W}` `{U}` `{B}` `{R}` `{G}` `{C}` | one mana of that colour (or colourless) |
| `{W/U}`, `{C/W/U}` | one mana, any one of the listed |
| `{*}` | one mana of any colour in the deck's colour identity |

So Sol Ring is `"{C}{C}"`, a Signet `"{W}{U}"` (with `cost: 1`), a
Talisman `"{C/W/U}"`, Azorius Chancery `"{W}{U}"`, Command Tower `"{*}"`.

### Land

| Key | Type | Default | Meaning |
| --- | --- | --- | --- |
| `produces` | mana string | inferred | What one tap makes. |
| `enters` | string or map | `untapped` | `untapped`, `tapped`, or one condition map: `{untapped_if_types: [Plains, Island]}` (you control a land with one of these types), `{untapped_if_lands_at_most: 2}` (other lands you control), `{untapped_if_lands_at_least: 2}`, `{untapped_if_basic_lands_at_least: 2}`, `{untapped_if_reveal: [Mountain, Forest]}` (a land card with one of these types in hand), `{untapped_if_legendary_creature: true}` (a commander that is a creature is on the battlefield; other legends are not modelled). |
| `cost` | integer | 0 | Generic mana paid to tap it (Shadowblood Ridge's `{1}`), as a Source's `cost`. |
| `types` | list | inferred | Basic land types the land has (for check lands and fetches). |
| `bounce` | bool | false | On entering, return a land you control to hand (the simulator returns a tapped land if one is out, else the lowest-value land). |
| `fetch` | list of Fetch | none | On entering, sacrifice it and search (fetch lands, Evolving Wilds). |

### Source

| Key | Type | Default | Meaning |
| --- | --- | --- | --- |
| `produces` | mana string | required | What one activation makes. |
| `cost` | integer | 0 | Generic mana paid to activate (a Signet's `{1}`). Mana made by the source itself cannot pay it. |
| `sick` | bool | false | Summoning sick: usable from your next turn (creatures). |
| `sacrifice` | bool | false | One use (Treasure-like). |
| `enters_tapped` | bool | false | Not usable the turn it enters. |

### Effect

| Key | Type | Meaning |
| --- | --- | --- |
| `fetch` | list of Fetch | Search your library; the library is shuffled afterwards. |
| `draw` | integer | Draw this many cards. |
| `untap_lands` | integer | Untap up to this many of your lands. |
| `treasures` | integer | Create this many one-use `{*}` sources. |

### Fetch

| Key | Type | Default | Meaning |
| --- | --- | --- | --- |
| `basic` | bool | false | Only basic lands. |
| `types` | list | any | Only lands with at least one of these basic land types (`Plains`, `Island`, `Swamp`, `Mountain`, `Forest`). With `basic: false` and no `types`, any land. |
| `count` | integer | 1 | Up to this many cards. |
| `to` | string | required | `battlefield`, `battlefield_tapped` or `hand`. |

The simulator picks the land that adds a colour you lack, then a land
that makes more colours, then the lowest slot.

### Activation

| Key | Type | Default | Meaning |
| --- | --- | --- | --- |
| `cost` | integer | 0 | Generic mana. |
| `sacrifice` | bool | false | One use. |
| Effect keys | | | `fetch`, `draw`, `untap_lands`, `treasures`, as in Effect. |

## What inference covers

`deck-tuner goldfish cards DECK.json` prints each card's profile and
whether it came from inference, an override, or neither (a plain spell),
then the gaps: `ramp`, `land` or `utility_land` cards with no model,
`draw`-tagged cards with no draw effect, and "enters tapped unless"
conditions it could not read (taken as tapped).

Inferred families, from oracle text, type line and `produced_mana` (per
face for double-faced cards):

- Lands: colours from the `{T}: Add` abilities (falling back to
  `produced_mana`); basic land types from the type line; enters tapped
  (unconditional, check lands, fast lands, slow lands, tango lands
  ("two or more basic lands"), reveal lands, crowd lands as untapped,
  "you may pay N life" as untapped, "unless you control a legendary
  creature"); fetches ("search your library for a basic land card" or
  "a Plains or Island card"); bounce lands; land//land double-faced cards
  (the face is chosen when played); spell//land double-faced cards (the
  back face); "any color in your commander's color identity" and Exotic
  Orchard as `{*}`.
- Rocks: non-land, non-creature permanents with a `{T}: Add` ability,
  with a generic cost before `{T}` read as `cost` (Signets).
- Mana abilities are read from lines that start with a cost and
  `: Add`. Abilities whose cost has anything but `{T}`, generic mana and
  "Pay N life" (a sacrifice, a coloured cost) are skipped, as are
  abilities whose mana is restricted ("Spend this mana only ..."). A
  conditional ability ("Activate only if ...", a Verge's second colour)
  counts as always available. "One mana of the chosen color" and "any
  color that a land (or Gate) ... could produce" read as `{*}`. Several
  one-mana abilities on one card are merged into one choice
  (a Talisman is `{C/W/U}`).
- Dorks: creatures with a `{T}: Add` ability, `sick: true`.

Everything else is a plain spell unless this file says otherwise.
