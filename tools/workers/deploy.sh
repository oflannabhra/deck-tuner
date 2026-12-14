#!/usr/bin/env bash
# Build and install the worker binaries (plans/2026-12-13-phase-4-workers.md step 4).
#
#   tools/workers/deploy.sh [HOST]        default HOST forge@forge-1; "local" copies to $DT_BIN_ROOT
#
# From a clean checkout (refuses a dirty tree): deck-tuner for linux/amd64
# (pure Go, CGO off) and harness.jar (Mac JDK 17, --release 17), copied
# with tools/workers/ to HOST:/srv/deck-tuner/bin/<git-sha>/, then
# bin/current is pointed at it. A run keeps the build it started with
# (run.sh pins it), so repointing current never changes a run in flight.
set -euo pipefail

host=${1:-forge@forge-1}
root=${DT_BIN_ROOT:-/srv/deck-tuner/bin}
[ -f go.mod ] && [ -d tools/workers ] || { echo "deploy: run from the repo root" >&2; exit 2; }
[ -z "$(git status --porcelain)" ] || { echo "deploy: the checkout is dirty; commit first" >&2; exit 2; }
sha=$(git rev-parse HEAD)

stage=build/deploy/$sha
rm -rf "$stage" && mkdir -p "$stage/tools"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$stage/deck-tuner" ./cmd/deck-tuner
make harness >/dev/null
cp build/harness/harness.jar "$stage/"
cp tools/workers/*.sh tools/workers/checks.sql "$stage/tools/"
echo "$sha" > "$stage/SHA"

if [ "$host" = local ]; then
	mkdir -p "$root/$sha"
	cp -R "$stage/." "$root/$sha/"
	ln -sfn "$sha" "$root/current"
else
	ssh "$host" "mkdir -p '$root'"
	rsync -a "$stage/" "$host:$root/$sha/"
	ssh "$host" "ln -sfn '$sha' '$root/current'"
fi
echo "deployed $sha to $host:$root/$sha (current)"
