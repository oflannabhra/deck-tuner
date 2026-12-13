#!/usr/bin/env -S uv run --script
# /// script
# requires-python = ">=3.12"
# dependencies = []
# ///
"""Compare goldfish games on Forge's own deals with the Forge games themselves.

    tools/goldfish/compare_forge.py --db results.sqlite --records deals.records.jsonl \
        --deck the-council-of-four --cmdr-mv 5

--db is a phase 4 `reduce` database (docs/results-sqlite.md); --records is
`goldfish run --deals ... --records` output (docs/goldfish-json.md). Games are
joined on job_id; the deck's seat comes from game_seats. Prints Markdown.
"""

import argparse
import json
import sqlite3
import statistics


def median(xs):
    return statistics.median(xs) if xs else None


def fmt(x):
    if x is None:
        return "-"
    if isinstance(x, float):
        return f"{x:.2f}".rstrip("0").rstrip(".")
    return str(x)


def first_turn(turns, pred, cap):
    """First own turn (1-based) where pred holds, else cap + 1."""
    for i, t in enumerate(turns, start=1):
        if pred(t):
            return i
    return cap + 1


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--db", required=True)
    ap.add_argument("--records", required=True)
    ap.add_argument("--deck", required=True)
    ap.add_argument("--cmdr-mv", type=int, required=True)
    args = ap.parse_args()

    gold = {}
    with open(args.records) as f:
        for line in f:
            r = json.loads(line)
            if r.get("variant", 0) == 0:
                gold[r["job_id"]] = r
    turns_cap = max(len(r["turns"]) for r in gold.values())

    db = sqlite3.connect(args.db)
    forge = {}
    for job_id, seat, mull, cmdr, first_seat in db.execute(
        "select s.job_id, s.seat, s.mulligans, s.cmdr_first_cast_own_turn, g.first_seat "
        "from game_seats s join games g using (job_id) where s.deck = ?",
        (args.deck,),
    ):
        if job_id not in gold:
            continue
        turns = [
            {"lands": l, "mana": m, "castable": c}
            for l, m, c in db.execute(
                "select lands, mana, cmdr_castable from turns where job_id = ? and seat = ? "
                "and own_turn <= ? order by own_turn",
                (job_id, seat, turns_cap),
            )
        ]
        forge[job_id] = {"seat": seat, "mulligans": mull, "cmdr": cmdr, "on_play": first_seat == seat, "turns": turns}

    jobs = sorted(set(gold) & set(forge))
    missing = sorted(set(gold) - set(forge))
    print(f"Deals compared: {len(jobs)} (goldfish deals without a Forge row: {len(missing)})\n")
    agree = sum(gold[j]["on_play"] == forge[j]["on_play"] for j in jobs)
    print(f"On the play agrees in {agree} of {len(jobs)} deals.\n")

    metrics = []

    def at(turns, t, key):
        return turns[t - 1][key] if len(turns) >= t else None

    for t in (3, 5, 7):
        metrics.append((f"lands at main 1, own turn {t}",
                        lambda g, f, t=t: at(g["turns"], t, "lands_main1"),
                        lambda g, f, t=t: at(f["turns"], t, "lands")))
    for t in (3, 5, 7):
        metrics.append((f"mana at main 1, own turn {t}",
                        lambda g, f, t=t: at(g["turns"], t, "mana_main1"),
                        lambda g, f, t=t: at(f["turns"], t, "mana")))
    mv = args.cmdr_mv
    metrics.append((f"first turn with {mv}+ mana at main 1 (no colours)",
                    lambda g, f: first_turn(g["turns"], lambda x: x["mana_main1"] >= mv, turns_cap),
                    lambda g, f: first_turn(f["turns"], lambda x: x["castable"] == 1 or x["mana"] >= mv, turns_cap)))
    metrics.append(("commander first cast, own turn (never = cap + 1)",
                    lambda g, f: g["commander_turn"] if g["commander_turn"] is not None else turns_cap + 1,
                    lambda g, f: f["cmdr"] if f["cmdr"] is not None and f["cmdr"] <= turns_cap else turns_cap + 1))
    metrics.append(("mulligans",
                    lambda g, f: g["mulligans"],
                    lambda g, f: f["mulligans"]))

    def table(subset):
        print("| Measure | Deals | Goldfish median | Forge median | Mean (goldfish - Forge) | Equal | Within 1 |")
        print("| --- | --- | --- | --- | --- | --- | --- |")
        for name, gf, ff in metrics:
            pairs = [(gf(gold[j], forge[j]), ff(gold[j], forge[j])) for j in subset]
            pairs = [(a, b) for a, b in pairs if a is not None and b is not None]
            if not pairs:
                continue
            gs, fs = [a for a, _ in pairs], [b for _, b in pairs]
            diffs = [a - b for a, b in pairs]
            n = len(pairs)
            print(f"| {name} | {n} | {fmt(median(gs))} | {fmt(median(fs))} | {statistics.fmean(diffs):+.2f} "
                  f"| {sum(d == 0 for d in diffs) / n:.0%} | {sum(abs(d) <= 1 for d in diffs) / n:.0%} |")

    table(jobs)
    kept = [j for j in jobs if gold[j]["mulligans"] == 0 and forge[j]["mulligans"] == 0]
    print(f"\nDeals where neither mulliganed ({len(kept)}): both start from the same seven cards.\n")
    table(kept)

    # Forge's own delay: turns between first having the mana and casting.
    delays = []
    for j in jobs:
        f = forge[j]
        first_mana = first_turn(f["turns"], lambda x: x["castable"] == 1, turns_cap)
        cast = f["cmdr"] if f["cmdr"] is not None and f["cmdr"] <= turns_cap else None
        if cast is not None and first_mana <= turns_cap:
            delays.append(cast - first_mana)
    if delays:
        print(f"\nForge: commander cast {statistics.fmean(delays):.2f} turns after `cmdr_castable` first holds "
              f"(median {fmt(median(delays))}; same turn in {sum(d <= 0 for d in delays) / len(delays):.0%} "
              f"of {len(delays)} deals).")
    gdel = []
    for j in jobs:
        g = gold[j]
        first_mana = first_turn(g["turns"], lambda x: x["mana_main1"] >= mv, turns_cap)
        if g["commander_turn"] is not None and first_mana <= turns_cap:
            gdel.append(g["commander_turn"] - first_mana)
    if gdel:
        print(f"Goldfish: commander cast {statistics.fmean(gdel):.2f} turns after {mv}+ mana at main 1 "
              f"(negative: cast off that turn's land drop).")


if __name__ == "__main__":
    main()
