#!/usr/bin/env bash
set -euo pipefail

if [[ "${1:-}" == "-version" ]]; then
  echo 'openjdk version "21.0.5-fake" 2025-01-01' >&2
  echo 'Fake OpenJDK Runtime Environment (build 21.0.5-fake)' >&2
  exit 0
fi

seed=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    -s)
      seed="${2:-}"
      shift 2
      ;;
    *)
      shift
      ;;
  esac
done

if [[ -z "$seed" ]]; then
  echo "fake_java.sh: missing -s <seed>" >&2
  exit 2
fi

winners=("Ai(1)-deck1" "Ai(2)-deck2" "Ai(3)-deck3" "Ai(4)-deck4")
winner="${winners[$((seed % 4))]}"
ms=$((10000 + RANDOM))

echo "Forge 2.0-fake startup noise pid=$$ rand=$RANDOM"
echo "Simulation mode"
echo "Turn 1 (Ai(1)-deck1)"
echo "Turn 2 (Ai(2)-deck2)"
if [[ "$seed" == "13" ]]; then
  echo "Turn 3 (Ai(3)-deck3) drift pid=$$ rand=$RANDOM"
else
  echo "Turn 3 (Ai(3)-deck3)"
fi
echo "Turn 4 (Ai(4)-deck4)"
echo "Game Result: Game 1 ended in ${ms} ms. ${winner} has won!"
