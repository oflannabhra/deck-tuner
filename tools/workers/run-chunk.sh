#!/usr/bin/env bash
# Play one chunk of a run directory (plans/2026-12-13-phase-4-workers.md step 2).
#
#   run-chunk.sh RUN_DIR CHUNK          CHUNK: 0007 or 0007.jobs.jsonl
#
# Exit 0 at once if done/CHUNK exists. A gzip-damaged events file (a kill
# mid-member) moves the chunk's events, results and log to
# attempts/CHUNK.<ts>/ and the chunk replays whole; otherwise sim resumes,
# skipping jobs already in the results file. On success writes done/CHUNK.
# Any other exit code is passed up so GNU parallel retries the chunk.
#
# Java, Forge and the harness jar: DT_JAVA_HOME, DT_FORGE_DIR,
# DT_HARNESS_JAR; defaults are the worker layout (/opt/deck-tuner/..., jar
# beside this script's directory), falling back to the Mac's paths and the
# repo's build/ when those are absent. DT_MAX_GAMES (default 25) games per
# JVM.
set -uo pipefail

[ $# -eq 2 ] || { echo "usage: run-chunk.sh RUN_DIR CHUNK" >&2; exit 2; }
here=$(cd "$(dirname "$0")" && pwd -P)
run=$(cd "$1" && pwd -P) || exit 2
c=${2%.jobs.jsonl}
cd "$run" || exit 2
[ -f "chunks/$c.jobs.jsonl" ] || { echo "run-chunk: no chunks/$c.jobs.jsonl in $run" >&2; exit 2; }
[ -e "done/$c" ] && exit 0

pick() { # first existing path
	for p in "$@"; do [ -e "$p" ] && { echo "$p"; return; }; done
	echo "$1"
}
java_home=${DT_JAVA_HOME:-$(pick /opt/deck-tuner/jdk /opt/homebrew/opt/openjdk@17)}
forge=${DT_FORGE_DIR:-$(pick /opt/deck-tuner/forge-2.0.16 "$HOME/.local/share/deck-tuner/forge-2.0.16")}
jar=${DT_HARNESS_JAR:-$(pick "$here/../harness.jar" "$here/../../build/harness/harness.jar")}
max=${DT_MAX_GAMES:-25}
host=$(hostname -s 2>/dev/null || hostname)
for f in "$java_home/bin/java" "$forge/forge-gui-desktop-2.0.16-jar-with-dependencies.jar" "$jar"; do
	[ -e "$f" ] || { echo "run-chunk: missing $f" >&2; exit 2; }
done

mkdir -p events results logs "done" attempts locks
ev=events/$c.jsonl.gz res=results/$c.results.jsonl log=logs/$c.log

# One runner per chunk, if this system has flock (Linux; the lock is held
# over NFS by the kernel and released when the process dies).
if command -v flock >/dev/null 2>&1; then
	exec 9> "locks/$c"
	flock -n 9 || { echo "run-chunk: $c is being played elsewhere" >&2; exit 75; }
fi

if [ -e "$ev" ] && ! gzip -t "$ev" 2>/dev/null; then
	aside=attempts/$c.$(date -u +%Y%m%dT%H%M%SZ)
	mkdir -p "$aside"
	for f in "$ev" "$res" "$log"; do [ -e "$f" ] && mv "$f" "$aside/"; done
	echo "run-chunk: $c events damaged; moved to $aside, replaying the chunk" >&2
fi
# A kill mid-line leaves a results line without its newline: drop it (sim
# replays that job; reduce keeps the last copy of its events).
if [ -s "$res" ] && [ -n "$(tail -c 1 "$res")" ]; then
	sed '$d' "$res" > "$res.tmp" && mv "$res.tmp" "$res"
fi

start=$(date +%s)
echo "== $host start $start $(date -u +%FT%TZ)" >> "$log"
cp="$forge/forge-gui-desktop-2.0.16-jar-with-dependencies.jar:$jar"
while :; do
	"$java_home/bin/java" -Xmx1536m -Djava.awt.headless=true -Dfile.encoding=UTF-8 -cp "$cp" \
		decktuner.harness.Main sim --forge-dir "$forge" --jobs "chunks/$c.jobs.jsonl" \
		--events "$ev" --results "$res" --deck-dir "$run" --max-games "$max" --host "$host" >> "$log" 2>&1
	rc=$?
	[ $rc -eq 3 ] || break
done
end=$(date +%s)
echo "== $host exit $rc $end" >> "$log"
[ $rc -eq 0 ] || exit $rc

want=$(wc -l < "chunks/$c.jobs.jsonl" | tr -d ' ')
got=$(grep -c . "$res" 2>/dev/null) || true
got=${got:-0}
if [ "$got" -ne "$want" ]; then
	echo "run-chunk: $c: sim exited 0 with $got of $want result lines" >&2
	exit 1
fi
printf 'host=%s\nstart=%s\nend=%s\ngames=%s\njava=%s\n' "$host" "$start" "$end" "$got" \
	"$("$java_home/bin/java" -XshowSettings:properties -version 2>&1 | sed -n 's/^ *java.runtime.version = //p')" \
	> "done/$c.tmp" && mv "done/$c.tmp" "done/$c"
