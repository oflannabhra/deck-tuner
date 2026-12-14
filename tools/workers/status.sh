#!/usr/bin/env bash
# Progress of a run directory (plans/2026-12-13-phase-4-workers.md step 4).
#
#   status.sh RUN_DIR
#
# Chunks done / total, games done, games per hour over the last hour and
# overall, per host (from each result line's host and end_ms), chunks in
# flight, censored games by reason, ETA. Prints it and writes
# RUN_DIR/status.txt. Reads only files; safe to run while the run goes on.
set -euo pipefail

[ $# -eq 1 ] || { echo "usage: status.sh RUN_DIR" >&2; exit 2; }
cd "$1"
[ -d chunks ] || { echo "status: $1 has no chunks/" >&2; exit 2; }

exp=$(sed -n 's/^EXPERIMENT=//p' run.env 2>/dev/null || true)
chunks=$(ls chunks | wc -l | tr -d ' ')
done_n=$(ls "done" 2>/dev/null | grep -cv '\.tmp$' || true)
jobs=$(wc -l < jobs.jsonl | tr -d ' ')
now=$(date +%s)
# First start of any chunk attempt that still counts (attempts/ excluded).
first=$({ cat logs/*.log 2>/dev/null || true; } | awk '$1 == "==" && $3 == "start" { if (!m || $4 < m) m = $4 } END { print m + 0 }')

inflight=""
for f in chunks/*.jobs.jsonl; do
	c=$(basename "$f" .jobs.jsonl)
	[ -e "done/$c" ] && continue
	[ -f "logs/$c.log" ] || continue
	last=$(grep '^== ' "logs/$c.log" | tail -n 1)
	set -- $last
	[ "${3:-}" = start ] && inflight="$inflight $c@$2"
done

{
	echo "run ${exp:-?} ($(pwd)) at $(date -u +%FT%TZ)"
	{ cat results/*.results.jsonl 2>/dev/null || true; } | awk -v now="$now" -v first="$first" -v jobs="$jobs" \
		-v chunks="$chunks" -v done_n="$done_n" -v inflight="$inflight" '
	function str(k,   re) { re = "\"" k "\":\"[^\"]*\""; if (!match($0, re)) return ""; return substr($0, RSTART + length(k) + 4, RLENGTH - length(k) - 5) }
	function num(k,   re) { re = "\"" k "\":-?[0-9]+"; if (!match($0, re)) return ""; return substr($0, RSTART + length(k) + 3, RLENGTH - length(k) - 3) + 0 }
	NF {
		n++
		h = str("host"); if (h == "") h = "?"
		games[h]++
		e = num("end_ms")
		if (e != "") { e = int(e / 1000); if (e > last) last = e; if (e >= now - 3600) { hour[h]++; hour_all++ } }
		if ($0 ~ /"censored":true/) { cens++; r = str("censor_reason"); if (r == "") r = "?"; reason[r]++ }
	}
	END {
		printf "chunks %d/%d done; games %d/%d (%.1f%%)\n", done_n, chunks, n, jobs, jobs ? 100 * n / jobs : 0
		stop = (n >= jobs && last) ? last : now
		span = (first && stop > first) ? stop - first : 0
		overall = span ? n * 3600 / span : 0
		printf "games/h: last hour %d, overall %.1f over %.1f h\n", hour_all, overall, span / 3600
		for (h in games) printf "  %-14s %6d games, %4d in the last hour\n", h, games[h], hour[h]
		printf "censored %d (%.2f%%)", cens, n ? 100 * cens / n : 0
		for (r in reason) printf "  %s=%d", r, reason[r]
		printf "\n"
		printf "in flight:%s\n", (inflight == "" ? " none" : inflight)
		left = jobs - n
		rate = (span >= 3600 && hour_all) ? hour_all : overall   # a young run has no full hour yet
		if (left <= 0) print "ETA: finished"
		else if (rate > 0) printf "ETA: %.1f h (%d games at %.0f/h)\n", left / rate, left, rate
		else print "ETA: unknown (no games yet)"
	}'
} > status.txt.tmp
mv status.txt.tmp status.txt
cat status.txt
