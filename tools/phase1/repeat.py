#!/usr/bin/env -S uv run --script
# /// script
# requires-python = ">=3.12"
# dependencies = []
# ///
"""Run Forge Commander simulations multiple times per seed and compare logs."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import shutil
import socket
import statistics
import subprocess
import sys
import time
from collections import Counter, defaultdict
from concurrent.futures import ThreadPoolExecutor, as_completed
from datetime import UTC, datetime
from pathlib import Path
from typing import Any

JAR_GLOB = "forge-gui-desktop-*-jar-with-dependencies.jar"
TIMEOUT_MARKER = "Stopping slow match as draw"
AI_TIMEOUT_MARKER = "java.util.concurrent.TimeoutException"
DURATION_RE = re.compile(r"^(Game Outcome: Match Duration ).*$")

WIN_RE = re.compile(r"Game Result: Game \d+ ended in (\d+) ms\.\s+(.+?) has won!")
DRAW_RE = re.compile(r"Game Result: Game \d+ ended in a Draw!\s+Took (\d+) ms\.")
WIN_NORM_RE = re.compile(r"(Game Result: Game \d+ ended in )\d+( ms\.)")
DRAW_NORM_RE = re.compile(r"(Game Result: Game \d+ ended in a Draw!\s+Took )\d+( ms\.)")
TURN_RE = re.compile(r"^(?:Turn: )?Turn (\d+)\b")
UNSUPPORTED_RE = re.compile(r"unsupported|could not load|not found", re.IGNORECASE)
SEED_RANGE_RE = re.compile(r"^(\d+)-(\d+)$")
SEED_SINGLE_RE = re.compile(r"^(\d+)$")


def parse_seeds(spec: str) -> list[int]:
    """Parse seed specs like '42', '1-50', or '1,5,9-12' into ordered unique ints."""
    seeds: list[int] = []
    seen: set[int] = set()
    parts = [part.strip() for part in spec.split(",")]
    if not parts or any(not part for part in parts):
        raise ValueError(f"invalid seed specification: {spec!r}")

    for part in parts:
        if match := SEED_SINGLE_RE.match(part):
            val = int(match.group(1))
            if val not in seen:
                seen.add(val)
                seeds.append(val)
        elif match := SEED_RANGE_RE.match(part):
            start, end = int(match.group(1)), int(match.group(2))
            if start > end:
                raise ValueError(f"invalid seed range (start > end): {part!r}")
            for val in range(start, end + 1):
                if val not in seen:
                    seen.add(val)
                    seeds.append(val)
        else:
            raise ValueError(f"invalid seed token: {part!r}")

    if not seeds:
        raise ValueError(f"no seeds parsed from: {spec!r}")
    return seeds


def make_run_labels(runs: int) -> list[str]:
    """Return run labels 'a', 'b', 'c', ..."""
    if runs < 1:
        raise ValueError(f"runs must be >= 1, got {runs}")
    return [chr(ord("a") + i) if i < 26 else f"r{i + 1}" for i in range(runs)]


def build_schedule(seeds: list[int], runs: int) -> list[tuple[int, str]]:
    """Order work as all 'a' runs, then all 'b' runs, etc."""
    labels = make_run_labels(runs)
    return [(seed, label) for label in labels for seed in seeds]


def resolve_jar(forge_dir: Path, jar_arg: str | None) -> Path:
    """Locate the Forge jar inside forge_dir or validate an explicit --jar."""
    if jar_arg is not None:
        candidate = Path(jar_arg)
        if not candidate.is_absolute():
            candidate = forge_dir / candidate
        if not candidate.is_file():
            raise FileNotFoundError(f"Forge jar not found: {candidate}")
        return candidate.resolve()

    matches = sorted(forge_dir.glob(JAR_GLOB))
    if not matches:
        raise FileNotFoundError(f"no jar matching {JAR_GLOB!r} in {forge_dir}")
    if len(matches) > 1:
        names = ", ".join(m.name for m in matches)
        raise ValueError(
            f"multiple jars match {JAR_GLOB!r} in {forge_dir}: {names}; pass --jar"
        )
    return matches[0].resolve()


def resolve_java(java_arg: str) -> str:
    """Resolve a java binary path so it works reliably when cwd changes."""
    candidate = Path(java_arg)
    if candidate.exists():
        return str(candidate.resolve())
    found = shutil.which(java_arg)
    if found is not None:
        return found
    return java_arg


def build_game_cmd(
    *,
    java_path: str,
    xmx: str,
    jar_path: Path,
    decks: list[str],
    deck_dir: Path,
    seed: int,
    clock: int,
    probe_classes: Path | None = None,
    ai_timeout: int = 5,
) -> list[str]:
    """Build the Forge simulator command line for one seeded game.

    With probe_classes, run tools/phase1/probe/SimProbe (stock sim's game path
    with Game.AI_TIMEOUT set to ai_timeout) instead of the stock `sim` command.
    """
    deck_names = [Path(d).name for d in decks]
    if probe_classes is not None:
        return [
            java_path,
            f"-Xmx{xmx}",
            "-Djava.awt.headless=true",
            "-Dfile.encoding=UTF-8",
            "-cp",
            f"{jar_path}{os.pathsep}{probe_classes.resolve()}",
            "SimProbe",
            str(ai_timeout),
            str(seed),
            str(clock),
            *(str((deck_dir / name).resolve()) for name in deck_names),
        ]
    return [
        java_path,
        f"-Xmx{xmx}",
        "-Djava.awt.headless=true",
        "-Dfile.encoding=UTF-8",
        "-jar",
        str(jar_path),
        "sim",
        "-d",
        *deck_names,
        "-D",
        str(deck_dir.resolve()),
        "-f",
        "Commander",
        "-n",
        "1",
        "-s",
        str(seed),
        "-c",
        str(clock),
    ]


def normalise_log(text: str) -> str:
    """Keep only the game log and blank out its wall-clock numbers.

    Forge prints the game log after the game ends, so everything before the
    first `Mulligan:` line is startup noise and diagnostics written during play
    (AI warnings, AI decision-timeout stack traces). Without a `Mulligan:` line
    the text from `Simulation mode` on is kept.
    """
    lines = text.splitlines()
    start_idx = 0
    for marker in ("Mulligan:", "Simulation mode"):
        idx = next((i for i, line in enumerate(lines) if line.startswith(marker)), None)
        if idx is not None:
            start_idx = idx
            break
    kept = lines[start_idx:]
    normalised = [
        DURATION_RE.sub(
            r"\g<1>N",
            DRAW_NORM_RE.sub(r"\g<1>N\2", WIN_NORM_RE.sub(r"\g<1>N\2", line)),
        )
        for line in kept
    ]
    if not normalised:
        return ""
    return "\n".join(normalised) + "\n"


def parse_log(text: str) -> dict[str, Any]:
    """Tolerantly parse game metrics and normalised sha256 from a Forge log."""
    game_ms: int | None = None
    winner: str | None = None
    turns: int | None = None
    timeout = TIMEOUT_MARKER in text
    ai_timeouts = text.count(AI_TIMEOUT_MARKER)
    unsupported: list[str] = []
    seen_unsupported: set[str] = set()

    for line in text.splitlines():
        if match := WIN_RE.search(line):
            game_ms = int(match.group(1))
            winner = match.group(2).strip()
        elif match := DRAW_RE.search(line):
            game_ms = int(match.group(1))
            winner = "draw"

        if match := TURN_RE.match(line):
            turn_num = int(match.group(1))
            turns = turn_num if turns is None else max(turns, turn_num)

        if UNSUPPORTED_RE.search(line):
            stripped = line.strip()
            if stripped and stripped not in seen_unsupported and len(unsupported) < 50:
                seen_unsupported.add(stripped)
                unsupported.append(stripped)

    normalised = normalise_log(text)
    sha256 = hashlib.sha256(normalised.encode("utf-8")).hexdigest()
    return {
        "game_ms": game_ms,
        "winner": winner,
        "turns": turns,
        "timeout": timeout,
        "ai_timeouts": ai_timeouts,
        "unsupported": unsupported,
        "sha256": sha256,
    }


def first_diff_line(text_a: str, text_b: str) -> tuple[int, str | None, str | None] | None:
    """Return 1-based line number and differing lines between two normalised logs."""
    lines_a = text_a.splitlines()
    lines_b = text_b.splitlines()
    max_len = max(len(lines_a), len(lines_b))
    for idx in range(max_len):
        line_a = lines_a[idx] if idx < len(lines_a) else None
        line_b = lines_b[idx] if idx < len(lines_b) else None
        if line_a != line_b:
            return idx + 1, line_a, line_b
    return None


def percentile(vals: list[float], pct: float) -> float | None:
    """Compute linear-interpolated percentile (0-100) over non-empty values."""
    if not vals:
        return None
    ordered = sorted(vals)
    if len(ordered) == 1:
        return float(ordered[0])
    pos = (len(ordered) - 1) * (pct / 100.0)
    lo = int(pos)
    hi = min(lo + 1, len(ordered) - 1)
    frac = pos - lo
    return float(ordered[lo] + frac * (ordered[hi] - ordered[lo]))


def _get_java_version(java_path: str) -> str:
    try:
        proc = subprocess.run(
            [java_path, "-version"],
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
            errors="replace",
            check=False,
        )
        return proc.stdout.strip()
    except OSError as exc:
        return f"error running {java_path} -version: {exc}"


def _run_one(
    *,
    seed: int,
    run_label: str,
    cmd: list[str],
    forge_dir: Path,
    run_dir: Path,
) -> dict[str, Any]:
    started_at = datetime.now(UTC).isoformat()
    t0 = time.monotonic()
    proc = subprocess.run(
        cmd,
        cwd=forge_dir,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        check=False,
    )
    wall_s = round(time.monotonic() - t0, 4)

    raw_bytes = proc.stdout
    log_path = run_dir / f"{seed}-{run_label}.log"
    log_path.write_bytes(raw_bytes)

    text = raw_bytes.decode("utf-8", errors="replace")
    parsed = parse_log(text)
    return {
        "seed": seed,
        "run": run_label,
        "exit_code": proc.returncode,
        "wall_s": wall_s,
        "game_ms": parsed["game_ms"],
        "log_bytes": len(raw_bytes),
        "winner": parsed["winner"],
        "turns": parsed["turns"],
        "timeout": parsed["timeout"],
        "ai_timeouts": parsed["ai_timeouts"],
        "sha256": parsed["sha256"],
        "unsupported": parsed["unsupported"],
        "cmd": cmd,
        "started_at": started_at,
    }


def cmd_run(args: argparse.Namespace) -> int:
    forge_dir = Path(args.forge_dir).resolve()
    deck_dir = Path(args.deck_dir).resolve()
    if not forge_dir.is_dir():
        print(f"error: forge dir does not exist: {forge_dir}", file=sys.stderr)
        return 1
    if not deck_dir.is_dir():
        print(f"error: deck dir does not exist: {deck_dir}", file=sys.stderr)
        return 1

    try:
        jar_path = resolve_jar(forge_dir, args.jar)
        seeds = parse_seeds(args.seeds)
        schedule = build_schedule(seeds, args.runs)
    except (OSError, ValueError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1

    if args.jobs < 1:
        print(f"error: -j/--jobs must be >= 1, got {args.jobs}", file=sys.stderr)
        return 1

    java_path = resolve_java(args.java)
    run_dir = Path(args.runs_dir) / args.label
    if (run_dir / "results.jsonl").exists():
        print(f"error: {run_dir} already has results; pick a new --label", file=sys.stderr)
        return 1
    run_dir.mkdir(parents=True, exist_ok=True)

    meta = {
        "args": {
            "forge_dir": str(forge_dir),
            "java": args.java,
            "jar": args.jar,
            "deck_dir": str(deck_dir),
            "decks": list(args.decks),
            "seeds": args.seeds,
            "runs": args.runs,
            "jobs": args.jobs,
            "clock": args.clock,
            "xmx": args.xmx,
            "probe_classes": args.probe_classes,
            "ai_timeout": args.ai_timeout if args.probe_classes else None,
            "label": args.label,
            "runs_dir": str(args.runs_dir),
        },
        "java": java_path,
        "jar": jar_path.name,
        "java_version": _get_java_version(java_path),
        "hostname": socket.gethostname(),
        "cpu_count": os.cpu_count(),
        "started_at": datetime.now(UTC).isoformat(),
    }
    (run_dir / "meta.json").write_text(
        json.dumps(meta, indent=2) + "\n", encoding="utf-8"
    )

    results_path = run_dir / "results.jsonl"
    total = len(schedule)
    completed = 0

    with ThreadPoolExecutor(max_workers=args.jobs) as pool:
        futures = [
            pool.submit(
                _run_one,
                seed=seed,
                run_label=run_label,
                cmd=build_game_cmd(
                    java_path=java_path,
                    xmx=args.xmx,
                    jar_path=jar_path,
                    decks=args.decks,
                    deck_dir=deck_dir,
                    seed=seed,
                    clock=args.clock,
                    probe_classes=Path(args.probe_classes) if args.probe_classes else None,
                    ai_timeout=args.ai_timeout,
                ),
                forge_dir=forge_dir,
                run_dir=run_dir,
            )
            for seed, run_label in schedule
        ]
        with results_path.open("a", encoding="utf-8") as out_file:
            for future in as_completed(futures):
                record = future.result()
                out_file.write(json.dumps(record) + "\n")
                out_file.flush()
                completed += 1
                print(
                    f"[{completed}/{total}] seed={record['seed']} run={record['run']} "
                    f"exit={record['exit_code']} winner={record['winner']} "
                    f"wall={record['wall_s']:.2f}s"
                )
    return 0


def compute_summary(run_dir: Path) -> dict[str, Any]:
    """Compute summary statistics and mismatch diffs for a run directory."""
    results_path = run_dir / "results.jsonl"
    if not results_path.is_file():
        raise FileNotFoundError(f"results file not found: {results_path}")

    records: list[dict[str, Any]] = []
    for raw_line in results_path.read_text(encoding="utf-8").splitlines():
        line = raw_line.strip()
        if line:
            records.append(json.loads(line))

    # Re-parse saved logs so results always reflect the current normaliser.
    for rec in records:
        log_path = run_dir / f"{rec['seed']}-{rec['run']}.log"
        if log_path.is_file():
            parsed = parse_log(log_path.read_text(encoding="utf-8", errors="replace"))
            rec["sha256"] = parsed["sha256"]
            rec["ai_timeouts"] = parsed["ai_timeouts"]

    by_seed: dict[int, list[dict[str, Any]]] = defaultdict(list)
    for rec in records:
        by_seed[int(rec["seed"])].append(rec)

    pairs_compared = 0
    matching_pairs = 0
    clean_pairs = 0
    clean_matching = 0
    mismatching_seeds: list[int] = []
    mismatches: list[dict[str, Any]] = []

    for seed in sorted(by_seed):
        seed_runs = sorted(by_seed[seed], key=lambda r: str(r["run"]))
        if len(seed_runs) < 2:
            continue
        pairs_compared += 1
        hashes = {r["sha256"] for r in seed_runs}
        clean = all(not r.get("ai_timeouts") for r in seed_runs)
        clean_pairs += clean
        if len(hashes) == 1:
            matching_pairs += 1
            clean_matching += clean
        else:
            mismatching_seeds.append(seed)
            base = seed_runs[0]
            other = next(r for r in seed_runs[1:] if r["sha256"] != base["sha256"])
            log_a_path = run_dir / f"{seed}-{base['run']}.log"
            log_b_path = run_dir / f"{seed}-{other['run']}.log"
            diff_entry: dict[str, Any] = {
                "seed": seed,
                "run_a": base["run"],
                "run_b": other["run"],
                "ai_timeouts": [r.get("ai_timeouts") for r in seed_runs],
                "line_number": None,
                "line_a": None,
                "line_b": None,
            }
            if log_a_path.is_file() and log_b_path.is_file():
                norm_a = normalise_log(
                    log_a_path.read_text(encoding="utf-8", errors="replace")
                )
                norm_b = normalise_log(
                    log_b_path.read_text(encoding="utf-8", errors="replace")
                )
                diff = first_diff_line(norm_a, norm_b)
                if diff is not None:
                    line_no, line_a, line_b = diff
                    diff_entry["line_number"] = line_no
                    diff_entry["line_a"] = line_a
                    diff_entry["line_b"] = line_b
            mismatches.append(diff_entry)

    mismatch_rate = (
        len(mismatching_seeds) / pairs_compared if pairs_compared > 0 else 0.0
    )

    wall_vals = [float(r["wall_s"]) for r in records if r.get("wall_s") is not None]
    game_s_vals = [
        float(r["game_ms"]) / 1000.0 for r in records if r.get("game_ms") is not None
    ]
    log_byte_vals = [
        int(r["log_bytes"]) for r in records if r.get("log_bytes") is not None
    ]

    timeouts = sum(1 for r in records if r.get("timeout"))
    draws = sum(1 for r in records if r.get("winner") == "draw")
    nonzero_exits = sum(1 for r in records if r.get("exit_code", 0) != 0)

    win_counter: Counter[str] = Counter()
    for r in records:
        winner = r.get("winner")
        if winner and winner != "draw":
            win_counter[str(winner)] += 1

    unsupported_union: set[str] = set()
    for r in records:
        for line in r.get("unsupported") or []:
            unsupported_union.add(str(line))

    return {
        "total_runs": len(records),
        "pairs_compared": pairs_compared,
        "matching_pairs": matching_pairs,
        "mismatch_rate": mismatch_rate,
        "mismatching_seeds": mismatching_seeds,
        "mismatches": mismatches,
        "pairs_without_ai_timeouts": clean_pairs,
        "matching_pairs_without_ai_timeouts": clean_matching,
        "runs_with_ai_timeouts": sum(1 for r in records if r.get("ai_timeouts")),
        "wall_s": {
            "median": statistics.median(wall_vals) if wall_vals else None,
            "p90": percentile(wall_vals, 90),
            "max": max(wall_vals) if wall_vals else None,
        },
        "game_s": {
            "median": statistics.median(game_s_vals) if game_s_vals else None,
            "p90": percentile(game_s_vals, 90),
            "max": max(game_s_vals) if game_s_vals else None,
        },
        "log_bytes": {
            "median": statistics.median(log_byte_vals) if log_byte_vals else None,
            "max": max(log_byte_vals) if log_byte_vals else None,
        },
        "timeouts": timeouts,
        "draws": draws,
        "nonzero_exit_codes": nonzero_exits,
        "win_counts": dict(sorted(win_counter.items())),
        "unsupported": sorted(unsupported_union),
    }


def _fmt_num(val: float | None, suffix: str = "") -> str:
    if val is None:
        return "n/a"
    if isinstance(val, float):
        return f"{val:.3f}{suffix}"
    return f"{val}{suffix}"


def format_summary(summary: dict[str, Any]) -> str:
    """Format a summary dictionary into human-readable lines."""
    lines = [
        f"Pairs compared: {summary['pairs_compared']}",
        f"Matching pairs: {summary['matching_pairs']}",
        f"Mismatch rate:  {summary['mismatch_rate']:.1%}",
        f"Mismatching seeds: {summary['mismatching_seeds']}",
        (
            f"Pairs with no AI decision timeout: {summary['pairs_without_ai_timeouts']}, "
            f"matching {summary['matching_pairs_without_ai_timeouts']}; "
            f"runs with AI timeouts: {summary['runs_with_ai_timeouts']}"
        ),
    ]
    for item in summary["mismatches"]:
        lines.append(
            f"  seed {item['seed']} ({item['run_a']} vs {item['run_b']}) "
            f"ai_timeouts {item['ai_timeouts']} first diff at line {item['line_number']}:"
        )
        lines.append(f"    {item['run_a']}: {item['line_a']}")
        lines.append(f"    {item['run_b']}: {item['line_b']}")

    w = summary["wall_s"]
    g = summary["game_s"]
    b = summary["log_bytes"]
    lines.extend(
        [
            (
                f"Wall time (s):  median={_fmt_num(w['median'])} "
                f"p90={_fmt_num(w['p90'])} max={_fmt_num(w['max'])}"
            ),
            (
                f"Game time (s):  median={_fmt_num(g['median'])} "
                f"p90={_fmt_num(g['p90'])} max={_fmt_num(g['max'])}"
            ),
            f"Log bytes:      median={_fmt_num(b['median'])} max={_fmt_num(b['max'])}",
            (
                f"Timeouts: {summary['timeouts']}  Draws: {summary['draws']}  "
                f"Non-zero exits: {summary['nonzero_exit_codes']}"
            ),
            "Win counts:",
        ]
    )
    if summary["win_counts"]:
        for winner, count in summary["win_counts"].items():
            lines.append(f"  {winner}: {count}")
    else:
        lines.append("  (none)")

    lines.append(f"Unsupported lines ({len(summary['unsupported'])}):")
    for line in summary["unsupported"]:
        lines.append(f"  {line}")
    return "\n".join(lines)


def cmd_summary(args: argparse.Namespace) -> int:
    run_dir = Path(args.runs_dir) / args.label
    try:
        summary = compute_summary(run_dir)
    except (OSError, ValueError, json.JSONDecodeError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1

    (run_dir / "summary.json").write_text(
        json.dumps(summary, indent=2) + "\n", encoding="utf-8"
    )
    print(format_summary(summary))
    return 0


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Run seeded Forge simulations repeatedly and compare normalised logs."
    )
    sub = parser.add_subparsers(dest="command", required=True)

    run_p = sub.add_parser("run", help="Run Forge simulations for seeds and runs.")
    run_p.add_argument("--forge-dir", required=True, help="Path to Forge directory.")
    run_p.add_argument("--java", required=True, help="Path to java binary.")
    run_p.add_argument("--jar", default=None, help="Override Forge jar filename/path.")
    run_p.add_argument("--deck-dir", required=True, help="Directory holding .dck files.")
    run_p.add_argument(
        "--decks",
        nargs="+",
        required=True,
        help="Deck filenames (4 Commander .dck files).",
    )
    run_p.add_argument(
        "--seeds",
        required=True,
        help="Seed list/ranges, e.g. '42', '1-50', '1,5,9-12'.",
    )
    run_p.add_argument(
        "--runs", type=int, default=2, help="Number of runs per seed (default: 2)."
    )
    run_p.add_argument(
        "-j",
        "--jobs",
        type=int,
        default=2,
        help="Max concurrent JVM processes (default: 2).",
    )
    run_p.add_argument(
        "--clock", type=int, default=600, help="Per-game clock limit in seconds."
    )
    run_p.add_argument("--xmx", default="2g", help="JVM max heap size (default: 2g).")
    run_p.add_argument(
        "--probe-classes",
        default=None,
        help="Directory holding compiled SimProbe.class; runs the probe instead of stock sim.",
    )
    run_p.add_argument(
        "--ai-timeout",
        type=int,
        default=5,
        help="Game.AI_TIMEOUT in seconds for the probe (default: 5, Forge's own).",
    )
    run_p.add_argument("--label", required=True, help="Run label under --runs-dir.")
    run_p.add_argument(
        "--runs-dir", default="runs", help="Base output directory (default: runs)."
    )
    run_p.set_defaults(func=cmd_run)

    sum_p = sub.add_parser("summary", help="Summarize repeatability results for a label.")
    sum_p.add_argument("--label", required=True, help="Run label under --runs-dir.")
    sum_p.add_argument(
        "--runs-dir", default="runs", help="Base output directory (default: runs)."
    )
    sum_p.set_defaults(func=cmd_summary)

    return parser


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)
    return int(args.func(args))


if __name__ == "__main__":
    raise SystemExit(main())
