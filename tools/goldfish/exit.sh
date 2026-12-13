#!/usr/bin/env bash
# goldfish-sim exit run (plans/done/2026-12-13-goldfish-sim.md, step 7).
#
#   tools/goldfish/exit.sh [OUT_DIR]
#
# Offline. Needs phase 3's raw files (~/.local/share/deck-tuner/runs/phase3-2026-12-13/)
# and the Scryfall bulk file. OUT_DIR (default build/goldfish-exit, not in git) gets
# every output; the summary is OUT_DIR/summary.md.
set -euo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
out=${1:-$repo/build/goldfish-exit}
run3=$HOME/.local/share/deck-tuner/runs/phase3-2026-12-13
mkdir -p "$out"
cd "$repo"
go build -o build/deck-tuner ./cmd/deck-tuner
bin=$repo/build/deck-tuner

# 1. Known answer: the hypergeometric test (logs its table and largest deviation).
go test ./internal/goldfish/ -run 'TestKnownAnswerHypergeometric' -v -count=1 > "$out/known-answer.txt"

# 2. Phase 3's own deals. reduce phase 3's games (phase 4's exit run), then replay
#    Council's deals with phase 3's Council deck.json, whose slots match the deals.
[ -f build/phase4-exit/results.sqlite ] || tools/phase4/exit.sh > "$out/phase4-exit.log"
council3=build/phase4-exit/decks/json/the-council-of-four.deck.json
"$bin" goldfish run --deals "$run3/*.events.jsonl" --deck-name the-council-of-four \
    --records "$out/deals.records.jsonl" --out "$out/deals.json" "$council3" > "$out/deals.txt"
"$bin" goldfish run --deals "$run3/*.events.jsonl" --deck-name the-council-of-four --draw-model off \
    --records "$out/deals-nodraw.records.jsonl" "$council3" > /dev/null
tools/goldfish/compare_forge.py --db build/phase4-exit/results.sqlite \
    --records "$out/deals.records.jsonl" --deck the-council-of-four --cmdr-mv 5 > "$out/compare.md"

#    Council's full numbers on 100,000 seeded games, with the time it takes.
start=$(date +%s.%N)
"$bin" goldfish run --games 100000 --out "$out/council-100k.json" decks/json/the-council-of-four.deck.json > "$out/council-100k.txt"
end=$(date +%s.%N)
echo "100000 games: $(echo "$end - $start" | bc) s wall" > "$out/speed.txt"

# 3. 36 versus 38 lands, built with deck --base so surviving cards keep their slots.
#    36: one Island becomes Counterspell. 38: Bennie Bracks (ungrouped, plain in the
#    model) becomes an Island.
v=$out/variants
mkdir -p "$v/36" "$v/38"
sed -e 's/^8 Island$/7 Island/' -e '1i\
1 Counterspell' decks/the-council-of-four.txt > "$v/36/the-council-of-four.txt"
sed -e 's/^8 Island$/9 Island/' -e '/^1 Bennie Bracks, Zoologist$/d' decks/the-council-of-four.txt > "$v/38/the-council-of-four.txt"
for n in 36 38; do
    "$bin" deck "$v/$n/the-council-of-four.txt" --gameplan decks/gameplans/the-council-of-four.yaml \
        --base decks/json/the-council-of-four.deck.json \
        --out-json "$v/$n/the-council-of-four.deck.json" --out-dck "$v/$n/the-council-of-four.dck" > /dev/null
done
"$bin" deck diff "$v/36/the-council-of-four.deck.json" "$v/38/the-council-of-four.deck.json" > "$out/variants-diff.txt"
"$bin" goldfish run --games 100000 --out "$out/36v38.json" \
    "$v/36/the-council-of-four.deck.json" "$v/38/the-council-of-four.deck.json" > "$out/36v38.txt"

{
    echo "# goldfish exit run"
    echo
    echo "## 1. Known answer"; echo; grep -E 'largest|PASS|FAIL' "$out/known-answer.txt"; echo
    echo "## 2. Phase 3 deals"; echo; cat "$out/compare.md"; echo
    echo "## Speed"; echo; cat "$out/speed.txt"; echo
    echo "## 3. 36 v 38"; echo; cat "$out/variants-diff.txt"; echo; sed -n '/^paired/,$p' "$out/36v38.txt"
} > "$out/summary.md"
echo "wrote $out/summary.md"
