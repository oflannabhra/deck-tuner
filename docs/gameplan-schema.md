# Game-plan schema (schema_version 1)

Each deck may have a hand-written game plan at `decks/gameplans/<deck>.yaml`.
It describes the deck's strategy, deck-specific card groups, role mappings,
measurable milestones, win routes, weaknesses, and known pilot limits. It
contains nothing engine-specific.

## Top-level fields

| Field | Required | Type | Description |
| --- | --- | --- | --- |
| `schema_version` | yes | integer | Must be `1`. |
| `deck` | yes | string | Deck slug matching the decklist filename stem (for example `the-council-of-four`). |
| `commander` | yes | string or list of strings | Commander card name (or two names for partner / background pairs). Each name must resolve against the deck's command zone. |
| `faces` | no | map of string to string | Optional aliases for a multi-face commander (for example `front:` and `back:`). Values must resolve against the command zone. |
| `summary` | yes | string | Plain-text summary of how the deck plays and wins. |
| `variants` | no | string | Optional note on alternate commander builds. |
| `groups` | yes | map of string to list of strings | Deck-specific named card groups (for example `early_defence`, `big_dinos`). Every card name must resolve against the deck (canonical name, `A/B` form, or any face name). |
| `roles` | no | map of string to list of strings | Maps group names (keys of `groups`) to one or more tags from the fixed role vocabulary below. Groups omitted from `roles` stay deck-specific and emit a validation warning. |
| `milestones` | yes | non-empty list of objects | Three to eight measurable checkpoints for the deck's plan. |
| `win_routes` | no | object (`intended`, `fallback`) | Intended and fallback win-route labels. |
| `weaknesses` | no | list of `{id, signal}` | Known weaknesses and the signals that measure them. |
| `pilot_limits` | no | object (`flagged`, `flagged_random`, `never_cast`, `note`) | Cards known to be unplayable or rarely cast by the AI pilot. Every listed card name must resolve against the deck. |

## Fixed role vocabulary

Every tag in `roles:` must belong to this eleven-tag vocabulary:

- `land`
- `ramp`
- `draw`
- `removal`
- `wipe`
- `counter`
- `protection` (protects your own commander or board: counterspells kept for it, hexproof, indestructible, blink)
- `defence` (keeps opponents from attacking you profitably: pillowfort, attack taxes, fogs, creatures kept back to block; added 2026-12-13)
- `threat`
- `engine`
- `utility_land`

`deck` applies all tags from `roles:` for every group containing a card, and
additionally infers `land` automatically from Scryfall's `type_line` (front
face `Land`, or either face `Land` for modal double-faced cards). A land in a
group mapped to `utility_land` carries both `land` (from `type_line`) and
`utility_land` (from `gameplan`).

## Milestones

Each item in `milestones:` has:

| Field | Required | Type | Description |
| --- | --- | --- | --- |
| `id` | yes | string | Unique milestone identifier within the file. |
| `what` | yes | string | Human-readable description of the milestone. |
| `check` | yes | mapping | Ordered mapping whose **first key** is the check kind (see below). |
| `opportunity` | no | string | Description of the deck-side opportunity condition. |
| `also` | no | mapping | Optional companion metric/event check; its first key is collected as an event name. |

### Check kinds

Schema 1 fixes the nine check kinds used by the deck game plans:

| Kind | Meaning | Target validation |
| --- | --- | --- |
| `cast` | First cast of a card, face, or group (with optional `by_turn`, `when`, `with`). | Value (string or list) must resolve to `commander`, a `faces` key, a group name, or a card/face in the deck. |
| `on_battlefield` | Presence of cards of a group, card, or attribute filter (`{type: ...}`) by `by_turn`, with optional `count`. | If scalar or list, validated like `cast`; if mapping (attribute filter), accepted as-is. |
| `together` | Cards from two or more targets on the battlefield simultaneously (with optional `by_turn`). | Value must be a list of at least two items (each a string or nested OR-list), validated like `cast`. |
| `survives` | Target remains on the battlefield for `rounds` rounds. | Validated like `cast`. |
| `rate` | Event count per `round` or `game` (with optional `while`, `from_turn`, `split_by`, `sources`, `cards`). | Value (string or list) is collected as event names. |
| `creatures_on_battlefield` | Creature count threshold by `by_turn`. | Structural only. |
| `counters_on_battlefield` | Counter type tracked by `by_turn`. | Structural only. |
| `recovery_rounds` | Rounds to rebuild after a board loss (`{loss_at_least, back_to}`). | Structural only. |
| `spells_cast_in_one_own_turn` | Minimum spells cast during a single own turn. | Structural only. |

Any `while:` or `while_not:` modifier inside `check:` or `also:` must resolve
to `commander`, a `faces` key, a group name, a milestone `id`, or a card/face
in the deck.

### Event names

Event names referenced by `rate:` and the primary key of `also:` (for example
`draw_from_commander`, `sacrifice_artifact`, `discard_at_cleanup`) are
collected and reported during validation in schema 1, not validated against a
closed list. The simulation event schema will close this vocabulary.

## Validation summary

- **Errors** (validation fails): wrong `schema_version`, missing required
  fields, duplicate milestone `id`, unknown check kind, unknown group in
  `roles:`, unknown role tag, empty `roles:` entry, unresolved card name in
  `groups:`, `commander:`, `faces:`, `milestones:`, or `pilot_limits:`.
- **Warnings** (validation passes): a group in `groups:` has no mapping in
  `roles:` (stays deck-specific), or a group is empty.
