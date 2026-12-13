#!/usr/bin/env -S uv run --script
# /// script
# requires-python = ">=3.12"
# dependencies = []
# ///
"""Per-deck pilot-audit tallies over stock Forge `sim` logs.

Reads every `*.log` in the given directories (one game per log; with
repeat.py's paired runs only run `a` is read, so each seed counts once) and
prints, per deck: wins, commander cast rate and first-cast turn, kept hand
sizes, casts made off its own turn (instant-speed play), cleanup discards,
and deck cards it never cast, played or activated in any game.
"""

from __future__ import annotations

import argparse
import re
import statistics
from collections import Counter, defaultdict
from pathlib import Path

TURN_RE = re.compile(r"^Turn: Turn \d+ \((.+)\)$")
CAST_RE = re.compile(r"^Add To Stack: (Ai\(\d\)-\S+) cast (.+?)(?: targeting \[.*\])?$")
ACT_RE = re.compile(r"^Add To Stack: (Ai\(\d\)-\S+) activated (.+?)(?: targeting \[.*\])?$")
LAND_RE = re.compile(r"^Land: (Ai\(\d\)-\S+) played (.+) \(\d+\)$")
KEEP_RE = re.compile(r"^Mulligan: (Ai\(\d\)-\S+) has kept a hand of (\d+) cards")
DISCARD_RE = re.compile(r"^Discard: (Ai\(\d\)-\S+) discards (.+) \(\d+\)\.$")
WON_RE = re.compile(r"^Game Outcome: (Ai\(\d\)-\S+) has won")
MANA_RE = re.compile(r"^Mana: (.+) \(\d+\) - (.+)$")


def deck_of(player: str) -> str:
    return player.split(")-", 1)[1]


def read_dck(path: Path) -> tuple[list[str], list[str]]:
    commanders: list[str] = []
    main: list[str] = []
    section = None
    for line in path.read_text(encoding="utf-8").splitlines():
        if line.startswith("["):
            section = line.strip("[]").lower()
        elif section in ("commander", "main") and line.strip():
            name = line.split(" ", 1)[1]
            (commanders if section == "commander" else main).append(name)
    return commanders, main


def face_names(name: str) -> set[str]:
    return {name, *(part.strip() for part in name.split(" // "))}


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("dirs", nargs="+", type=Path, help="directories of .log files")
    ap.add_argument("--deck-dir", type=Path, required=True, help="directory of .dck files")
    ap.add_argument("--watch", nargs="*", default=[], help="card names to count uses of")
    args = ap.parse_args()

    logs = sorted(
        p for d in args.dirs for p in d.glob("*.log") if not p.stem.endswith(("-b", "-c"))
    )
    games: Counter[str] = Counter()
    wins: Counter[str] = Counter()
    cmd_cast_games: Counter[str] = Counter()
    cmd_first_turn: dict[str, list[int]] = defaultdict(list)
    kept: dict[str, Counter[int]] = defaultdict(Counter)
    off_turn: dict[str, Counter[str]] = defaultdict(Counter)
    discards: Counter[str] = Counter()
    used: dict[str, set[str]] = defaultdict(set)
    watch: dict[str, Counter[str]] = defaultdict(Counter)
    rounds: list[int] = []

    for log in logs:
        own_turns: Counter[str] = Counter()
        active = None
        cmd_seen: set[str] = set()
        players: set[str] = set()
        for line in log.read_text(encoding="utf-8", errors="replace").splitlines():
            if m := TURN_RE.match(line):
                active = m.group(1)
                own_turns[active] += 1
                players.add(active)
            elif m := KEEP_RE.match(line):
                kept[deck_of(m.group(1))][int(m.group(2))] += 1
                players.add(m.group(1))
            elif m := CAST_RE.match(line):
                p, card = m.groups()
                d = deck_of(p)
                used[d].add(card)
                watch[d][card] += 1
                if p != active:
                    off_turn[d][card] += 1
                cmds, _ = read_dck(args.deck_dir / f"{d}.dck")
                if card in cmds and d not in cmd_seen:
                    cmd_seen.add(d)
                    cmd_first_turn[d].append(own_turns[p])
            elif m := ACT_RE.match(line):
                d = deck_of(m.group(1))
                used[d].add(m.group(2))
                watch[d]["activated " + m.group(2)] += 1
            elif m := LAND_RE.match(line):
                d = deck_of(m.group(1))
                used[d].add(m.group(2))
                watch[d]["played " + m.group(2)] += 1
            elif m := DISCARD_RE.match(line):
                if m.group(1) == active:
                    discards[deck_of(m.group(1))] += 1
            elif m := WON_RE.match(line):
                wins[deck_of(m.group(1))] += 1
            elif (
                (m := MANA_RE.match(line))
                and active
                and any(w in m.group(1) for w in args.watch)
            ):
                # mana abilities carry no owner; credit the active player's deck
                watch[deck_of(active)][f"mana {m.group(1)}: {m.group(2)}"] += 1
        for p in players:
            games[deck_of(p)] += 1
        for d in cmd_seen:
            cmd_cast_games[d] += 1
        if own_turns:
            rounds.append(max(own_turns.values()))

    print(f"games read: {len(logs)}; rounds per game median {statistics.median(rounds) if rounds else 'n/a'}, max {max(rounds) if rounds else 'n/a'}")
    for d in sorted(games):
        n = games[d]
        cmds, main_cards = read_dck(args.deck_dir / f"{d}.dck")
        ft = cmd_first_turn[d]
        print(f"\n== {d}  games {n}  wins {wins[d]} ({wins[d] / n:.0%})")
        print(
            f"  commander cast in {cmd_cast_games[d]}/{n} games; first cast on own turn "
            f"median {statistics.median(ft) if ft else 'n/a'}, range {min(ft) if ft else '-'}-{max(ft) if ft else '-'}"
        )
        print(f"  kept hand sizes: {dict(sorted(kept[d].items(), reverse=True))}")
        print(f"  off-turn casts: {sum(off_turn[d].values())} ({sum(off_turn[d].values()) / n:.1f}/game); top: {off_turn[d].most_common(8)}")
        print(f"  discards on own turn: {discards[d]} ({discards[d] / n:.1f}/game)")
        never = [c for c in main_cards if not (face_names(c) & used[d])]
        print(f"  never cast/played/activated ({len(never)}): {never}")
        for w in args.watch:
            hits = {k: v for k, v in watch[d].items() if w in k}
            if hits or any(w in c for c in main_cards):
                print(f"  watch {w!r}: {hits or 'never used'}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
