# Phase 1 repeatability tools

Throwaway stdlib-only `uv` scripts for proving fixed-seed repeatability in Forge.

- `txt2dck.py`: convert Moxfield `.txt` exports to Forge `.dck` files (drops `SIDEBOARD:`, normalizes `A/B` to `A // B`).
  `tools/phase1/txt2dck.py decks/*.txt -o /tmp/dck-check/`
- `repeat.py`: run Forge `sim` multiple times per seed in parallel and compare normalized logs.
  `tools/phase1/repeat.py run --forge-dir DIR --java java --deck-dir DIR --decks a.dck b.dck c.dck d.dck --seeds 1-50 --label pilot`
  `tools/phase1/repeat.py summary --label pilot`
- `tally.py`: per-deck pilot-audit counts (commander casts, kept hands, off-turn casts, never-cast cards) over a run's logs.
  `tools/phase1/tally.py runs/pilot --deck-dir decks/forge --watch "Viscera Seer"`
- `probe/SimProbe.java`: stock sim's game path with `Game.AI_TIMEOUT` from argv. Build: `javac -cp <forge jar> -d <classes> tools/phase1/probe/SimProbe.java`; run via `repeat.py run ... --probe-classes <classes> --ai-timeout 300`.
- Tests: `uv run --with pytest pytest tools/phase1 -q`
