#!/usr/bin/env bash
# Stage a run directory on the Mac (plans/2026-12-13-phase-4-workers.md step 1).
#
#   tools/workers/stage.sh [--push] [--chunk N] [--deck-rev REV] EXPERIMENT.yaml OUT_DIR
#   tools/workers/stage.sh [--push] [--chunk N] [--deck-rev REV] --jobs JOBS.jsonl --name ID OUT_DIR
#
# From the repo root: builds deck-tuner, runs `plan` (package mode needs the
# Scryfall bulk, which lives here), copies every deck the jobs name to the
# same relative path under OUT_DIR plus decks/gameplans/, splits jobs.jsonl
# into chunks/NNNN.jobs.jsonl of N jobs (default 25), writes run.env.
# --jobs stages a hand-made job file as run ID instead of running plan
# (step 6's replay of phase 3 seeds). --deck-rev takes the decks and game
# plans from that git revision (`git show REV:path`), so a replay plays the
# deck files the original run hashed.
# OUT_DIR must be empty or absent. With --push, rsyncs OUT_DIR to
# $DT_COORD:/srv/deck-tuner/runs/<experiment>/ (default forge@forge-1),
# refusing if that directory already exists.
set -euo pipefail

push=0 chunk=25 rev="" jobs_in="" name=""
need() { [ $# -ge 2 ] || { echo "stage: $1 needs a value" >&2; exit 2; }; }
while [ $# -gt 0 ]; do
	case $1 in
	--push) push=1; shift ;;
	--chunk) need "$@"; chunk=$2; shift 2 ;;
	--deck-rev) need "$@"; rev=$2; shift 2 ;;
	--jobs) need "$@"; jobs_in=$2; shift 2 ;;
	--name) need "$@"; name=$2; shift 2 ;;
	-h|--help) sed -n '2,17p' "$0"; exit 0 ;;
	-*) echo "stage: unknown flag $1" >&2; exit 2 ;;
	*) break ;;
	esac
done
usage() { sed -n '4,5p' "$0" | sed 's/^#  */usage: /' >&2; exit 2; }
if [ -n "$jobs_in" ]; then
	[ $# -eq 1 ] && [ -n "$name" ] || usage
	out=$1 exp=$name
	[ -f "$jobs_in" ] || { echo "stage: no such file $jobs_in" >&2; exit 2; }
else
	[ $# -eq 2 ] && [ -z "$name" ] || usage
	exp_yaml=$1 out=$2
	[ -f "$exp_yaml" ] || { echo "stage: no such file $exp_yaml" >&2; exit 2; }
	exp=$(sed -n 's/^experiment:[[:space:]]*//p' "$exp_yaml" | sed 's/[[:space:]]*#.*//; s/^["'\'']//; s/["'\'']$//')
fi
[ -f go.mod ] && [ -d decks/gameplans ] || { echo "stage: run from the repo root" >&2; exit 2; }
case $exp in ''|*[!A-Za-z0-9._-]*) echo "stage: no plain experiment id (got '$exp')" >&2; exit 2 ;; esac
[ -z "$rev" ] || git rev-parse --verify -q "$rev^{commit}" >/dev/null || { echo "stage: no such revision $rev" >&2; exit 2; }
case $chunk in ''|*[!0-9]*|0) echo "stage: --chunk needs a positive number" >&2; exit 2 ;; esac
if [ -e "$out" ] && [ -n "$(ls -A "$out")" ]; then
	echo "stage: $out is not empty; pick a fresh directory" >&2; exit 2
fi


go build -o build/deck-tuner ./cmd/deck-tuner
mkdir -p "$out/chunks"
if [ -n "$jobs_in" ]; then
	cp "$jobs_in" "$out/jobs.jsonl"
	[ -z "$(tail -c 1 "$out/jobs.jsonl")" ] || echo >> "$out/jobs.jsonl"
else
	cp "$exp_yaml" "$out/experiment.yaml"
	./build/deck-tuner plan "$exp_yaml" -o "$out/jobs.jsonl"
fi
jobs=$(wc -l < "$out/jobs.jsonl" | tr -d ' ')
[ "$jobs" -gt 0 ] || { echo "stage: no jobs" >&2; exit 1; }

fetch() { # repo path -> out path, from the working tree or --deck-rev
	if [ -n "$rev" ]; then git show "$rev:$1" > "$2"; else cp "$1" "$2"; fi
}

# Every deck path the jobs name, copied to the same relative path.
decks=$(grep -o '"deck":"[^"]*"' "$out/jobs.jsonl" | sed 's/^"deck":"//; s/"$//' | sort -u)
for d in $decks; do
	case $d in
	/*|*..*) echo "stage: job names deck $d; relative paths without .. only" >&2; exit 1 ;;
	esac
	mkdir -p "$out/$(dirname "$d")"
	fetch "$d" "$out/$d"
done
mkdir -p "$out/decks/gameplans"
if [ -n "$rev" ]; then
	for g in $(git ls-tree --name-only "$rev" decks/gameplans/ | grep '\.yaml$'); do fetch "$g" "$out/$g"; done
else
	cp decks/gameplans/*.yaml "$out/decks/gameplans/"
fi

# chunks/0000.jobs.jsonl, ... (awk: BSD split has no numeric suffixes here)
awk -v n="$chunk" -v dir="$out/chunks" '
	{ f = sprintf("%s/%04d.jobs.jsonl", dir, int((NR - 1) / n)); if (f != prev) { if (prev) close(prev); prev = f } print > f }
' "$out/jobs.jsonl"

sha=$(git rev-parse HEAD)
dirty=$( [ -z "$(git status --porcelain)" ] && echo no || echo yes )
{
	echo "EXPERIMENT=$exp"
	echo "STAGED_AT=$(date -u +%FT%TZ)"
	echo "STAGED_SHA=$sha"
	echo "STAGED_DIRTY=$dirty"
	echo "DECK_REV=${rev:-working tree}"
	echo "JOBS=$jobs"
	echo "CHUNK=$chunk"
	echo "CHUNKS=$(ls "$out/chunks" | wc -l | tr -d ' ')"
	echo "SLOTS=${DT_SLOTS:-4/:,4/forge-2,4/forge-3}"
	echo "FORGE=2.0.16"
	echo "JAVA=17.0.21.1"
} > "$out/run.env"
echo "staged $exp: $jobs jobs in $(ls "$out/chunks" | wc -l | tr -d ' ') chunks -> $out"
[ "$dirty" = no ] || echo "stage: warning: the checkout is dirty; run.env records STAGED_DIRTY=yes" >&2

if [ $push -eq 1 ]; then
	coord=${DT_COORD:-forge@forge-1}
	dest=/srv/deck-tuner/runs/$exp
	if ssh "$coord" test -e "$dest"; then
		echo "stage: $coord:$dest exists; not pushing over a run" >&2; exit 1
	fi
	ssh "$coord" "mkdir -p '$(dirname "$dest")'"
	rsync -a "$out/" "$coord:$dest/"
	echo "pushed to $coord:$dest"
fi
