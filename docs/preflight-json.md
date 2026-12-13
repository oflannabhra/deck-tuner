# preflight.json, schema 1

Written by `harness preflight`, one file per deck: `<name>.preflight.json`.
It answers "can the engine play this deck?" in engine-neutral terms. No
engine class names or card-script keys appear in it.

```json
{
  "schema_version": 1,
  "deck": "extus-oriq-overlord",
  "deck_json": "decks/json/extus-oriq-overlord.deck.json",
  "engine": {"name": "forge", "version": "2.0.16", "build": "2026-11-11 01:23:23", "java": "17.0.21.1"},
  "status": "problems",
  "cards_checked": 100,
  "unresolved": [],
  "ai_flagged_unplayable": [{"name": "Viscera Seer", "slots": [87]}],
  "ai_random_deck_excluded": [],
  "conformance": null,
  "dck": {"path": "decks/forge/extus-oriq-overlord.dck", "match": true, "missing": [], "extra": []}
}
```

| Field | Meaning |
| --- | --- |
| `status` | `fail`: a card did not resolve, or the `.dck` does not hold the same cards. `problems`: everything resolved, but the AI cannot play some cards or the Commander deck check complained. `pass`: neither. |
| `cards_checked` | Command zone plus library entries read from `deck.json`. |
| `unresolved` | Cards the engine has no card for: `name`, `slot` (0 for a commander), `tried` (the names looked up, in order). |
| `ai_flagged_unplayable` | Cards whose scripts mark them as ones the engine's AI does not know how to play (it keeps them out of AI-built decks). One entry per name, with every slot. A warning, not a verdict: the phase 1 audit saw some flagged cards cast or used anyway (Beast Within, Marauding Raptor, Tranquil Frillback, Phyrexian Tower's sacrifice ability). Judge a flagged card by simulation only once events show the AI using it. |
| `ai_random_deck_excluded` | Cards the engine keeps out of randomly generated decks. Informational; the AI may still play them. |
| `conformance` | The engine's Commander deck-check message (size, singleton, colour identity, banned cards), or `null`. Not run when any card is unresolved. |
| `dck` | Present when a `.dck` was compared: `match`, and cards `missing` from or `extra` in it (counts and names). `null` otherwise. |

The flag is a weak predictor both ways. The phase 1 audit found it covers
only some of the cards the AI never casts (7 of 15; Peregrine Drake and The
One Ring are unflagged), and some flagged cards do get cast
(`docs/2026-12-12-pilot-audit.md`). Cards drawn but never cast come from
phase 3 events and phase 5's report.
