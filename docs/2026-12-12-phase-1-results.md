# Phase 1 results: repeatability and speed on the Mac

Task `prove-repeatability`, plan `plans/2026-12-12-phase-1.md` steps 1-4.
The pilot audit is `docs/2026-12-12-pilot-audit.md`. The homelab half
(across nodes, 4/5/6 workers on an i5-10500T) is task `homelab-bench`.

## Bottom line

- **Stock `sim` is not repeatable enough**: 82% of same-seed pairs give the
  same game log at 2 workers on the Mac, 76% at 4. The cause is Forge's
  5 s wall-clock AI decision deadline (`Game.AI_TIMEOUT`), which fires
  under load, sometimes without printing anything.
- **Raising the deadline fixes it.** With `AI_TIMEOUT` at 300 s (a
  throwaway probe, `tools/phase1/probe/SimProbe.java`), 4 workers: every
  pair that stayed inside the wall clocks played the identical game (49 of
  49); 48 of 50 logs are byte-identical, one differs only in a log label
  and one pair hit the 900 s clock. The phase 3 harness sets the field;
  same-seed pairing stands.
- **Speed on the M1**: about 100 games an hour whatever the worker count
  (96 at 2, 108 at 4, 98 with the raised deadline); game time median 42 to
  74 s, p90 140 to 273 s. Raising the deadline cost about 10% throughput.
- **Size**: 126 KB of text log per game; the phase 3 event format must be
  smaller (budget 30 KB).
- Not measured here: the minis, cross-machine repeatability and the safe
  worker count (`homelab-bench`).

## Setup

- Forge 2.0.16 (`forge-installer-2.0.16.tar.bz2`, sha256
  `feb1338c…15d0`, matches the release digest; `build.txt` 2026-11-11
  01:23:23), unpacked at `~/.local/share/deck-tuner/forge-2.0.16/`.
- Homebrew `openjdk@17` 17.0.21.1, `-Xmx2g` (`1536m` at `-j 4`),
  `-Djava.awt.headless=true -Dfile.encoding=UTF-8`.
- Apple M1 (4 performance + 4 efficiency cores), 8 GB.
- Pod in seat order: `the-council-of-four`, `animar-soul-of-elements`,
  `pantlaza-sun-favored`, `extus-oriq-overlord`. Default AI profile, `-mc`
  off, `-c 600`, `-n 1`, one fresh JVM per game.
- `tools/phase1/repeat.py` runs every seed twice (all `a` runs, then all
  `b` runs, so a pair never shares a load moment) and compares the game
  log only: Forge prints the log after the game ends, so the lines above
  the first `Mulligan:` are diagnostics written during play. The
  `Match Duration` and `ended in N ms` wall-clock numbers are blanked.

## Repeatability, stock `sim`

| Run | Workers | Identical game logs | Differ only in a log label | Diverged | Runs with a printed AI timeout |
| --- | --- | --- | --- | --- | --- |
| `smoke-42` | 1 | 1/1 | 0 | 0 | 0/2 |
| `mac-j2` | 2 | 41/50 (82%) | 2 | 7 | 9/100 |
| `mac-j4` | 4 | 38/50 (76%) | 2 | 10 | 11/100 |

- **Every pair with a printed AI decision timeout diverged** (6 of 6 seeds
  at `-j 2`, 6 of 6 at `-j 4`). The timeout is `Game.AI_TIMEOUT`, 5 s of
  wall clock per AI "thinking session"
  (`forge-game/.../Game.java:102`, `public int AI_TIMEOUT = 5`).
- **Some timeouts are silent.** `AiController` catches
  `AITimeoutTracker.Expired` and plays whatever it had approved so far,
  printing nothing. That explains the timeout-free pairs that diverged
  (1 at `-j 2`, 4 at `-j 4`); the count grows with load, as a wall-clock
  cause should.
- **Log-label noise.** Seeds 13 and 44 differ, at both worker counts (and
  seed 13 again in the probe), only in which
  of Animar's two protection keywords a `Replacement Effect: Protection
  from …` line names; the games are otherwise identical. Phase 3 records
  events, not this text, but should hash a canonical form if it logs the
  keyword.
- Every AI deadline in `AiController` is computed from
  `game.getAITimeout()`, and `AI_TIMEOUT` is a public mutable field of
  each `Game`, so a harness can raise it per game before
  `match.startGame(game)`.

## Repeatability with the AI deadline raised (probe)

`tools/phase1/probe/SimProbe.java` is stock `SimulateMatch`'s
single-game path with one change: `game.AI_TIMEOUT` set from the command
line. It installs the desktop GUI interface as `forge.view.Main` does but
skips Sentry. Built with `javac -cp <forge jar>`; `repeat.py
--probe-classes DIR --ai-timeout N` runs it in place of stock `sim`. At
`AI_TIMEOUT=5` it reproduces stock `sim`'s seed 42 game line for line.

Run `probe-j4-t300`: seeds 1-50, two runs each, 4 workers, `-Xmx1536m`,
`AI_TIMEOUT=300`, game clock 900 s.

| Result | Pairs |
| --- | --- |
| Byte-identical game logs | 48 |
| Identical game, protection label differs (seed 13) | 1 |
| Hit a wall clock (seed 45) | 1 |
| Diverged otherwise | 0 |

- Seed 45: both runs reach the same position about 15 minutes in, then
  one AI decision in Council's second main phase runs past 5 minutes. In
  run `a` the 900 s game clock fires first; in run `b` the 300 s AI
  deadline fires first and the game goes on. The design drops pairs that
  hit a wall clock; with that rule, 49 of 49 comparable pairs play the
  same game.
- When the game clock stops a game, stock Forge scores it badly: every
  player gets a "has won because all opponents have lost" line and the
  match result names a winner (Animar here). The harness must record a
  clock stop as censored, never read a winner from it.
- A finite deadline can still expire silently, so the harness must detect
  any expiry (a deadline hit inside `AITimeoutTracker`) and mark that game
  censored, the same as a clock stop.
- Speed with the raised deadline: game time median 72 s, p90 231 s, 98
  games an hour at 4 workers, against 108 stock.

## Speed and size

| Run | Workers | Game s median | p90 | max | Wall s median | Games / hour | Log KB median | max |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `smoke-42` | 1 | 13.2 | - | - | 19.0 | - | 68 | 68 |
| `mac-j2` | 2 | 42 | 140 | 366 | 48 | 96 | 126 | 282 |
| `mac-j4` | 4 | 74 | 273 | 600 (2 clock draws) | 85 | 108 | 126 | 276 |
| `probe-j4-t300` | 4 | 72 | 231 | 900 (1 clock stop) | 83 | 98 | 126 | 276 |

- JVM start and card loading add about 6 s per game. Games per hour is measured over the whole run (100 games, first start to last finish), so the long tail counts.
- The M1 gains little past 2 workers (four performance cores, and each
  game uses more than one core at times: the AI evaluates on its own
  thread). Mac numbers say nothing about the i5-10500T minis;
  `homelab-bench` measures those.
- Raw text logs are 126 KB per game, four times the 30 KB event budget
  the design sets for phase 3; they are not the format to keep.
- Games run 12 rounds at the median (21 max). Long tails are real: p90 is
  three times the median.

## Other findings

- The probe is Java outside `sim`/`preflight`, against the repo
  convention; it is phase 1 throwaway and phase 3 replaces it.
- **Sentry.** `forge.view.Main` initialises Sentry crash reporting with a
  hard-coded DSN (`sentry.asgardsrealm.net`) before running `sim`, so
  stock `sim` can send crash reports off the machine. The phase 3 harness
  calls Forge directly and skips it; the probe does the same.
- Headless start needs `GuiBase.setInterface(new GuiDesktop())` before
  `FModel.initialize` (otherwise `ForgeConstants` fails to initialise).
- One card script warning: `SVar 'NumTimes' not found … (Tranquil
  Frillback)`.
- AI "default implementation … used by" warnings name cards whose AI
  logic falls back to a generic choice (Pantlaza, Extus, The Council of
  Four, Lethal Scheme, Ripples of Potential). They are diagnostics, not
  game events.

## Against the exit criteria

| Exit criterion | Result |
| --- | --- |
| Same seed gives the same log in >= 99% of pairs | Stock `sim`: no (82% at 2 workers, 76% at 4). With `AI_TIMEOUT` raised: yes for the game (49 of 49 comparable pairs); 98% byte-identical text, the gap being a log label. |
| Seconds per game measured | Yes, on the M1 (above). The minis: `homelab-bench`. |
| Log size measured | Yes: 126 KB median, 282 KB max (text). |
| Across the three minis, safe workers per mini | Not run: `homelab-bench`, needs approval (live nodes). |

Requirements this adds to phase 3 (`sim-harness`):

1. Set `game.AI_TIMEOUT` high (300 s worked) on every game before
   `match.startGame`.
2. Mark a game censored when the game clock stops it or any AI deadline
   expires; never take a winner from a clock-stopped game.
3. Skip `forge.view.Main` (and its Sentry init): install
   `GuiBase.setInterface(new GuiDesktop())` and call `FModel.initialize`
   directly.
4. Keep any keyword text that Forge orders nondeterministically (for
   example protection colours) out of the event hash, or sort it.
