# Phase 4 workers: the 5,000-game baseline on the minis

Task `plan-reduce` (work.yaml). Phase 4's offline half is done
(`plans/done/2026-12-13-phase-4-plan-reduce-core.md`): `plan` writes the
jobs, `reduce` turns events into `results.sqlite`. This half runs those
jobs on the three minis and proves it with one real baseline.

Read first: `docs/2026-12-13-homelab-bench.md` ("Bottom line" and "For
`plan-reduce`"), `docs/jobs-jsonl.md`, `docs/experiment-yaml.md`,
`tools/phase3/exit.sh` (the shard loop this generalises),
`tools/phase4/exit.sh` (the reduce + checks pattern).

## Decisions (Ben, 2026-12-13)

- **Exit is a day, not a night.** Three minis at 4 workers give about
  225-265 games an hour, so 5,000 games take 19-22 h. The exit is "a
  5,000-game baseline completes unattended within 24 h". No office box
  and no cloud burst in this phase (`cloud-burst` stays an idea).
- **Dispatch: GNU parallel over SSH**, chunks of 25 jobs (one JVM each),
  12 slots (`4/:`, `4/forge-2`, `4/forge-3`). parallel gives load
  balancing, retries and a resumable joblog; no daemon, no claim logic.
- **Coordinator: forge-1** (the meph worker), not CT 110. CT 110 hosts
  every repo's sessions and the work board; adding an NFS mount there
  means restarting it, and deck-tuner (maintained, not on the now list)
  should not put load or keys on it. A CT 110 session can still drive a
  run with `ssh forge@forge-1 ...`.
- **Events on a UNAS NFS share** (`deck-tuner`, collaborative), mounted on
  every node at `/mnt/unas/deck-tuner` and bound into each worker CT at
  `/srv/deck-tuner`. Every worker writes straight to the run directory;
  no gather step; events outlive the worker CTs (no backup on those).
- **CT names: forge-1/2/3** on meph, rivendell, minas-tirith.

The CTs, the host mounts and the share are homelab work: task
`forge-workers` in the homelab repo (plan
`plans/2026-12-13-forge-workers.md` there), after Ben creates the share
(`unas-deck-tuner-share`). Steps 1-4 here are offline and do not wait for
them; step 5 onward does.

## Layout on the share

```
/srv/deck-tuner/
  bin/<git-sha>/deck-tuner        linux/amd64, from deploy.sh
  bin/<git-sha>/harness.jar
  bin/<git-sha>/tools/            tools/workers/*.sh
  bin/current -> <git-sha>
  runs/<experiment>/
    experiment.yaml  jobs.jsonl  run.env      (run.env: bin sha, slots, pins)
    decks/json/*.deck.json  decks/gameplans/*.yaml   (copies; jobs' relative paths resolve here)
    chunks/0000.jobs.jsonl ...
    events/0000.jsonl.gz ...      one gzip member per game (harness)
    results/0000.results.jsonl ...
    logs/0000.log ...
    done/0000                     host, start, end; written only on success
    attempts/0000.<ts>/           a chunk's files moved aside before a fresh retry
    joblog                        GNU parallel's
    results.sqlite  checks.txt  status.txt
```

A run directory is self-contained: everything a job names is inside it,
so `reduce` and `sim` both run with the run directory as working directory.

## Steps

1. **`tools/workers/stage.sh EXPERIMENT.yaml OUT_DIR`** (runs on the Mac).
   Builds `deck-tuner`, runs `plan` (package mode needs the Scryfall bulk,
   which lives on the Mac; that is why staging is local), copies every
   deck the jobs name to the same relative path under `OUT_DIR`, copies
   `decks/gameplans/`, splits `jobs.jsonl` into `chunks/NNNN.jobs.jsonl`
   (`split -l 25 -d -a 4`, then rename with the suffix), writes `run.env`.
   Refuses a non-empty `OUT_DIR`. Then `rsync -a OUT_DIR/
   forge@forge-1:/srv/deck-tuner/runs/<experiment>/` when given
   `--push`.
   Verify: on `experiments/smoke.yaml` (16 games), chunk lines sum to the
   job count, `cat chunks/*` equals `jobs.jsonl` byte for byte, every
   `seats[].deck` resolves inside `OUT_DIR`.

2. **`tools/workers/run-chunk.sh RUN_DIR CHUNK`** (runs on a worker).
   Exit 0 at once if `done/CHUNK` exists. If `events/CHUNK.jsonl.gz`
   exists and `gzip -t` fails (a kill mid-member), move the chunk's
   events, results and log to `attempts/CHUNK.<ts>/` and start fresh;
   otherwise resume (the harness skips jobs already in the results file).
   Loop `java ... decktuner.harness.Main sim --deck-dir RUN_DIR` with
   `--max-games 25` until the exit code is not 3, as `make sim` does.
   Java and Forge come from `/opt/deck-tuner/{jdk,forge-2.0.16}`
   (overridable by env for the Mac), `-Xmx1536m
   -Djava.awt.headless=true -Dfile.encoding=UTF-8`. On exit 0 write
   `done/CHUNK` (hostname, start, end, games). Any other exit is passed
   up so parallel retries it.
   Verify on the Mac: a 16-game run dir; `kill -9` the JVM mid-chunk,
   rerun, chunk completes and `reduce` counts 16 distinct games;
   truncate a finished `.gz` by 100 bytes, delete its `done/` marker,
   rerun, the old files land in `attempts/` and the chunk replays whole.

3. **`tools/workers/run.sh RUN_DIR [--slots LIST]`** (coordinator).
   `ls chunks | parallel --sshlogin "$SLOTS" --joblog RUN_DIR/joblog
   --resume-failed --retries 3 --line-buffer --tag
   RUN_DIR/../../bin/current/tools/run-chunk.sh RUN_DIR {}`; the share
   has the same path on every worker, so nothing is transferred. Default
   slots `4/:,4/forge-2,4/forge-3`; `--slots 4/:` for the Mac. Started
   under `systemd-run --user --unit deck-tuner-<experiment>` by a
   `--detach` flag so it survives the SSH session; rerunning the same
   command resumes. Ends by running step 4's status and, if every chunk
   has a `done/` marker, `reduce.sh`.
   Verify on the Mac with `--slots 4/:`: the smoke run completes; a
   second invocation does nothing and exits 0.

4. **`tools/workers/status.sh RUN_DIR` and `tools/workers/reduce.sh
   RUN_DIR`.** Status: chunks done / total, games done (result lines),
   games per hour over the last hour and overall, per host (from `done/`
   and in-flight logs), censored count by reason, ETA; writes
   `status.txt`. Reduce: from `RUN_DIR`, `deck-tuner reduce --jobs
   jobs.jsonl --results results/*.results.jsonl --out results.sqlite
   --gameplan-dir decks/gameplans events/*.jsonl.gz`, then
   `tools/phase4/checks.sql` into `checks.txt` (needs `sqlite3`).
   Also `tools/workers/deploy.sh [HOST]`: refuses a dirty tree, builds
   `GOOS=linux GOARCH=amd64 go build` and `make harness` (Mac JDK 17,
   `--release 17`), copies both plus `tools/workers/` to
   `HOST:/srv/deck-tuner/bin/<sha>/` and repoints `current`.
   Verify: on the smoke run dir, checks pass and `deck_health` has the
   four decks; `go test ./...` still passes.

   *Steps 5 onward wait for homelab `forge-workers`.*

5. **Deploy and smoke on the minis.** `deploy.sh forge-1`; stage
   `experiments/smoke.yaml` with `--push`; `run.sh` on forge-1 with the
   default slots. Verify: all chunks done, each of forge-1/2/3 appears
   in `done/`, checks pass.

6. **Cross-machine replay with the harness.** The bench compared the
   probe; this checks `sim` itself. Stage phase 3's `aa1` jobs (20
   games, seeds 1-20; decks from `git show ef57c6f:decks/json/...` as
   `tools/phase4/exit.sh` does) three times, as `replay-forge-1/2/3`, and
   run each with `--slots 4/:` on that host. Verify: `deck-tuner events
   diff` of each against the Mac's
   `~/.local/share/deck-tuner/runs/phase3-2026-12-13/aa1.events.jsonl`
   shows every uncensored game identical.

7. **Exit run: `experiments/council-base.yaml`.** The pod from STATE,
   seeds `{start: 1, count: 5000}`, `turn_limit_rounds: 30`,
   `clock_sec: 900` (bench: 4-worker p90 336 s; the clock is a backstop,
   the turn limit is the cap), `ai_timeout_sec: 300`. Stage, push, start
   detached in the evening; check `status.sh` the next morning and
   afternoon only. Verify: every chunk done within 24 h of the start
   with no hand-holding (a rerun of `run.sh` counts as hand-holding;
   record it if needed); checks pass; censored rate under 2%.

8. **Read the deck health.** Compare `deck_health` and the turn-6
   numbers with phase 3 (`docs/2026-12-13-phase-4-core-results.md`) and
   the pilot audit: commander turn, lands and mana by turn, mulligan
   rate, how games end, the cards never cast. Differences at 5,000
   games that phase 3's 110 could not show are findings, not failures;
   explain each. Verify: a paragraph per deck saying whether the numbers
   look like the deck.

9. **Record.** `docs/2026-12-XX-phase-4-workers-results.md` (dated the
   day written): throughput per host against the bench estimate, wall
   time, censoring, replay result, deck health. STATE.md: the workers
   ("What exists"), run layout, the measured games/h (replacing the
   estimate). Copy `results.sqlite`, `status.txt` and `checks.txt` to
   `~/.local/share/deck-tuner/runs/council-base-<date>/` on the Mac;
   events stay on the share.

## Exit

`council-base` (5,000 games, one deck) completes unattended within 24 h
on forge-1/2/3, `reduce` checks pass, and its deck-health numbers look
like the deck. The harness plays phase 3's seeds identically on every
mini.

## If it fails

- Slower than the bench: compare per-host games/h with the bench's 75 at
  4 workers; check the CT's effective cpuset and `cpuunits`, and whether
  guests (Jellyfin, Immich ML, HKSV) were busy. A day-long baseline still
  meets the exit at about 210 games/h.
- Replay differs on a mini: diff the first divergent record; suspects are
  the JDK (Temurin there, Homebrew on the Mac, both 17.0.21.1) and NFS
  (a deck file read from the share); rerun from local disk to split them.
- NFS stall (hard mount): workers freeze, nothing corrupts; the run
  resumes when the UNAS returns. A long outage counts against the 24 h.
- A node fails mid-run: its chunks are retried on the other two. If HA
  guests need the room, stop the run (`systemctl --user stop
  deck-tuner-<exp>` on forge-1) and `pct stop` the forge CTs; resume
  later.
