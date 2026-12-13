# Phase 2 exit: preflight results

Run: `make preflight` on 2026-12-12. Forge 2.0.16 (build 2026-11-11
01:23:23), Java 17.0.21.1, Scryfall `oracle_cards` updated
2026-12-12T22:02:43Z. Every list in `decks/` went through `deck-tuner deck`
(`decks/json/*.deck.json`, `decks/forge/*.dck`), then `harness preflight`
(`decks/preflight/*.preflight.json`; fields in `docs/preflight-json.md`).

## Bottom line

- **Exit met.** All six decks resolve every card, pass Forge's Commander
  deck check, and their `.dck` files hold the same 100 cards. Each has a
  short list of flagged cards and nothing else wrong.
- **The flag is weak evidence, as the audit said.** Of 15 flagged cards,
  the audit saw four cast or used anyway (Beast Within, Marauding Raptor,
  Tranquil Frillback, Phyrexian Tower's sacrifice ability), and it missed
  never-cast cards such as Peregrine Drake and The One Ring. So preflight's
  list is a warning. Whether the AI uses a card comes from phase 3 events.
- **Regenerated `.dck` files are byte-identical to phase 1's.** The new
  `deck` command replaces `tools/phase1/txt2dck.py` without changing what
  Forge plays.
- **Role tags are only as complete as the game plans.** Animar has no plan
  yet, so it carries only `land` tags. Extus, Giada and Pantlaza have no
  removal group, so Swords to Plowshares, Path to Exile and Generous Gift
  carry no role. Fill these before phase 5's role analysis.

## Per deck

| Deck | Status | Unresolved | Flagged unplayable for the AI | Seen in the phase 1 audit | Kept out of random decks (info only) |
| --- | --- | --- | --- | --- | --- |
| the-council-of-four (test) | problems | 0 | Misleading Signpost, Psychosis Crawler, Reins of Power | all three never cast | Loran of the Third Path, Mystic Remora |
| animar-soul-of-elements | problems | 0 | Beast Within | cast once | Hardened Scales, Lifecrafter's Bestiary |
| pantlaza-sun-favored | problems | 0 | Marauding Raptor, Tranquil Frillback | both cast anyway | Descendants' Path, Farseek, Yavimaya, Cradle of Growth |
| extus-oriq-overlord | problems | 0 | Call the Coppercoats, Goblin Bombardment, Phyrexian Tower, Toxic Deluge, Viscera Seer | four never cast; Phyrexian Tower's sacrifice used 43 times | Tombstone Stairwell |
| giada-font-of-hope (spare) | problems | 0 | Brave the Elements | not audited | Angelic Accord, Pearl Medallion, Urza's Incubator |
| prosper-tome-bound (not in pod) | problems | 0 | Commune with Lava, Rakdos Charm, Throes of Chaos | not audited | Liquimetal Torque, Wild-Magic Sorcerer, Xorn |

"problems" means only that the deck has flagged cards: no conformance
message, no `.dck` mismatch. Never-cast cards the flag misses (from the
audit): Council's Comeuppance, March of Swirling Mist and The One Ring;
Animar's Peregrine Drake, Mutational Advantage and Repulsive Mutation;
Extus's Agadeem's Awakening, Blood for the Blood God!, Grim Haruspex and
Seize the Spotlight.

## Role tags from the game plans (for Ben to review)

Each plan now has `schema_version: 1` and a `roles:` map from its groups to
the fixed vocabulary (`docs/gameplan-schema.md`). The mapping below is
agy's proposal, reviewed by Claude; change any line in the plan file and
rerun `deck`.

| Deck | Mapped | Left deck-specific |
| --- | --- | --- |
| Council | ramp: ramp; protect_commander: protection; group_draw: draw, engine; tax_opponents: draw; draw_threats: threat; removal: removal | early_defence, late_defence, no_max_hand, moment |
| Extus | free_outlets, spell_outlets, doublers: engine; drain_payoffs: engine, threat; draw_payoffs: draw; own_wipes: wipe | fodder, recursion |
| Giada | ramp, cost_reducers: ramp; lifegain_payoffs: engine; card_draw: draw; wipe_protection: protection; own_wipes: wipe | lifegain_sources, recursion |
| Pantlaza | ramp, cost_reducers: ramp; free_casts: engine; big_dinos: threat; wipe_protection: protection; card_draw: draw | haste |
| Prosper | ramp: ramp; exile_play: draw, engine; treasure_makers: ramp, engine; artifact_drain: engine, threat; finishers: threat; removal: removal; wipes: wipe; protect_commander: protection | steal_from_opponents, cascade, foretell, tutors |

Lines worth a second look:

- Council `tax_opponents: draw`. Mangara, Trouble in Pairs and Mystic
  Remora draw off opponents, but Gleaming Splendor and Nezahal are also in
  the group. `engine` may fit better.
- Council `early_defence` (Propaganda, Dissipation Field, small blockers)
  has no tag. `protection` covers only the commander. The vocabulary has no
  "defence" role. Either add one or leave it deck-specific.
- No group maps to `counter` or `utility_land` in any deck. Council's
  counterspells sit in `protect_commander`.

Resulting library counts (a card can carry several tags; `land` comes from
the type line, counting a spell with a land back face):

| Deck | land | ramp | draw | removal | wipe | counter | protection | threat | engine | Nonland cards in no group |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Council | 37 | 11 | 13 | 7 | 0 | 0 | 8 | 9 | 9 | 4 |
| Animar | 40 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 59 (no plan) |
| Pantlaza | 36 | 20 | 9 | 0 | 0 | 0 | 4 | 13 | 5 | 14 |
| Extus | 33 | 0 | 5 | 0 | 3 | 0 | 0 | 11 | 25 | 18 |
| Giada | 35 | 14 | 7 | 0 | 3 | 0 | 5 | 0 | 9 | 19 |
| Prosper | 35 | 18 | 15 | 13 | 3 | 0 | 3 | 11 | 30 | 2 |

`deck-tuner deck decks/<x>.txt` prints the ungrouped cards by name.
Pantlaza's ramp of 20 counts the mana dinosaurs and cost reducers. Extus
has no ramp group, so its Sol Ring, Arcane Signet and Talismans carry no
role.

## What changes for later phases

- Phase 3: build Forge decks from `deck.json` slots through the harness's
  `CardResolver`, the same lookup preflight used. The `.dck` files are for
  stock Forge only.
- Phase 3: the game plans use 16 event names in `rate:` and `also:`. The
  event schema must cover them or rename them in the plans: cast_free,
  cast_from_exile, combat_damage_dealt, discard_at_cleanup, discover, draw,
  draw_from_commander, drain_dealt, graveyard_to_hand_or_battlefield,
  life_gained, mana_paid, sacrifice, sacrifice_artifact,
  token_created_by_commander, token_created_treasure,
  treasures_on_battlefield.
- Phase 5: report "flagged but used" and "never cast, not flagged" from
  events, beside preflight's list.
