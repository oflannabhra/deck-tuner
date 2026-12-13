FORGE_DIR ?= $(HOME)/.local/share/deck-tuner/forge-2.0.16
JAVA_HOME ?= /opt/homebrew/opt/openjdk@17
BIN := build/deck-tuner

.PHONY: build test vet harness harness-test preflight sim clean

build:
	@mkdir -p build
	go build -o $(BIN) ./cmd/deck-tuner

test:
	go test ./...

vet:
	go vet ./...

harness:
	$(MAKE) -C harness FORGE_DIR="$(FORGE_DIR)" JAVA_HOME="$(JAVA_HOME)"

harness-test:
	$(MAKE) -C harness test FORGE_DIR="$(FORGE_DIR)" JAVA_HOME="$(JAVA_HOME)"

# Phase 2 exit check: deck.json + .dck for every list, then preflight them all.
preflight: build harness
	for d in decks/*.txt; do ./$(BIN) deck $$d >/dev/null || exit 1; done
	$(JAVA_HOME)/bin/java -cp "$(FORGE_DIR)/forge-gui-desktop-2.0.16-jar-with-dependencies.jar:build/harness/harness.jar" \
		decktuner.harness.Main preflight --forge-dir "$(FORGE_DIR)" --out-dir decks/preflight --dck-dir decks/forge decks/json/*.deck.json

# Play a job file to the end, recycling the JVM every MAX_GAMES games:
#   make sim JOBS=jobs.jsonl EVENTS=out.events.jsonl.gz RESULTS=out.results.jsonl
MAX_GAMES ?= 100
sim: harness
	@test -n "$(JOBS)" -a -n "$(EVENTS)" -a -n "$(RESULTS)" || { echo "make sim JOBS=... EVENTS=... RESULTS=..."; exit 2; }
	@while :; do \
		$(JAVA_HOME)/bin/java -cp "$(FORGE_DIR)/forge-gui-desktop-2.0.16-jar-with-dependencies.jar:build/harness/harness.jar" \
			decktuner.harness.Main sim --forge-dir "$(FORGE_DIR)" --jobs "$(JOBS)" --events "$(EVENTS)" \
			--results "$(RESULTS)" --max-games $(MAX_GAMES); rc=$$?; \
		[ $$rc -eq 3 ] || exit $$rc; \
	done

clean:
	rm -rf build
