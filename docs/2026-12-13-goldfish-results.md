# Goldfish simulator: exit results (2026-12-13)

Task `goldfish-sim`. `deck-tuner goldfish run` plays solo, opponent-free
games of one deck, or of two variants on the same seeds. `goldfish cards`
shows each card's mana model. Contracts: `docs/goldfish-overrides.md` and
`docs/goldfish-json.md`. Reproduce everything here with
`tools/goldfish/exit.sh`, which writes to `build/goldfish-exit/` and runs
offline from phase 3's raw files.

All three exit checks pass.

## 1. Known answer

Test deck: 37 basics and 62 vanilla spells, with mana sources, draw and
mulligans off, over 200,000 games (`TestKnownAnswerHypergeometric`).
P(at least k land cards seen by own turn N) matches exact hypergeometric
odds for N = 1 to 7 and k = 2 to 5, on the play and on the draw. The
largest deviation across all 56 cells is 2.07 standard errors, which is
within chance. For example, on the draw at own turn 5, at least 4 lands:
observed 0.7289, exact 0.7293.

## 2. Forge's own deals

Goldfish replayed Council's 69 distinct phase 3 deals: the same pinned
library and the same seat to play first (`--deals`, using phase 3's Council
`deck.json`). It was compared, deal by deal, with Forge's games of those
deals in phase 3's `results.sqlite`. The seat to play first agrees in 69 of
69 deals.

| Measure | Goldfish median | Forge median | Mean (goldfish − Forge) | Within 1 |
| --- | --- | --- | --- | --- |
| Lands at main phase 1, own turn 3 | 2 | 2 | −0.01 | 100% |
| Lands, own turn 5 | 4 | 4 | −0.14 | 94% |
| Lands, own turn 7 | 5 | 6 | −0.39 | 86% |
| Mana at main phase 1, own turn 5 | 5 | 4 | +1.12 | 67% |
| First turn with 5+ mana at main phase 1 | 5 | 6 | −0.84 | 72% |
| Commander first cast, own turn | 5 | 6 | −1.70 | 59% |
| Mulligans | 0 | 0 | −0.43 | 87% |

The bar was medians within 1 land and 1 turn, and every row meets it. The
36 deals where neither side mulliganed start from the same seven cards.
They show the same pattern (lands −0.06 / −0.25 / −0.36 at turns 3 / 5 / 7,
commander −1.44), so mulligans are not the cause.

What each gap comes from:

- **Lands by turn 7 (−0.4).** Forge sees more cards. By its own turn 7,
  Council drew 5.5 extra cards per game by effect: its own commander
  trigger, opponents' Howling Mine and Kami draws, Mystic Remora and
  Nezahal. A goldfish can model none of these. Goldfish's own draw model
  adds 0.8 land cards seen and 0.13 lands played by turn 7 (a rerun with
  `--draw-model off`). More cards seen means more land drops made.
- **Mana (+1 at turn 5).** Forge casts its mana rocks late. Here is how
  long after being drawn Forge cast Council's rocks, in deals where the
  rock was drawn by own turn 3:

  | Card | Deals | Mean turns from drawn to cast |
  | --- | --- | --- |
  | Decanter of Endless Water | 11 | 4.45 |
  | Mind Stone | 5 | 4.0 |
  | Arcane Signet | 4 | 4.0 |
  | Archaeomancer's Map | 6 | 3.5 |
  | Navigation Orb | 9 | 3.13 |
  | Azorius Signet | 7 | 1.86 |
  | Thought Vessel | 6 | 1.6 |
  | Talisman of Progress | 5 | 1.0 |
  | Sol Ring | 2 | 1.0 |

  Forge's mana estimate does count a rock once it's out: the turn after
  the cast, Sol Ring adds +1.9 and Arcane Signet +1.5. So the gap is when
  Forge casts rocks, not how it counts them. Goldfish casts every rock the
  first turn it can. Forge's estimate also runs a little below the land
  count (non-land mana averages −0.19 at turn 5 even with some rocks out).
- **Commander (median 5 versus 6).** Forge casts the Council as soon as its
  main-phase-1 mana allows: 0.05 turns after `cmdr_castable` first holds,
  on average. So the turn of delay is the mana gap above. Goldfish also
  casts off the turn's land drop, 0.62 turns before its main-phase-1 mana
  reaches 5. Forge rarely does.
- **Mulligans.** Forge mulliganed in 33 of 69 deals, goldfish
  (keep 2 to 5 lands) in 17. The rubric doc's "it keeps 7 almost always"
  does not hold for these games. Phase 4's `deck_health` gives Council a
  mulligan rate of 0.51.

Read goldfish numbers as the deck's opportunity: what the list can do with
rocks cast on curve. Forge's numbers are that opportunity minus the
pilot's execution. The gap between the two is the execution gap the rubric
already describes, now measured for mana.

## Council on 100,000 seeded games (37 lands, as listed)

- Commander: median own turn 5 (quartiles 4 and 5). Cast by turn 4 in
  40.7% of games, by turn 5 in 79.0%, by turn 6 in 90.7%.
- Land drops hit through turns 2 to 6: 99.9%, 91.3%, 78.7%, 65.7%, 54.3%.
- Mulligan 19.5%, flood 26.9%. Colour screw in about 5–6% of turns.

## 3. 36 versus 38 lands, paired

Both variants were built from Council's list with `deck --base`, so the
surviving cards keep their slots. The 36-land list turns one Island into
Counterspell. The 38-land list turns Bennie Bracks, Zoologist (ungrouped,
a plain spell in the model) into an Island. They differ in two slots. Over
100,000 paired games, 38 minus 36:

| Measure | Difference | 95% interval |
| --- | --- | --- |
| Commander first cast, own turn | −0.117 | −0.121 to −0.113 |
| Commander cast by own turn 5 | +3.5 points | (A only 1,104, B only 4,628) |
| Missed land drop by own turn 4 | −3.5 points | (A only 4,789, B only 1,291) |
| Lands at main phase 1, own turn 7 | +0.126 | +0.122 to +0.129 |
| Mana on own turn 5 | +0.098 | +0.095 to +0.101 |
| Mana spent, own turns 1 to 6 | +0.31 | +0.30 to +0.33 |
| Colour screw by own turn 5 | −1.3 points | |
| Flood | +3.5 points | (A only 1,250, B only 4,768) |

Each land beyond 36 buys about 1.75 points of on-curve commander and costs
about 1.75 points of flood. Whether that trade is worth it is a question
for paired Forge games and `stats`. This only says what the trade is.

## Speed

100,000 Council games take 2.7 s of wall time on the Mac (M1, 8 cores),
about 1.4 s of which is loading the bulk file. On one core it runs about
19,000 games a second. Output is byte-identical at any `-j`.

## What the model leaves out

Override rule: model what a solo game with no opponents and no board can
show. That covers unconditional draw, draw you trigger yourself, and lands
you fetch yourself. Cards whose effect waits on opponents, combat, deaths,
creature power or cast triggers are plain spells (`none:` in
`decks/goldfish/`):

- Council: Mystic Remora, Nezahal, Mangara and Trouble in Pairs
  (opponents' actions), Flumph (damage). Gleaming Splendor keeps its draw
  activation, but its Treasures are not modelled (`note:`).
- Animar: Beast Whisperer, Soul of the Harvest, Lifecrafter's Bestiary,
  Elemental Bond and Garruk's Uprising (cast or enter triggers); Last
  March of the Ents (board); Fierce Empath (tutor); Vizier of the
  Menagerie (casting from the library); Gwenna (restricted mana); Elven
  Chorus (creature mana). Animar's own cost reduction is not modelled
  either, so Animar's numbers are a floor.
- Pantlaza: Otepec Huntmaster, Marauding Raptor and Herald's Horn (cost
  reduction); Ixalli's Lorekeeper (restricted mana); Ranging Raptors,
  Ripjaw Raptor, Curious Altisaur and Runic Armasaur (damage, combat,
  opponents); Earthshaker Dreadmaw, Return of the Wildspeaker and Rishkar's
  Expertise (board); Regal Behemoth (monarch); Garruk's Uprising. Discover
  is not modelled either, so Pantlaza's numbers are a floor.
- Extus: Morbid Opportunist, Grim Haruspex, Skullclamp and Body Count
  (deaths).

Rules that apply everywhere (the report's `assumptions`):

- Mana made in a turn lasts the whole turn.
- Restricted mana is not counted.
- X is 0.
- "Chosen colour" and "a land an opponent controls" mana make any colour
  in the deck's identity.

Giada and Prosper have no overrides file. `goldfish cards` lists their
gaps.
