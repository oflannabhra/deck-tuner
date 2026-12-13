#!/usr/bin/env bash
# Phase 3 exit runs (plans/done/2026-12-12-phase-3.md step 7; results docs/2026-12-13-phase-3-results.md). From the repo root:
#   tools/phase3/exit.sh [OUT_DIR]
# Plays, at -j 4 (one JVM per shard):
#   aa1, aa2  seeds 1-20, the pod, two separate runs     -> A-vs-A on fresh JVMs
#   ab        seeds 1-20, Council with Arcane Signet (slot 2) replaced by Fellwar Stone
#   xpos      one JVM, 50 jobs: seed 42 first and last, seeds 101-148 between
# then writes OUT_DIR/summary.txt. Raw files stay in OUT_DIR (not in git).
set -euo pipefail

OUT=${1:-$HOME/.local/share/deck-tuner/runs/phase3-$(date +%F)}
FORGE_DIR=${FORGE_DIR:-$HOME/.local/share/deck-tuner/forge-2.0.16}
JAVA_HOME=${JAVA_HOME:-/opt/homebrew/opt/openjdk@17}
JOBS=${JOBS:-4}
ROOT=$(pwd)
[ -f "$ROOT/harness/Makefile" ] || { echo "run from the repo root" >&2; exit 2; }
mkdir -p "$OUT"
[ -z "$(ls -A "$OUT")" ] || { echo "$OUT is not empty; pick a fresh directory" >&2; exit 2; }

make build harness >/dev/null
DT="$ROOT/build/deck-tuner"
CP="$FORGE_DIR/forge-gui-desktop-2.0.16-jar-with-dependencies.jar:$ROOT/build/harness/harness.jar"

# Arm B deck: one swap, same slot.
sed 's/^1 Arcane Signet$/1 Fellwar Stone/' decks/the-council-of-four.txt > "$OUT/the-council-of-four-b.txt"
grep -q '^1 Fellwar Stone$' "$OUT/the-council-of-four-b.txt"
"$DT" deck "$OUT/the-council-of-four-b.txt" --base decks/json/the-council-of-four.deck.json \
	--out-json "$OUT/the-council-of-four-b.deck.json" --out-dck "$OUT/the-council-of-four-b.dck" > "$OUT/deck-b.txt"
"$DT" deck diff decks/json/the-council-of-four.deck.json "$OUT/the-council-of-four-b.deck.json" > "$OUT/deck-diff.txt" || true

job() { # job_id seed seat1_deck
	printf '{"schema_version":1,"job_id":"%s","experiment":"phase3","seed":%d,"seats":[{"deck":"%s"},{"deck":"decks/json/animar-soul-of-elements.deck.json"},{"deck":"decks/json/pantlaza-sun-favored.deck.json"},{"deck":"decks/json/extus-oriq-overlord.deck.json"}]}\n' "$1" "$2" "$3"
}
A=decks/json/the-council-of-four.deck.json
B="$OUT/the-council-of-four-b.deck.json"
for run in aa1 aa2 ab; do
	deck=$A; [ "$run" = ab ] && deck=$B
	for shard in 1 2 3 4; do
		for i in 1 2 3 4 5; do job "$run-$(( (shard - 1) * 5 + i ))" $(( (shard - 1) * 5 + i )) "$deck"; done > "$OUT/$run-$shard.jobs.jsonl"
	done
done
{
	job xpos-first 42 "$A"
	for s in $(seq 101 148); do job "xpos-$s" "$s" "$A"; done
	job xpos-last 42 "$A"
} > "$OUT/xpos-1.jobs.jsonl"

# One shard: rerun sim until no job remains (exit 3 = recycle the JVM).
play() {
	local name=$1 rc
	while :; do
		set +e
		"$JAVA_HOME/bin/java" -cp "$CP" decktuner.harness.Main sim --forge-dir "$FORGE_DIR" \
			--jobs "$OUT/$name.jobs.jsonl" --events "$OUT/$name.events.jsonl" --results "$OUT/$name.results.jsonl" \
			--deck-dir "$ROOT" --max-games 100 >> "$OUT/$name.log" 2>&1
		rc=$?
		set -e
		[ $rc -eq 3 ] || break
	done
	echo "$name exit $rc"
}
export -f play
export OUT ROOT CP FORGE_DIR JAVA_HOME
t0=$(date +%s)
printf '%s\n' xpos-1 aa1-1 aa1-2 aa1-3 aa1-4 aa2-1 aa2-2 aa2-3 aa2-4 ab-1 ab-2 ab-3 ab-4 |
	xargs -P "$JOBS" -I{} bash -c 'play {}'
t1=$(date +%s)

for run in aa1 aa2 ab; do
	cat "$OUT/$run"-?.events.jsonl > "$OUT/$run.events.jsonl"
	cat "$OUT/$run"-?.results.jsonl > "$OUT/$run.results.jsonl"
done

{
	echo "phase 3 exit runs, $(date +%F), wall $(( (t1 - t0) / 60 )) min at -j $JOBS"
	echo
	echo "== arm B deck"
	cat "$OUT/deck-diff.txt"
	echo
	echo "== A-vs-A, fresh JVMs (aa1 vs aa2)"
	"$DT" events diff "$OUT/aa1.events.jsonl" "$OUT/aa2.events.jsonl" || true
	echo
	echo "== cross-position (xpos-first is game 1 of the JVM, xpos-last game 50)"
	"$DT" events hash "$OUT/xpos-1.events.jsonl" | grep -E '^xpos-(first|last) '
	grep -hE '"job_id":"xpos-(first|last)"' "$OUT/xpos-1.results.jsonl" | sed -E 's/.*"job_id":"([^"]*)".*"jvm_game_index":([0-9]+).*/\1 jvm_game_index=\2/'
	echo
	echo "== A-vs-B (slot 1.2: Arcane Signet -> Fellwar Stone)"
	"$DT" events diff --slot 1.2 "$OUT/aa1.events.jsonl" "$OUT/ab.events.jsonl" || true
	echo
	echo "== size (uncompressed) and validation"
	"$DT" events check "$OUT/aa1.events.jsonl" "$OUT/aa2.events.jsonl" "$OUT/ab.events.jsonl" "$OUT/xpos-1.events.jsonl" || true
	for f in aa1 ab xpos-1; do
		echo "$f gzip bytes: $(gzip -c "$OUT/$f.events.jsonl" | wc -c | tr -d ' ') for $(grep -c '"k":"game_start"' "$OUT/$f.events.jsonl") games"
	done
	echo
	echo "== results (end reasons, censored, wall time)"
	cat "$OUT"/aa1.results.jsonl "$OUT"/aa2.results.jsonl "$OUT"/ab.results.jsonl "$OUT"/xpos-1.results.jsonl | python3 -c '
import json, statistics, sys, collections
rs = [json.loads(l) for l in sys.stdin if l.strip()]
print("games", len(rs))
print("end_reason", dict(collections.Counter(r.get("end_reason") for r in rs)))
print("censored", dict(collections.Counter(r.get("censor_reason") for r in rs if r.get("censored"))))
w = sorted(r["wall_ms"] / 1000 for r in rs)
print("wall s/game median %.1f p90 %.1f max %.1f" % (statistics.median(w), w[int(0.9 * (len(w) - 1))], w[-1]))
t = sorted(r["turns"] for r in rs if r.get("turns"))
print("turns median", statistics.median(t), "max", t[-1])
'
} > "$OUT/summary.txt"
cat "$OUT/summary.txt"
