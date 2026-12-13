# Phase 1 pilot audit: can stock Forge pilot the pod?

Task `pilot-audit`, plan `plans/2026-12-12-phase-1.md` step 5. Forge 2.0.16,
default AI profile, `-mc` off, Java 17 on an M1 Mac.

## Method

- Pod: `the-council-of-four` (test deck), `animar-soul-of-elements`,
  `pantlaza-sun-favored`, `extus-oriq-overlord`, converted with
  `tools/phase1/txt2dck.py`. All 400 cards resolve in Forge's card
  database; no unsupported-card messages in any game.
- Logs: 50 games at fixed seats (seeds 1-50, run `a` of the `mac-j2`
  repeatability run; Council in seat 1) plus 30 games with Council rotated
  into seats 2, 3 and 4 (seeds 101-110 each, runs `rot-s2` to `rot-s4`).
- Seat order is deck order; the first player comes from the seed.
- `tools/phase1/tally.py` counts per deck: commander casts, kept hand sizes,
  casts made off the deck's own turn (instant-speed play), cleanup
  discards, and deck cards never cast, played or activated. Whole logs
  read for seed 42, an Animar win (seed 11) and a Council win (seed 30).
- Forge's text log omits draws, so "never cast" mixes "never drawn" and
  "drawn but held". A card discarded to hand size was drawn and held.
- Cards flagged `AI:RemoveDeck:All` (or `Random`, `NonCommander`) were
  listed from Forge's card scripts before any game was run.

## Per deck (50 fixed-seat games)

| Deck | Wins | Commander cast | First cast, own turn (median) | Off-turn casts / game | Own-turn discards / game |
| --- | --- | --- | --- | --- | --- |
| Council (seat 1) | 5 (10%) | 47/50 | 6 | 1.3 | 2.3 |
| Animar (seat 2) | 5 (10%) | 46/50 | 4 | 0.4 | 1.3 |
| Pantlaza (seat 3) | 27 (54%) | 46/50 | 5 | 0.8 | 3.2 |
| Extus (seat 4) | 13 (26%) | 48/50 | 5 | 0.6 | 1.4 |

Rounds per game: median 12, max 21. No game hit the 600 s clock.

### Seat rotation (30 games, Council in seats 2-4)

| Council's seat | Council | Animar | Pantlaza | Extus |
| --- | --- | --- | --- | --- |
| 1 (50 games, above) | 5 | 5 | 27 | 13 |
| 2 (10) | 3 | 2 | 3 | 2 |
| 3 (10) | 4 | 0 | 4 | 2 |
| 4 (10) | 1 | 1 | 6 | 2 |

Over all 80 games: Pantlaza 40 wins (50%), Extus 19 (24%), Council 13
(16%), Animar 8 (10%). The rotated games repeat every pattern below: the
same never-cast cards, Animar keeping 7 in all 30 games, Council casting
its commander in 30 of 30 and making 2.0 off-turn casts per game.

### The Council of Four (test deck)

- Commander cast in 47 of 50 games, median own turn 6 for a five-drop.
  Its draw and Knight triggers fire (seed 30: four Knights and a wide
  attack).
- Interaction happens at instant speed: 63 off-turn casts in 50 games,
  led by Swords to Plowshares, Remand, Dream Fracture, Rapid
  Hybridization, Arcane Denial, Your Temple Is Under Attack. Targets are
  sometimes poor (Remand on an Arcane Signet in seed 42).
- Blind spots: Misleading Signpost, Psychosis Crawler and Reins of Power
  (all `AI:RemoveDeck:All`) are never cast. Comeuppance, March of
  Swirling Mist and The One Ring are never cast either (The One Ring
  and March were discarded to hand size). Mystic Remora (flagged
  `Random`) is cast 16 times in 50 games.
- It draws more than it deploys: 2.3 own-turn discards per game, up to 8
  in one cleanup in seed 30 (Heliod, Chasm Skulker, Court of Grace,
  Dissipation Field among them).

### Animar, Soul of Elements

- Commander cast in 46 of 50, median own turn 4. The logs read in full show
  creatures cast after Animar with its counter growing, but no long
  chains; the AI also spends four mana a turn on Rogue's
  Passage to make a 1/1 Animar unblockable (seed 42).
- Keeps 7 in 77 of 80 games, including two-landers that stall (seed 11:
  four turns on two lands, discarding Peregrine Drake, Broodlord, Artisan
  of Kozilek).
- Blind spots: Peregrine Drake is never cast and was discarded in 4
  games (not flagged); Mutational Advantage and Repulsive Mutation never
  cast. Beast Within (flagged) cast once. Heroic Intervention is used
  reactively (7 off-turn casts).

### Pantlaza, Sun-Favored

- Strongest pilot by far: 54% of wins from seat 3, every card in the deck
  cast or played at least once, discover chains and Etali, Primal
  Conqueror resolve, and it closes games with wide attacks and Kessig
  Wolf Run.
- Flagged cards (Marauding Raptor, Tranquil Frillback) are cast anyway.
- High own-turn discards (3.2 per game) reflect discover card advantage,
  not stuck cards.

### Extus, Oriq Overlord

- Commander cast in 48 of 50; Awaken the Blood Avatar (the back face) cast
  11 times; Phyrexian Tower's sacrifice ability used 43 times.
- Blind spots, all in the aristocrats core: Viscera Seer, Goblin
  Bombardment, Toxic Deluge and Call the Coppercoats (all
  `AI:RemoveDeck:All`) are never cast; Goblin Bombardment was held and
  discarded in 6 games, Viscera Seer in 2. Agadeem's Awakening, Blood for
  the Blood God!, Grim Haruspex and Seize the Spotlight never cast.
- Still second-best at 26%, through recursion and removal rather than
  free sacrifice outlets.

## Verdicts

No deck has a fatal blind spot: every commander is cast in at least 90% of
games, every deck plays its main plan, and all four win games. No swap is
needed; Giada stays the spare.

| Deck | Verdict | Caveat |
| --- | --- | --- |
| The Council of Four | Pilotable with caveats | Six cards never cast in 80 games (below): swaps that add or cut them measure Forge, not the card. |
| Animar | Pilotable with caveats | Keeps nearly every 7, including stalled two-landers; Peregrine Drake is dead. Weakest pilot (10%). |
| Pantlaza | Pilotable | None seen. Dominant (50%), which makes the pod a "beat Pantlaza" meta. |
| Extus | Pilotable with caveats | Four flagged cards in its sacrifice core are dead; the plan still runs through other outlets. |

Cards never cast in 80 games, by deck (the test deck's list is the one
that matters):

- Council: Misleading Signpost, Psychosis Crawler, Reins of Power
  (`AI:RemoveDeck:All`), Comeuppance, March of Swirling Mist, The One Ring.
- Extus: Viscera Seer, Goblin Bombardment, Toxic Deluge, Call the
  Coppercoats (`AI:RemoveDeck:All`), Agadeem's Awakening, Seize the
  Spotlight.
- Animar: Peregrine Drake, Mutational Advantage, Repulsive Mutation.

Optional, Ben's call: give the gauntlet copies of Extus (and Animar)
AI-playable replacements for their dead cards, so opponents play at full
strength. Opponent decks are fixed across arms, so the blanks do not bias
a paired comparison; they only soften the meta.

## What this means for the design

1. **`preflight` must flag more than `AI:RemoveDeck:All`.** The flag
   predicted 7 of the 15 never-cast cards. Peregrine Drake and The One
   Ring are unflagged and held to the discard step. Phase 3 records draws,
   so phase 5 can mark a card "held, never cast" from events (drawn in N
   games, cast in 0), and `report.json` should list those cards as
   untestable rather than score them.
2. **Card verdicts for the test deck must exclude its dead cards.** A swap
   that cuts The One Ring will look free, because Forge never casts it.
3. **Mulligans.** Forge keeps 7 almost always (Animar 77 of 80). Opening
   hand statistics describe Forge's keeps, not a human's; `narrate` should
   say so.
4. **Seats.** Council won 10% from seat 1 and 27% from seats 2-4 (small
   samples). The design already rotates the test deck through every seat;
   this confirms the rotation is needed.
5. **Pod balance.** With Pantlaza winning half the games, the test deck's
   baseline is about 16%, which costs statistical power on win rate.
   Finishing place (Wilcoxon) carries more of the signal here, as the
   design expects for subtle swaps.
