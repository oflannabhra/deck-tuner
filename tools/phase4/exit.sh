#!/usr/bin/env bash
# Phase 4 core exit run: reduce phase 3's 110 games and run the checks.
#
#   tools/phase4/exit.sh [RUN_DIR] [OUT_DIR]
#
# RUN_DIR defaults to phase 3's raw files; OUT_DIR (scratch, not in git)
# receives the deck.json files phase 3 played with, results.sqlite, the
# reduce log and the check output. Phase 3's jobs name decks by relative
# path (decks/json/...), so reduce runs from OUT_DIR, where those paths
# resolve to the phase 3 copies (git show ef57c6f:...), whose hashes match
# game_start. The B deck is named by absolute path in RUN_DIR.
set -euo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
run=${1:-$HOME/.local/share/deck-tuner/runs/phase3-2026-12-13}
out=${2:-$repo/build/phase4-exit}
mkdir -p "$out/decks/json"

(cd "$repo" && go build -o build/deck-tuner ./cmd/deck-tuner)
for d in the-council-of-four animar-soul-of-elements pantlaza-sun-favored extus-oriq-overlord; do
  git -C "$repo" show "ef57c6f:decks/json/$d.deck.json" > "$out/decks/json/$d.deck.json"
done

jobs=() results=()
for f in "$run"/*.jobs.jsonl; do jobs+=(--jobs "$f"); done
for r in aa1 aa2 ab xpos-1; do results+=(--results "$run/$r.results.jsonl"); done

cd "$out"
start=$(date +%s)
"$repo/build/deck-tuner" reduce "${jobs[@]}" "${results[@]}" --out results.sqlite --rebuild \
  --gameplan-dir "$repo/decks/gameplans" \
  "$run/aa1.events.jsonl" "$run/aa2.events.jsonl" "$run/ab.events.jsonl" "$run/xpos-1.events.jsonl" \
  2> reduce.log
echo "reduce: $(( $(date +%s) - start )) s" >> reduce.log
cat reduce.log
sqlite3 results.sqlite < "$repo/tools/phase4/checks.sql" | tee checks.txt
ls -l results.sqlite
