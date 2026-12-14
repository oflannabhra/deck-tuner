#!/usr/bin/env bash
# Reduce a run directory and check it (plans/2026-12-13-phase-4-workers.md step 4).
#
#   reduce.sh RUN_DIR
#
# From RUN_DIR (where the jobs' relative deck paths resolve): deck-tuner
# reduce into results.sqlite (added games are kept; rerun after more chunks
# finish; the database is built on local disk, never over NFS, and copied
# back when done), then checks.sql into checks.txt with a pass/fail verdict per
# line and deck_health below. Exit 1 if any check fails.
# deck-tuner: DT_BIN, else beside this script's directory (worker layout),
# else the repo's build/.
set -euo pipefail

[ $# -eq 1 ] || { echo "usage: reduce.sh RUN_DIR" >&2; exit 2; }
here=$(cd "$(dirname "$0")" && pwd -P)
bin=${DT_BIN:-}
if [ -z "$bin" ]; then
	for p in "$here/../deck-tuner" "$here/../../build/deck-tuner"; do [ -x "$p" ] && { bin=$p; break; }; done
fi
[ -n "$bin" ] && [ -x "$bin" ] || { echo "reduce: no deck-tuner binary (set DT_BIN)" >&2; exit 2; }
command -v sqlite3 >/dev/null || { echo "reduce: needs sqlite3" >&2; exit 2; }
cd "$1"

set -- results/*.results.jsonl
[ -e "$1" ] || { echo "reduce: no results yet" >&2; exit 1; }
results=() events=()
for f in results/*.results.jsonl; do results+=(--results "$f"); done
for f in events/*.jsonl.gz; do events+=("$f"); done
jobs=$(wc -l < jobs.jsonl | tr -d ' ')

# SQLite over NFS is slow (15 s for 16 games on forge-1 vs 1 s locally) and
# its locking is unsafe there: build in a local temp dir, copy back after.
tmp=$(mktemp -d "${TMPDIR:-/tmp}/deck-tuner-reduce.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
db=$tmp/results.sqlite
[ ! -f results.sqlite ] || cp results.sqlite "$db"

start=$(date +%s)
"$bin" reduce --jobs jobs.jsonl "${results[@]}" --out "$db" --gameplan-dir decks/gameplans "${events[@]}" 2> reduce.log || {
	cat reduce.log >&2; exit 1; }
cp "$db" results.sqlite.tmp && mv results.sqlite.tmp results.sqlite
echo "reduce: $(( $(date +%s) - start )) s" >> reduce.log
grep '^reduce:' reduce.log

sqlite3 -cmd ".parameter set @jobs $jobs" "$db" < "$here/checks.sql" | awk -F ' [|] ' '
	{ got = $2; want = $3; v = "info" }
	want ~ /^-?[0-9.]+$/ { v = (got + 0 == want + 0) ? "pass" : "FAIL" }
	want ~ /^</ { v = (got + 0 < substr(want, 2) + 0) ? "pass" : "FAIL" }
	{ printf "%-5s %s | %s | %s\n", v, $1, got, want; if (v == "FAIL") bad++ }
	END { printf "checks: %s\n", bad ? bad " failed" : "all pass"; exit bad ? 1 : 0 }
' > checks.txt && ok=0 || ok=1
{
	echo
	echo "deck_health (uncensored games)"
	sqlite3 -header -column "$db" 'SELECT deck, test, games, ROUND(win_rate, 3) AS win, ROUND(mulligan_rate, 3) AS mull,
		median_lands_t3 AS l3, median_lands_t5 AS l5, median_lands_t7 AS l7, ROUND(mana_use_t6, 3) AS mana_use_t6,
		ROUND(cmdr_cast_rate, 3) AS cmdr_cast, median_cmdr_first_cast AS cmdr_turn, ROUND(eliminated_first_rate, 3) AS out_first
		FROM deck_health ORDER BY test DESC, deck'
} >> checks.txt
cat checks.txt
exit $ok
