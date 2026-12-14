# Phase 4 workers results: the 5,000-game baseline (2026-12-14)

Task `plan-reduce`, plan `plans/done/2026-12-13-phase-4-workers.md`. Run
`council-base` (`experiments/council-base.yaml`): the pod, 5,000 seeds,
1,250 per Council seat, played on forge-1/2/3. Its `results.sqlite`,
`checks.txt` and `status.txt` are at
`~/.local/share/deck-tuner/runs/council-base-2026-12-14/` on the Mac;
the events stay on the share.

## Exit

Met. `council-base` (5,000 games) finished unattended in 14.4 h on
forge-1/2/3: no rerun of `run.sh`, no nonzero exit in the joblog, no
chunk moved to `attempts/`. `reduce` checks pass, once one `reduce` bug
was fixed (below). The harness plays phase 3's seeds identically on every
mini. Every deck's numbers look like the deck (deck health, below).

## The run

- Bin `26b1d91` on the share; `experiments/council-base.yaml` at
  `6a14f32`. 5,000 jobs in 200 chunks of 25, on 12 slots (`4/:`,
  `4/forge-2`, `4/forge-3`). Turn limit 30 rounds, clock 900 s, AI
  deadline 300 s.
- Started detached on forge-1 at 2026-12-13 22:11Z. Last game ended
  2026-12-14 12:37Z: **14.4 h** against a 24 h exit and the bench's
  19-22 h forecast. The last chunk started at 11:35Z. A median chunk takes
  49 min (28 to 87 min), so in the last hour some of the 12 slots sat
  idle (278 games that hour against 320-395 in each earlier hour).

### Throughput against the bench

| Host | Games | Games/h (4 workers) | Game median / p90 / max (s) | Censored |
| --- | --- | --- | --- | --- |
| forge-1 (meph) | 1,675 | 121 | 69 / 221 / 863 | 19 |
| forge-2 (rivendell) | 1,625 | 116 | 75 / 233 / 824 | 19 |
| forge-3 (minas-tirith) | 1,700 | 118 | 71 / 223 / 827 | 21 |
| **all** | 5,000 | **346** | 72 / 226 / 863 (p99 606) | 59 |

The bench measured 75 games an hour per mini at 4 workers and estimated
88 for the harness (`docs/2026-12-13-homelab-bench.md`); the minis did
116-121, about 1.6 times the probe. The probe started a fresh JVM for
every game; the harness keeps one JVM for a chunk (a new one only after a
clock stop: 256 JVMs for 5,000 games), and the game median fell from the
bench's 96 s to 72 s. The three hosts are within 5% of each other, so
parallel's load balancing needed no tuning. Hourly totals were steady
from 320 to 395 games until the tail.

At 346 games an hour, a 5,000-game baseline takes about 14.5 h, and a
package run (5,000 arm-B jobs plus 250 canaries) about 15 h. A run started
in the evening finishes the next afternoon.

### Censoring

59 games (1.18%, under the 2% bar): 57 clock stops at 900 s, 2 AI
decisions within 10% of the 300 s deadline (both on forge-2). The three
hosts censored about equally (19, 19, 21). No game reached the 30-round
cap; the longest went 21 rounds. All 4,941 uncensored games ended in a
win.

### Events

42.7 MB gzipped on the share for 5,000 games (8.5 KB a game). Median
58 KB uncompressed, as in phase 3. **229 games (4.6%) exceed the 100 KB
budget** (STATE.md decision of 2026-12-13); the largest is 192 KB. Phase
3's maximum was 100.7 KB, so this tail only shows at this scale.
Gzipped, the run's share costs nothing; the budget's purpose (reduce time
and the per-game ceiling) is Ben's to revisit.

### `reduce` on the minis

The first `reduce` (bin `26b1d91`) failed one check: 18 cards cast from
hand that were never in hand (11 commanders, 7 spells). Each was a spell
countered back to its owner's hand (Remand-style; the events carry no
zone record for that return) and recast before the next snapshot
resynced the hand. Fix in `ce3c2dd`: a cast from hand marks the card as in
hand. Fixture case from game `A-003076`. The full re-reduce on forge-1
passes every check in 432 s (7.2 min, 371 MB, built on local disk and
copied to the share). The pre-fix database is kept on the share as
`results.26b1d91.sqlite` / `checks.26b1d91.txt`. Deck health did not change.

### Replay and smoke (steps 5-6)

- Smoke (16 games, chunks of 1) on forge-1/2/3: every host took chunks
  (5/4/7 games), checks pass, and all 16 games are hash-identical to the
  Mac's run.
- Phase 3's `aa1` (seeds 1-20, decks from `ef57c6f`) replayed on each mini
  as `replay-forge-1/2/3`: `deck-tuner events diff` against the Mac's
  events shows 20 of 20 identical on every mini, none censored. 14.6 min
  wall for 20 games at 4 workers per host.

### Fixes found on the way

- `deploy.sh` creates `bin/` and `runs/` before the first rsync.
- `status.sh` died under `pipefail` before the first result line existed.
- `reduce.sh` builds SQLite on local disk and copies it to the share
  (over NFS, 16 games took 15 s; local, 1.5 s).
- `--detach` uses `systemd-run --user` only when `forge` lingers; the
  worker CTs do not enable linger, so runs start under `setsid nohup`.
- Forge resolves `res/` from the working directory; `run-chunk.sh` passes
  `sim --forge-dir` (the install under `/opt/deck-tuner`), so the run
  directory can be the working directory.

## Deck health (step 8)

4,941 uncensored games, all ended by a win. The decks have the same cards
and slots as phase 3 (`ef57c6f`); only roles and groups changed since,
and play does not read them. Comparisons: phase 3's 110 games
(`docs/2026-12-13-phase-4-core-results.md`, Council always in seat 1)
and the pilot audit's 50 fixed-seat stock-Forge games
(`docs/2026-12-12-pilot-audit.md`).

| Deck | Win (here) | (phase 3) | (audit) | Commander cast | Median first cast, own turn (here / phase 3 / audit) | Mulligan rate | Lands at own turns 3/5/7 | Out first |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Council (test, all seats) | 0.198 | 0.11 | 0.10 | 0.927 | 6 / 6 / 6 | 0.498 | 2/4/6 | 0.346 |
| Animar | 0.161 | 0.25 | 0.10 | 0.948 | 5 / 5 / 4 | 0.197 | 2/4/6 | 0.279 |
| Pantlaza | 0.433 | 0.52 | 0.54 | 0.877 | 6 / 7 / 5 | 0.422 | 2/5/7 | 0.176 |
| Extus | 0.208 | 0.13 | 0.26 | 0.978 | 5 / 5 / 5 | 0.484 | 2/4/5 | 0.198 |

Rounds per game: median 12 (phase 3 and the audit: 12), max 21; no game
came near the 30-round cap. Losses: life 80%, decking 394 seats, poison
370, commander damage 208.

### Findings that hold for the whole pod

- **Mulligans are free once, so "keeps 7" is not "never mulligans".**
  The first mulligan in Commander costs nothing: a seat with one
  mulligan keeps 7. Council kept 7 in 75% of games, Animar in 96% (the
  audit's 77 of 80). Forge's mulligan follows the land count of the first
  seven: always with 0-1 lands, almost never with 4, and at 2 lands it
  depends on the deck (Council 84%, Extus 66%, Pantlaza 57%, Animar 4%).
  The rates match phase 3 (0.51 / 0.20 / 0.45 / 0.45).
- **Seat matters less than the audit suggested.** Council won 19.0% /
  22.7% / 19.7% / 17.7% from seats 1-4. The audit's 10% from seat 1
  against 27% from seats 2-4 came from 50 and 30 games. Going first is
  worth 0 to 4 points depending on the deck (Animar 18.9% against 15.2%).
  The rotation stays: the spread is real, but it is small.
- **The dead cards are the audit's, confirmed at 5,000 games.** Each was
  drawn in 1,200 to 2,100 games. The `AI:RemoveDeck:All` cards are
  almost never cast from hand. The handful of casts below come from other
  zones or free casts (Pantlaza's flagged Marauding Raptor: 450 casts, 1
  from hand, the rest by discover).

### The Council of Four (test deck)

Looks like the deck: a slow, draw-heavy control deck that wins about one
game in five in a pod where Pantlaza wins two in five. It casts its
five-drop commander in 93% of games, median own turn 6 (quartiles 5 and
7), the same as phase 3 and the audit. It draws far more than anyone
else: 24.6 cards a game from effects (the others 7.6 to 12.6), led by the
commander (7.1 a game), then Ephara, Trouble in Pairs and Mystic Remora.
It does not deploy what it draws: average hand at main phase 1 is 8.7 on
own turn 8 and 11.5 on own turn 10 (Reliquary Tower, Thought Vessel).

Two things phase 3's 90 games could not show:
- **It decks itself.** 292 games (5.9%) end for Council by drawing from an
  empty library, at about own turn 14. Phase 3 saw it once.
- **Its seat-1 win rate is 19%, not 11%.** Phase 3's 90 games were 20
  seeds played twice plus 50 others with pinned deals, so the sample was
  smaller than it looked.

Dead cards: Comeuppance, March of Swirling Mist, Reins of Power and The
One Ring are never cast; Psychosis Crawler (29 casts) and Misleading
Signpost (38) are never cast from hand. Dream Fracture is cast in only
16% of the games where it is drawn. Swaps involving these six measure
Forge, not the card (the audit's caveat stands).

Council is last in 35% of games and out first in 35% (38-40% from seats
1 and 4, 30-31% from seats 2 and 3). The milestones match phase 3:
commander-early 0.41 (0.40), engine 0.30 (0.32), defence-sticks 0.66
(0.60), end-game-moment 0.28 (0.20).

Win rate by first commander cast: never 3%, own turn 5 or earlier 18.5%,
6-7 23.6%, 8 or later 22.2%. A late first cast needs the seat to have
survived that long, so this is not evidence that waiting pays.

### Animar, Soul of Elements

Looks like the deck: the weakest pilot, as the audit found. Its win rate
settles at 16%, between phase 3's 25% and the audit's 10% (both samples
of 50 to 110 games). The three-mana commander is cast in 95% of games.
Own turn 3 (on curve) is the most common first cast, 1,439 of 4,685, but
a long tail pulls the median to 5 (audit 4). With 40 lands it keeps
two-landers (4% mulligan at 2 lands), which is why its mulligan rate is
the lowest. Dead cards are the audit's: Peregrine Drake and Mutational
Advantage never cast, Repulsive Mutation 13 casts, Beast Within 83 (none
from hand). The `chain` milestone (several spells in one own turn) is
reached in 23% of games against phase 3's 35% (110 games), the only
milestone that moved more than sampling explains. It fits the audit's
"no long chains". Animar is out first in 28% of games (phase 3: 17%).

### Pantlaza, Sun-Favored

Looks like the deck: dominant, at 43% (44% from seat 2, 43% from seat 3)
against the audit's 54% from seat 3 alone. It has the most lands at every
turn (median 7 at own turn 7), loses first least often (18%) and draws
12.6 cards a game from discover. **The commander median settles at own
turn 6** (quartiles 5 and 8), between the audit's 5 and phase 3's 7: the
spread is wide, and both earlier medians sat inside it. Pantlaza has the
lowest commander cast rate in the pod, 88%. New at this scale: it decks
itself in 100 games (2%). Lae'zel's Acrobatics is cast in only 7% of the
games where it is drawn, and is in hand at the end of 937 games; the
audit saw it cast and listed no Pantlaza blind spot.

### Extus, Oriq Overlord

Looks like the deck: aristocrats without its free sacrifice outlets.
21% wins, between the audit's 26% and phase 3's 13%. The commander is
cast in 98% of games, median own turn 5 in all three samples. With 33
lands, the fewest in the pod, it mulligans 48% of games and runs a land
behind by own turn 7 (median 5). Dead cards: Seize the Spotlight and
Toxic Deluge never cast; Call the Coppercoats (31 casts), Goblin
Bombardment (37) and Viscera Seer (49) never cast from hand. Agadeem's
Awakening is never cast as a spell, but it is played as its land in 626
of the 1,264 games where it is drawn. Grim Haruspex, never cast in the
audit, is live here (1,407 casts). Awaken the Blood Avatar with two creature
sacrifices (`avatar`) happens in 3% of games (phase 3: 2%). Forge still
pays with mana and Treasures.
