# `deck.json` schema (schema_version 1)

`deck.json` is the normalised, engine-agnostic representation of a 100-card
Commander deck produced by `deck-tuner deck`. It holds Scryfall canonical card
names and IDs, stable library slot numbers for same-seed pairing, and card
group/role annotations from the deck's game plan.

Files are UTF-8 JSON indented with two spaces and a single trailing newline.
Output is deterministic: identical inputs produce byte-identical output.

## Top-level fields

```json
{
  "schema_version": 1,
  "name": "the-council-of-four",
  "source": {
    "path": "decks/the-council-of-four.txt",
    "sha256": "..."
  },
  "card_data": {
    "source": "scryfall",
    "bulk_type": "oracle_cards",
    "updated_at": "2026-12-12T22:02:43.775+00:00"
  },
  "gameplan": {
    "path": "decks/gameplans/the-council-of-four.yaml",
    "schema_version": 1
  },
  "commanders": [ ],
  "cards": [ ],
  "unresolved": []
}
```

| Field | Type | Description |
| --- | --- | --- |
| `schema_version` | integer | Always `1`. |
| `name` | string | Deck slug derived from the input decklist filename stem. |
| `source` | object | Source decklist path (`path`, slash-normalised) and lowercase hex SHA-256 (`sha256`) of the raw input file bytes. |
| `card_data` | object | Card dataset provenance: `source` (`"scryfall"`), `bulk_type` (`"oracle_cards"`), and `updated_at` (ISO-8601 timestamp from `index.json`, or `""` when absent). |
| `gameplan` | object or `null` | When a game plan was applied, `{"path": "...", "schema_version": 1}`; `null` when no game plan was attached. |
| `commanders` | array of `Card` | One or two cards in the command zone. Entries omit `slot`. |
| `cards` | array of `Card` | Library cards (99 for a single commander, 98 for a partner/background pair), ordered by ascending `slot` (`1..N`). Duplicate cards such as basic lands appear as one entry per physical copy. |
| `unresolved` | array of string | Card names from the decklist that failed to resolve against Scryfall data. Always `[]` in committed, valid `deck.json` files. |

## `Card` object

| Field | Type | Description |
| --- | --- | --- |
| `slot` | integer (optional) | 1-based physical slot in the library (`1..N`). Present on every entry in `cards`; omitted on entries in `commanders`. |
| `name` | string | Scryfall canonical card name (for example `"Extus, Oriq Overlord // Awaken the Blood Avatar"` or `"Funeral Room // Awakening Hall"`). |
| `scryfall_id` | string | Scryfall card printing UUID (`id`) from the oracle bulk record. |
| `oracle_id` | string | Scryfall oracle UUID (`oracle_id`). Used as card identity when matching surviving copies across `--base` runs and diffs. |
| `layout` | string | Scryfall layout (for example `"normal"`, `"modal_dfc"`, `"transform"`, `"adventure"`, `"split"`, `"flip"`, `"meld"`). |
| `faces` | array of string | Ordered face names. Multi-face cards list each face (for example `["Extus, Oriq Overlord", "Awaken the Blood Avatar"]`); single-face cards contain `[name]`. |
| `type_line` | string | Scryfall canonical `type_line`. |
| `mana_value` | number | Scryfall mana value (`cmc`). |
| `color_identity` | array of string | Scryfall colour identity letters (`"W"`, `"U"`, `"B"`, `"R"`, `"G"`), or `[]` when colourless. |
| `basic` | boolean | `true` when the front face has both `Basic` and `Land` in its supertypes/types. |
| `groups` | array of string | Sorted list of game-plan group names containing this card (`[]` if none or no game plan). |
| `roles` | array of string | Sorted list of unique role tags from the fixed eleven-tag vocabulary (`land`, `ramp`, `draw`, `removal`, `wipe`, `counter`, `protection`, `defence`, `threat`, `engine`, `utility_land`). |
| `role_source` | object | Maps each tag present in `roles` to its provenance: `"gameplan"` (from `roles:` in the game plan) or `"type_line"` (inferred `"land"` tag). |

## Slot assignment and `--base`

Without `--base`, library cards are expanded copy-by-copy in decklist order and
assigned slots `1` through `N` (where `N = 99` for one commander, `98` for two).

With `--base old.deck.json`:

1. Each surviving card is matched copy-by-copy against `old.deck.json` by
   `oracle_id` and keeps its original slot number (consuming surviving slots
   in ascending order when multiple copies exist, such as basic lands).
2. Newly added cards (in decklist order) take the freed slots in ascending
   slot order.
3. The resulting `cards` array is sorted by ascending `slot`.

This keeps unchanged cards in identical library positions across package swaps
for same-seed paired simulations.

## Role inference rules

- All role tags except `land` come from the game plan's `roles:` map
  (`role_source[tag] = "gameplan"`).
- `utility_land` is applied only when the card is a land.
- `land` is inferred automatically whenever a card's front face has type `Land`,
  or when a `modal_dfc` card has `Land` on any face
  (`role_source["land"] = "type_line"`, unless already tagged by the game plan).
