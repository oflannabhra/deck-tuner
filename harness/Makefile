# Java harness (preflight; sim in phase 3). Pinned to one Forge build and
# one JDK for the life of an experiment (CLAUDE.md).
FORGE_DIR ?= $(HOME)/.local/share/deck-tuner/forge-2.0.16
FORGE_JAR ?= $(FORGE_DIR)/forge-gui-desktop-2.0.16-jar-with-dependencies.jar
JAVA_HOME ?= /opt/homebrew/opt/openjdk@17
JAVAC := $(JAVA_HOME)/bin/javac
JAR := $(JAVA_HOME)/bin/jar
JAVA := $(JAVA_HOME)/bin/java

BUILD := ../build/harness
SRC := $(shell find src -name '*.java')
TEST_SRC := $(shell find test -name '*.java')

.PHONY: build test clean

build: $(BUILD)/harness.jar

$(BUILD)/harness.jar: $(SRC)
	@test -f "$(FORGE_JAR)" || { echo "Forge jar not found: $(FORGE_JAR)"; exit 1; }
	rm -rf $(BUILD)/classes && mkdir -p $(BUILD)/classes
	$(JAVAC) --release 17 -Xlint:all,-processing,-serial -Werror -cp "$(FORGE_JAR)" -d $(BUILD)/classes $(SRC)
	$(JAR) --create --file $@ -C $(BUILD)/classes .

# Needs a Forge install; skipped without one. Fixtures in test/fixtures/.
test: build
	@if [ ! -f "$(FORGE_JAR)" ]; then echo "skip harness test: no Forge at $(FORGE_DIR)"; exit 0; fi
	rm -rf $(BUILD)/test-classes && mkdir -p $(BUILD)/test-classes
	$(JAVAC) --release 17 -cp "$(FORGE_JAR):$(BUILD)/harness.jar" -d $(BUILD)/test-classes $(TEST_SRC)
	$(JAVA) -cp "$(FORGE_JAR):$(BUILD)/harness.jar:$(BUILD)/test-classes" decktuner.harness.SelfTest "$(FORGE_DIR)" test/fixtures

clean:
	rm -rf $(BUILD)
