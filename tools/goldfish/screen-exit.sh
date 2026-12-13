#!/usr/bin/env bash
# goldfish-in-plan exit run (plans/2026-12-13-goldfish-in-plan.md, step 5).
#
#   tools/goldfish/screen-exit.sh [OUT_DIR]
#
# Offline. Needs the Scryfall bulk file. Run from anywhere; paths in the experiment
# files and jobs are relative to the repo root, so the script works from there.
# OUT_DIR (default build/goldfish-screen-exit, not in git) gets every output; the
# summary is OUT_DIR/summary.md.
set -euo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
cd "$repo"
out=${1:-build/goldfish-screen-exit}
rm -rf "$out"
mkdir -p "$out"
go build -o build/deck-tuner ./cmd/deck-tuner
bin=build/deck-tuner
council=decks/json/the-council-of-four.deck.json

# Baseline: 16 games, one pod (the phase 3 pod).
cat > "$out/base.yaml" <<EOF
schema_version: 1
experiment: screen-base
mode: baseline
arm: A
test_deck: $council
pods:
  - id: p1
    opponents:
      - decks/json/animar-soul-of-elements.deck.json
      - decks/json/pantlaza-sun-favored.deck.json
      - decks/json/extus-oriq-overlord.deck.json
seeds:
  start: 1
  count: 16
EOF
"$bin" plan "$out/base.yaml" -o "$out/base.jobs.jsonl" 2> "$out/base.txt"

# Three package decks, built with deck --base so surviving cards keep their slots. A
# swapped card takes the old card's place in a copy of the game plan (gp-sed), so
# every other card keeps its roles.
variant() { # name gp-sed deck-sed-args...
    local name=$1 gpsed=$2
    shift 2
    mkdir -p "$out/$name"
    sed "$@" decks/the-council-of-four.txt > "$out/$name/the-council-of-four.txt"
    sed "$gpsed" decks/gameplans/the-council-of-four.yaml > "$out/$name/the-council-of-four.yaml"
    "$bin" deck "$out/$name/the-council-of-four.txt" --gameplan "$out/$name/the-council-of-four.yaml" \
        --base "$council" --out-json "$out/$name/the-council-of-four.deck.json" \
        --out-dck "$out/$name/the-council-of-four.dck" > /dev/null
    "$bin" deck diff "$council" "$out/$name/the-council-of-four.deck.json" > "$out/$name/diff.txt" || true
}
variant moves   '' -e 's/^8 Island$/9 Island/' -e '/^1 Bennie Bracks, Zoologist$/d'
variant nothing 's/Arcane Signet/Fellwar Stone/' -e 's/^1 Arcane Signet$/1 Fellwar Stone/'
variant outside 's/Path to Exile/Condemn/' -e 's/^1 Path to Exile$/1 Condemn/'
grep -q '^9 Island$' "$out/moves/the-council-of-four.txt"
grep -q '^1 Fellwar Stone$' "$out/nothing/the-council-of-four.txt"
grep -q '^1 Condemn$' "$out/outside/the-council-of-four.txt"

pkg() { # name screen-setting (empty for the default)
    {
        echo "schema_version: 1"
        echo "experiment: screen-$1"
        echo "mode: package"
        echo "arm: B"
        echo "test_deck: $out/$1/the-council-of-four.deck.json"
        echo "baseline_jobs: $out/base.jobs.jsonl"
        [ -z "$2" ] || echo "goldfish_screen: $2"
    }
}

ms() { perl -MTime::HiRes=time -e 'printf "%d\n", time*1000'; }

fail=0
for v in moves nothing outside; do
    pkg "$v" "" > "$out/$v/default.yaml"
    pkg "$v" off > "$out/$v/off.yaml"
    t0=$(ms)
    set +e
    "$bin" plan "$out/$v/default.yaml" -o "$out/$v/default.jobs.jsonl" 2> "$out/$v/default.txt"
    rc=$?
    set -e
    t1=$(ms)
    "$bin" plan "$out/$v/off.yaml" -o "$out/$v/off.jobs.jsonl" 2> "$out/$v/off.txt"
    t2=$(ms)
    echo "$rc" > "$out/$v/default.rc"
    echo "default $((t1 - t0)) ms, off $((t2 - t1)) ms" > "$out/$v/time.txt"
    if [ "$v" = nothing ]; then
        [ "$rc" = 1 ] || { echo "nothing: want exit 1, got $rc" >&2; fail=1; }
        for f in default.jobs.jsonl default.jobs.goldfish.json; do
            [ ! -e "$out/$v/$f" ] || { echo "nothing: refused run wrote $f" >&2; fail=1; }
        done
        "$bin" plan "$out/$v/default.yaml" --force -o "$out/$v/force.jobs.jsonl" 2> "$out/$v/force.txt"
        cmp "$out/$v/force.jobs.jsonl" "$out/$v/off.jobs.jsonl" || fail=1
        pkg "$v" warn > "$out/$v/warn.yaml"
        "$bin" plan "$out/$v/warn.yaml" -o "$out/$v/warn.jobs.jsonl" 2> "$out/$v/warn.txt"
        cmp "$out/$v/warn.jobs.jsonl" "$out/$v/off.jobs.jsonl" || fail=1
    else
        [ "$rc" = 0 ] || { echo "$v: want exit 0, got $rc" >&2; fail=1; }
        cmp "$out/$v/default.jobs.jsonl" "$out/$v/off.jobs.jsonl" || fail=1
    fi
    [ ! -e "$out/$v/off.jobs.goldfish.json" ] || { echo "$v: off wrote goldfish.json" >&2; fail=1; }
done

{
    echo "# goldfish screen exit run"
    echo
    echo "Baseline: \`$(head -1 "$out/base.txt")\`, $(grep '^jobs:' "$out/base.txt")."
    for v in moves nothing outside; do
        echo
        echo "## $v"
        echo
        echo '```'
        cat "$out/$v/diff.txt"
        echo '```'
        echo
        echo "plan (default), exit $(cat "$out/$v/default.rc"); $(cat "$out/$v/time.txt"):"
        echo
        echo '```'
        cat "$out/$v/default.txt"
        echo '```'
        if [ "$v" = nothing ]; then
            echo
            echo "plan --force:"
            echo
            echo '```'
            cat "$out/$v/force.txt"
            echo '```'
        fi
    done
    echo
    echo "## Byte comparisons with goldfish_screen: off"
    echo
    for f in "$out"/*/default.jobs.jsonl "$out"/nothing/force.jobs.jsonl "$out"/nothing/warn.jobs.jsonl; do
        [ -e "$f" ] || continue
        if cmp -s "$f" "$(dirname "$f")/off.jobs.jsonl"; then r=identical; else r=DIFFERENT; fi
        echo "- ${f#"$out"/}: $r"
    done
} > "$out/summary.md"
echo "wrote $out/summary.md"
exit $fail
