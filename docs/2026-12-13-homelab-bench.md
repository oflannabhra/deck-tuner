# Homelab bench: repeatability and speed on the three minis

Task `homelab-bench` in the homelab repo (plan
`plans/done/2026-12-12-homelab-bench.md` there). The Mac half is
`docs/2026-12-12-phase-1-results.md`.

## Bottom line

- **Every machine plays the same game.** With the AI deadline raised to
  300 s, all four machines (meph, rivendell, minas-tirith and the Mac's
  `probe-j4-t300` run) give the identical game log for every comparable
  seed. The one difference anywhere is seed 13's protection-colour log label,
  which was already known. A same-seed pair can be split across nodes.
- **Safe count: 4 workers per mini.** Throughput levels off at 4: 75 games
  an hour, against 80 at 5 and 82 at 6. Beyond 4, every game gets slower
  and more games run into the wall clock.
- **Three minis at 4 workers: about 225 games an hour** with the probe,
  which starts a fresh JVM per game. On the Mac, the phase 3 harness ran
  18% faster than the probe at 4 workers (116 games an hour against 98).
  Applying the same gain to the minis gives an estimated 265 games an hour.
  That is an estimate, not a measurement.
  - A 5,000-game baseline takes 19 to 22 h on the three minis, not one night.
- **The raised deadline is essential on the minis.** With Forge's stock 5 s
  deadline at 4 workers, only 33 of 50 pairs matched (66%), against 76% on
  the Mac. 28 of 100 runs printed an AI timeout, and seed 17 diverged with
  no timeout printed.
- **No thermal limit.** Package temperature peaked at 85 °C, with no throttle
  events at any worker count. At least 13 GB stayed free on the node at 6
  workers.

## Setup

- Forge 2.0.16 from the release tarball, sha256 `feb1338c…15d0` (the same
  as the Mac); `build.txt` 2026-11-11 01:23:23.
- Java: Temurin 17.0.21.1+2 tarball (the Mac has Homebrew 17.0.21.1).
  `-Xmx1536m -Djava.awt.headless=true -Dfile.encoding=UTF-8`.
- Hardware: i5-10500T (6 cores, 12 threads), 32 GB, Proxmox VE 9.2, with
  the normal guests running.
- Tools and decks from `git archive` of deck-tuner `3d2795b`: `tools/phase1`
  and `decks/forge`. The decks are byte-identical to phase 1's.
- Runs used the probe throughout (`SimProbe`, one fresh JVM per game), not
  stock `sim`. Stock `sim` goes through `forge.view.Main`, which
  initialises Sentry crash reporting. At `AI_TIMEOUT=5` the probe
  reproduces stock `sim` line for line.
- Same pod and settings as the Mac's `probe-j4-t300`:
  - seeds 1-50, two runs each
  - game clock 900 s
  - Default AI profile, `-mc` off
- Each run was a transient systemd unit at `CPUWeight=20`, so the guests
  won any contention, as a worker CT with low `cpuunits` would.
- The concurrency runs were on minas-tirith, which hosts Jellyfin, Immich,
  Audiobookshelf, CT 110 and a k3s agent. They ran from 05:30 to 10:00 EST
  on a Sunday, so the background load is overnight and morning load.
- A sampler recorded package temperature, average MHz, load, MemAvailable
  and the package throttle count every 10 s.

## Sanity check (seed 42, AI_TIMEOUT 5, one worker)

All three nodes produced log sha256 `06c7b228…`, the same as the Mac's
`probe-sanity`. Game time was 20.4 to 21.4 s on the nodes and 23.0 s on
the Mac.

## Repeatability within a node (AI_TIMEOUT 300)

| Run | Workers | Identical pairs | Label-only differences | Clock-censored pairs | Real divergence |
| --- | --- | --- | --- | --- | --- |
| meph | 2 | 47 | 2 (seeds 13, 44) | 1 (45) | 0 |
| rivendell | 2 | 48 | 1 (13) | 1 (45) | 0 |
| minas-tirith | 2 | 48 | 1 (13) | 1 (45) | 0 |
| minas-tirith | 4 | 48 | 0 | 2 (45, 48) | 0 |
| minas-tirith | 5 | 46 | 2 (13, 44) | 2 (45, 48) | 0 |
| minas-tirith | 6 | 46 | 1 (13) | 3 (45, 48, 50) | 0 |

"Clock-censored" means at least one run of the pair stopped at 900 s.

- **The clock cuts more games as load rises.** Seed 48 finishes at about
  870 s in one run, so a slower moment pushes the other run over 900 s.
  The harness's deterministic turn limit is the right primary cap; the
  wall clock should stay a generous backstop sized for the slowest
  concurrency in use.

## Across machines (run `a` logs, AI_TIMEOUT 300)

Each node's `j2-t300` run was compared with the Mac's `probe-j4-t300` run
and with every other node. The comparison uses the game log only, from
the first `Mulligan:` line, with wall-clock numbers blanked.

| Pair | Identical | Differ | Censored |
| --- | --- | --- | --- |
| Mac and rivendell | 49 | 0 | 1 |
| meph and minas-tirith | 49 | 0 | 1 |
| Mac and meph, Mac and minas-tirith, meph and rivendell, minas-tirith and rivendell | 48 | 1 (seed 13, label at line 695) | 1 |

- **The cross-machine mismatch rate is 0 for the game.** Seed 13's
  protection keyword is ordered nondeterministically within a single
  machine too, so it is not a machine effect.
- **No pinning to a node is needed.** The design rule "pair arms on the
  same node" is unnecessary, though keeping both arms on one worker costs
  nothing.

## Speed and heat on one mini (minas-tirith, AI_TIMEOUT 300)

| Workers | Games/h | Game s median | p90 | Wall s median | Pkg °C median / max | Throttle events | Min MemAvailable |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 2 | 49 | 67 | 240 | 79 | 73 / 80 | 0 | 17.2 GB |
| 4 | 75 | 96 | 336 | 115 | 80 / 85 | 0 | 15.2 GB |
| 5 | 80 | 113 | 406 | 129 | 81 / 85 | 0 | 14.0 GB |
| 6 | 82 | 138 | 485 | 159 | 81 / 84 | 0 | 13.2 GB |

- meph and rivendell at 2 workers matched minas-tirith: 48 games an hour,
  game median 67 to 71 s. meph ran hottest, peaking at 85 °C.
- **Why throughput stops at 4.** A game uses a little over one core,
  because the AI evaluates on its own thread. JVM start and card loading
  also burn several cores for a few seconds per game.
  - Going from 4 to 6 workers adds 9% throughput, while the median game
    time rises 44% and clock censoring rises.
- **A mini's throughput is about three quarters of the M1's** at the same
  worker count (75 against 98 games an hour at 4 workers). A single game
  runs as fast as on the Mac.

## Stock deadline for contrast (AI_TIMEOUT 5, 4 workers, minas-tirith)

| | Result |
| --- | --- |
| Identical pairs | 33 of 50 (66%) |
| Runs that printed an AI timeout | 28 of 100 |
| Pairs free of printed timeouts that diverged | 2 of 34 (seed 13 label; seed 17, silent expiry) |
| Games/h | 81 |

Stock deadlines are worse on the minis than on the Mac (76% at 4 workers),
as expected from slower cores. The phase 3 harness's 300 s deadline and
its censoring on any expiry are required, not optional.

## For `plan-reduce`

- **Workers.** Run 4 per mini, which leaves 2 cores per node for the guests,
  and pin them with a cpuset.
  - At 4 JVMs of 1.5 GB, a worker CT needs about 8 GB.
- **Pairing.** Cross-node A-vs-A is expected to match. Use the 5% canaries
  to confirm it at scale rather than assuming it.
- **The overnight baseline is out of reach.** The exit target, "a
  5,000-game baseline overnight", needs about 450 to 500 games an hour.
  Options:
  - Accept a day-long baseline.
  - Add a fourth mini: the office box, the same i5-10500T, giving about
    300 to 350 games an hour.
  - Burst to the cloud (`cloud-burst`).
- **Wall clock.** Size it for 4-worker game times (p90 336 s, max at the
  900 s clock) and rely on the turn limit for the real cap.

## Data

- Raw logs, results and samples were copied to the Mac at
  `~/.local/share/deck-tuner/runs/homelab-bench-2026-12-13/` (not in git).
  They are labelled `<node>-j<N>-t<deadline>`, plus `<node>-sanity`.
- The node directories (`/root/deck-tuner-bench`) were removed after the
  copy.
