# Evaluation: game-plan rubrics and role balance

Question (Ben, 2026-12-12): given phase 1, should each deck also be judged
against a custom rubric (how well it executed its own plan, plus basics
every deck needs, such as casting and keeping its commander), and can the
tool find weak cards and over- or under-filled roles (too much removal, not
enough ramp) and propose a change? And can the AI-piloted games support
that, given Forge may not be able to run a deck's plan?

Inputs: `docs/commander-deck-testing-plan.md`, the phase 1 results and
pilot audit, and a scratch probe over the 80 audit logs (below).

## Bottom line

- **Yes to a rubric, as diagnosis, not as the verdict.** The verdict stays
  paired win rate and place. Rubric items are reported per arm beside it.
  They are mechanism checks: did the package do what it was meant to do?
  And they measure pilot fidelity per deck. Never a weighted composite
  score: the weights would be arbitrary, and a package can raise "commander
  by turn 5" while lowering win rate.
- **Split every rubric item into opportunity and execution.** Opportunity is
  what the deck made possible: mana on turn N, commander castable, a card
  drawn. That depends on the cards (plus Forge's keeps). Execution is what
  the pilot did with it. The gap between the two is the AI's fault, measured
  per deck. This answers the pilot worry directly. An item with a small gap
  is evidence about the deck. An item with a large gap is marked "limited by
  the pilot", and swaps aimed at it are untestable. That extends the audit's
  "never cast" card list to whole plans.
- **Role balance is more answerable than single weak cards.** Pooled by
  role, ten ramp cards put one in the opening hand in about 54% of games.
  So a dose-response curve (win rate and place against the number of role
  cards in hand by turn 6) resolves from one baseline. A single card's lift
  stays at ±2.5 to 3.6 points even at 5,000 to 10,000 games, and Council's
  16% baseline makes it worse. Find the over- or under-filled role first,
  then the weakest cards in that role.
- **A role diagnosis is a hypothesis; the package test is the answer.**
  "−2 removal, +2 ramp" is a package by the plan's own rule ("keep role
  counts the same unless a role count is the question"). The diagnosis
  picks the package. `suggest` picks the cards. Paired games decide.
- **The basics need volume and length-safe definitions.** In the probe, no
  basic separated winners in 80 games. One of them shows the trap: "the
  commander was removed" goes with winning, because winners play longer.
  Define every item as reached by turn N, counting only games that last to
  N (the in-hand-by-turn-6 trick), and read it only from baseline-size runs.
- **Almost all of this fits phases already planned.** Phase 2 fixes the
  role vocabulary and adds an optional per-deck game-plan file. Phase 3's
  event schema must capture what the rubric needs, and the schema is set
  there, so this is the phase to settle now. Phase 5 adds `rubric` and
  `roles` sections to `report.json`. No new module.

## What the phase 1 logs already show

Scratch probe `rubric_probe.py` (not committed; text logs, so no draws):
80 games, the 50 fixed-seat seeds plus the 30 rotated ones. Win rate split
by each "basic":

| Deck (wins) | Commander by median turn: yes / later or never | 4 land drops by own turn 4: yes / no | Commander left battlefield: never / 1+ | Cleanup discards per game: lands / nonland |
| --- | --- | --- | --- | --- |
| Council 13/80 | 20% (n 46) / 12% (34), median turn 6 | 15% (72) / 25% (8) | 14% (21) / 18% (56) | 1.0 / 0.9 |
| Animar 8/80 | 12% (42) / 8% (38), turn 4 | 9% (68) / 17% (12) | 12% (25) / 10% (51) | 0.9 / 0.5 |
| Pantlaza 40/80 | 54% (37) / 47% (43), turn 5 | 51% (67) / 46% (13) | 58% (26) / 47% (47) | 1.5 / 1.5 |
| Extus 19/80 | 24% (50) / 23% (30), turn 5 | 26% (61) / 16% (19) | 14% (7) / 26% (66) | 0.5 / 1.1 |

Read it this way:

- **No split resolves.** Council's 8-point gap on commander timing has a
  95% interval of roughly ±16 points. At this volume, rubric items are
  anecdotes. Phase 4's 5,000-game baseline is the earliest point at which
  they mean anything.
- **Game length confounds the obvious definitions.** Extus wins more often
  when its commander was removed (26% against 14%). Removal did not help:
  games it wins run long enough for removal to happen. Any item counted
  "ever in the game" has this problem.
- **Some basics are near the ceiling.** 76% (Extus) to 90% (Council) of
  games hit four land drops by turn 4, so the item barely separates games.
  Mana is better measured as mana available on turns 4 and 6 (phase 3
  snapshots) than as land drops.
- **Council's card flow is the first real role question.** It discards
  about one land and one nonland card per game at cleanup. The land
  discards are flood in a draw deck. The nonland ones are mostly four- and
  five-drop permanents (Heliod, Chasm Skulker, Court of Grace, Dissipation
  Field in seed 30). That points at "too much card flow for the mana, or a
  curve too high". But some of it is the pilot holding cards it never casts
  (The One Ring, March of Swirling Mist). The opportunity/execution split
  is what tells these apart.

## The rubric, in three tiers

### Tier 1: basics, automatic for every deck

No authoring. Each item names its opportunity and execution halves and the
phase 3 event it needs.

| Item | Opportunity (deck) | Execution (pilot) | Events needed |
| --- | --- | --- | --- |
| Mana development | Mana available on own turns 4 and 6; both colours by turn 3 | Mana spent as a share of available | Turn snapshots (planned) |
| Commander deployed | First own turn the commander was castable (mana and colours) | Turn it was cast; turns of delay | Snapshots, casts (planned); castable flag (new) |
| Commander kept | Protection or counter in hand when an opponent targeted it | Used it, and the commander survived | Targets with controller (planned); hand snapshot at targeting (new) |
| Commander value | Rounds on the battlefield | Commander triggers or attacks per round | Zone changes, attacks (planned); ability resolutions by source (check) |
| Card flow | Cards drawn per round | Cast when drawn; discarded at cleanup, split land / nonland | Draws (planned), discards (planned) |
| Survival | — | Eliminated first, own turns survived, place | Outcome (planned) |

Every item is defined as "by own turn N, in games that reach N", or per
round survived, never "ever in the game".

### Tier 2: the deck's own plan, one small file per deck

A hand-written `gameplan.yaml` per deck, schema-versioned and with nothing
Forge-specific in it. It holds three to six milestones written as checks
on the event vocabulary: named cards or roles on the battlefield by turn N,
counters on the commander, tokens created, sacrifices, drain or
commander-damage dealt. The four pod decks, roughly:

- **Council:** commander resolved by own turn 6 and alive a round later;
  extra draws and Knights per round from its triggers; a Propaganda-style
  defensive piece in play while it builds.
- **Animar:** counters on Animar by turn N; creature spells cast while it
  is out; spells cast at a discount.
- **Pantlaza:** discover triggers per game; dinosaurs of five or more mana
  value resolved.
- **Extus:** sacrifices per round; creatures returned; drain dealt.

Ben writes these; ten lines a deck. An LLM draft from the list is possible,
but it would be a second model call outside `narrate`, which the plan
rules out, so it stays a one-time offline aid at most.

**Adopted 2026-12-12.** Ben wrote a plan per deck. The expanded drafts are
in `decks/gameplans/<deck>.yaml`: Council, Extus, Pantlaza, Giada, and
Prosper (role groups only until its list is in `decks/`). Each file holds
Ben's summary plus notes added in review, named card groups (every name
checked against the deck's list), milestones, win routes, weaknesses with
the signal that measures each, and the cards from the pilot audit that
Forge never casts. The format is draft `schema_version: 0`. Phase 2 fixes
it.

Check vocabulary used by the drafts (phase 2 may rename it, but must cover it):

| Check | Meaning |
| --- | --- |
| `cast: X`, with `by_turn`, `when`, `with` | First cast of a card or group (`commander`, `front`, `back` for faces) by own turn N, or under a condition such as `opponents_left_at_most: 2` |
| `on_battlefield: X`, `count`, `by_turn` | At least `count` cards of a group or type on the battlefield by own turn N |
| `together: [A, B]`, `by_turn` | A card from each group on the battlefield at the same time |
| `survives: X`, `rounds` | Still on the battlefield N rounds after it arrived |
| `rate: event`, `per: round` or `game`, with `while`, `from_turn`, `split_by`, `sources` | Event count per round survived, optionally only while a condition holds |
| `creatures_on_battlefield`, `counters_on_battlefield`, `recovery_rounds` | Board snapshots at turn boundaries; rounds to rebuild after losing N creatures at once |

Events this needs from phase 3, by source card where noted: draw (with
source), token created (source, type), sacrifice (as cost or effect,
card type), counter placed, discover, cast without paying mana, cast from
exile, graveyard to hand or battlefield, non-combat life loss to opponents
(source), combat damage (source, trample excess over blockers), life
gained, discard at cleanup, mana paid per cast.

**Finding from the Council draft.** The Council's stated finish is
winning in one moment by stealing or turning creatures. Of its seven
moment cards, three are never cast by Forge: Reins of Power, Comeuppance
and Misleading Signpost. Psychosis Crawler, the draw-drain card, is never
cast either. Simulated Council wins will come through tokens and creatures
grown by card draw, not the intended route. Tier 3 will show this, and
until then the intended finish counts as pilot-limited. Replacing the dead
cards with steal effects Forge does cast would make the plan testable.
That is a deck-building call.

### Tier 3: how the game ended

The win and loss route, classed from damage and life events: combat,
commander damage, drain, alternate win. This is the check that the deck
wins the way its plan says. If Council's wins all come from Knights and
none from its stated route, the plan isn't how Forge wins with the deck.

### Validating the rubric itself

For each item, `stats` reports the baseline association with place (games
reaching N only). An item with no association is flagged "does not predict
winning for this deck in this pod". That is information too: either the
plan is wrong, or Forge cannot convert it. A rubric that is never checked
against outcomes just measures what you believe about the deck.

### How rubric items speed up testing

Rubric items are continuous and paired by seed. Commander turn, mana on
turn 6 and milestone turn differ inside a pair from the first divergence.
That makes them far quicker to move than win rate. This is the plan's
500-game screen ("a ramp package that does not move mana by turn 5 is not
worth the night"), generalised. The package verdict still comes from win
rate and place.

## Role balance and weak cards

1. **Static counts (prior only).** Phase 2 tags roles, and a deck can have
   several. Compare the counts with a common template (about 10 ramp, 10
   draw, 8 to 10 targeted removal, 2 to 4 wipes, 36 to 38 lands). This is
   what DeckCheck and similar tools already do. It costs nothing and proves
   nothing.
2. **Dose-response from the baseline.** For each role, plot win rate and
   place against role cards in hand by own turn 6 (0, 1, 2, 3+), counting
   only games that reach turn 6:
   - Still rising at 3+: under-filled.
   - Flat after 1: over-filled; the extra copies add nothing.
   - Lands: mana on turn 5 against place gives flood and screw directly.

   Add stranding by role. Removal discarded uncast means too many removal
   spells or nothing to aim them at. Lands discarded means flood. For each
   role, also report the execution gap. Forge under-uses instant-speed
   interaction (audit), so "interaction looks over-filled" can be the
   pilot, and the role table must say so.
3. **Package test.** Move two or three slots between the diagnosed roles
   and run the move against the baseline's seeds. `suggest` supplies cards
   inside the under-filled role. The bottom of that role's card table
   supplies the cuts. Land count and ramp density are pilot-free questions:
   the `goldfish-sim` idea answers them in seconds, before spending real
   games.
4. **Weak cards.** Keep the plan's card table (in-hand-by-turn-6 lift,
   shrunk) and its per-card fast measures. Two changes: rank cards *within
   a role* (the role says which slot to cut, the table says which card),
   and leave off cards the pilot never casts, as untestable.

A first experiment this points at, for Council: trade two or three draw or
hand-filling cards for cheap ramp or cheaper threats. Screen on commander
turn, mana spent and nonland discards. Decide on place.

## Limits that remain

- Every number is "for Forge's pilot in this pod". A plan the pilot cannot
  run (Animar's long chains, Extus's flagged sac outlets) cannot show up in
  win rate, however good the cards. The execution gap flags these. It does
  not fix them.
- Mulligan-dependent opportunity items (anything in the opening hand)
  describe Forge's keeps; it keeps 7 almost always.
- Dose-response is observational: holding removal can go with losing
  because you hold it when behind. It ranks hypotheses; packages decide.
- One pod dominated by Pantlaza (50%) shapes every rubric item ("survive
  Pantlaza"). Report per pod once there are more.

## Proposed changes to the phases

| Phase | Change |
| --- | --- |
| 2 `deck` | Fixed multi-tag role vocabulary (land, ramp, draw, removal, wipe, counter, protection, threat, engine, utility land). Fix the game-plan schema from the `decks/gameplans/*.yaml` drafts (schema-versioned, Forge-agnostic) and check each plan's card names against its `deck.json`. |
| 3 `sim` events | Make sure the schema carries: counters placed (by card), tokens created, sacrifices, ability resolutions by source card, commander-zone moves and tax, a castable-commander flag and a hand-by-role count at each turn snapshot, and the target's controller plus a hand-role count when an opponent targets the commander. |
| 4 `reduce` | `turns` gains the new snapshot columns. A `milestones` table: game, deck, milestone, turn reached or null. |
| 5 `stats` | `report.json` gains `rubric` (per item: baseline rate, association with place, execution gap, paired change per arm) and `roles` (dose-response, stranding, execution gap per role). Known-answer test: an eight-ramp-to-blanks package moves commander turn and mana on turn 6 within 500 games. |
| 6 | `narrate` explains rubric movement and pilot-limited items. `suggest` takes the role diagnosis as input. |

Decided 2026-12-12 (Ben):

1. Rubric as diagnosis beside the paired verdict, never a composite score.
2. Ben gives a basic plan per deck and Claude expands it into
   `decks/gameplans/` (done for five decks).
3. Changes go as notes on the existing phase tasks.
