from __future__ import annotations

import json
import textwrap
from pathlib import Path

import pytest
import repeat

PHASE1_DIR = Path(__file__).resolve().parent
FIXTURES_DIR = PHASE1_DIR / "fixtures"
FAKE_JAVA = FIXTURES_DIR / "fake_java.sh"
FAKE_FORGE_DIR = FIXTURES_DIR / "fake-forge"


def test_parse_seeds() -> None:
    assert repeat.parse_seeds("42") == [42]
    assert repeat.parse_seeds("1-5") == [1, 2, 3, 4, 5]
    assert repeat.parse_seeds("1,5,9-12") == [1, 5, 9, 10, 11, 12]
    assert repeat.parse_seeds(" 1 , 5 , 9-10 , 5 ") == [1, 5, 9, 10]

    for bad in ("", "10-5", "abc", "1,,2", "1-2-3"):
        with pytest.raises(ValueError):
            repeat.parse_seeds(bad)


def test_build_schedule_separates_pairs() -> None:
    schedule = repeat.build_schedule([1, 2, 3], runs=2)
    assert schedule == [(1, "a"), (2, "a"), (3, "a"), (1, "b"), (2, "b"), (3, "b")]


def test_parse_log_win_and_normalise() -> None:
    log_a = textwrap.dedent(
        """\
        JVM startup line 1
        Loading cards in 542 ms
        Simulation mode
        Turn 1 (Ai(1)-deck1)
        Turn 2 (Ai(2)-animar-soul-of-elements)
        Turn: Turn 11 (Ai(2)-animar-soul-of-elements)
        WARN: Unsupported mechanic foo
        WARN: unsupported mechanic foo
        Could not load image bar.jpg
        Card Baz not found
        Could not load image bar.jpg
        Game Result: Game 1 ended in 31623 ms. Ai(2)-animar-soul-of-elements has won!
        """
    )
    log_b = textwrap.dedent(
        """\
        Different startup noise
        Simulation mode
        Turn 1 (Ai(1)-deck1)
        Turn 2 (Ai(2)-animar-soul-of-elements)
        Turn: Turn 11 (Ai(2)-animar-soul-of-elements)
        WARN: Unsupported mechanic foo
        WARN: unsupported mechanic foo
        Could not load image bar.jpg
        Card Baz not found
        Could not load image bar.jpg
        Game Result: Game 1 ended in 98765 ms. Ai(2)-animar-soul-of-elements has won!
        """
    )

    parsed_a = repeat.parse_log(log_a)
    parsed_b = repeat.parse_log(log_b)

    assert parsed_a["game_ms"] == 31623
    assert parsed_a["winner"] == "Ai(2)-animar-soul-of-elements"
    assert parsed_a["turns"] == 11
    assert parsed_a["timeout"] is False
    assert parsed_a["unsupported"] == [
        "WARN: Unsupported mechanic foo",
        "WARN: unsupported mechanic foo",
        "Could not load image bar.jpg",
        "Card Baz not found",
    ]
    assert parsed_a["sha256"] == parsed_b["sha256"]

    norm = repeat.normalise_log(log_a)
    assert norm.startswith("Simulation mode\n")
    assert "JVM startup" not in norm
    assert "ended in N ms. Ai(2)-animar-soul-of-elements has won!" in norm


def test_parse_log_draw_and_timeout() -> None:
    log = textwrap.dedent(
        """\
        Startup noise
        Simulation mode
        Turn 1 (Ai(1)-a)
        Turn 25 (Ai(4)-d)
        Stopping slow match as draw
        Game Result: Game 1 ended in a Draw! Took 600123 ms.
        """
    )
    parsed = repeat.parse_log(log)
    assert parsed["game_ms"] == 600123
    assert parsed["winner"] == "draw"
    assert parsed["turns"] == 25
    assert parsed["timeout"] is True

    norm = repeat.normalise_log(log)
    assert "Game Result: Game 1 ended in a Draw! Took N ms." in norm


def test_parse_log_missing_fields_and_unsupported_cap() -> None:
    lines = ["Simulation mode"] + [f"Unsupported card #{i}" for i in range(70)]
    parsed = repeat.parse_log("\n".join(lines))
    assert parsed["game_ms"] is None
    assert parsed["winner"] is None
    assert parsed["turns"] is None
    assert parsed["timeout"] is False
    assert len(parsed["unsupported"]) == 50


def test_run_and_summary_end_to_end(
    tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    deck_dir = tmp_path / "decks"
    deck_dir.mkdir()
    decks = ["d1.dck", "d2.dck", "d3.dck", "d4.dck"]
    for name in decks:
        (deck_dir / name).write_text("[metadata]\nName=test\n", encoding="utf-8")

    runs_dir = tmp_path / "runs"
    rc_run = repeat.main(
        [
            "run",
            "--forge-dir",
            str(FAKE_FORGE_DIR),
            "--java",
            str(FAKE_JAVA),
            "--deck-dir",
            str(deck_dir),
            "--decks",
            *decks,
            "--seeds",
            "1-15",
            "--runs",
            "2",
            "-j",
            "3",
            "--clock",
            "600",
            "--xmx",
            "2g",
            "--label",
            "smoke",
            "--runs-dir",
            str(runs_dir),
        ]
    )
    assert rc_run == 0
    capsys.readouterr()

    label_dir = runs_dir / "smoke"
    meta = json.loads((label_dir / "meta.json").read_text(encoding="utf-8"))
    assert meta["jar"] == "forge-gui-desktop-0.0-jar-with-dependencies.jar"
    assert "21.0.5-fake" in meta["java_version"]
    assert meta["hostname"]
    assert isinstance(meta["cpu_count"], int)

    results_lines = (label_dir / "results.jsonl").read_text(encoding="utf-8").splitlines()
    assert len(results_lines) == 30
    sample = json.loads(results_lines[0])
    assert sample["cmd"][sample["cmd"].index("-jar") + 1].endswith("forge-gui-desktop-0.0-jar-with-dependencies.jar")
    assert sample["cmd"][sample["cmd"].index("-D") + 1] == str(deck_dir.resolve())

    rc_sum = repeat.main(
        ["summary", "--label", "smoke", "--runs-dir", str(runs_dir)]
    )
    assert rc_sum == 0
    summary_out = capsys.readouterr().out
    assert "Pairs compared: 15" in summary_out
    assert "Matching pairs: 14" in summary_out
    assert "seed 13" in summary_out

    summary = json.loads((label_dir / "summary.json").read_text(encoding="utf-8"))
    assert summary["pairs_compared"] == 15
    assert summary["matching_pairs"] == 14
    assert summary["mismatching_seeds"] == [13]
    assert len(summary["mismatches"]) == 1
    assert summary["mismatches"][0]["seed"] == 13
    assert summary["mismatches"][0]["line_number"] == 4
    assert "drift" in summary["mismatches"][0]["line_a"]
    assert "drift" in summary["mismatches"][0]["line_b"]
    assert summary["mismatches"][0]["line_a"] != summary["mismatches"][0]["line_b"]
    assert summary["timeouts"] == 0
    assert summary["draws"] == 0
    assert summary["nonzero_exit_codes"] == 0
    assert summary["win_counts"] == {
        "Ai(1)-deck1": 6,
        "Ai(2)-deck2": 8,
        "Ai(3)-deck3": 8,
        "Ai(4)-deck4": 8,
    }


def test_normalise_keeps_only_game_log_and_counts_ai_timeouts() -> None:
    header = "Simulation mode\nAi(1)-a vs Ai(2)-b - one game of Commander seed 2\n"
    game = (
        "Mulligan: Ai(1)-a has kept a hand of 7 cards\n"
        "Turn: Turn 1 (Ai(1)-a)\n"
        "Game Outcome: Match Duration {dur}\n"
        "Game Result: Game 1 ended in {ms} ms. Ai(1)-a has won!\n"
    )
    noisy = (
        header
        + "Warning: default implementation of confirmAction is used by X\n"
        + "java.util.concurrent.TimeoutException\n\tat forge.ai.AiController.x(AiController.java:1)\n"
        + game.format(dur="0m : 35s", ms=31623)
    )
    quiet = header + game.format(dur="0m : 29s", ms=29001)

    parsed_noisy = repeat.parse_log(noisy)
    parsed_quiet = repeat.parse_log(quiet)
    assert parsed_noisy["ai_timeouts"] == 1
    assert parsed_quiet["ai_timeouts"] == 0
    assert parsed_noisy["sha256"] == parsed_quiet["sha256"]
    assert parsed_noisy["turns"] == 1
    norm = repeat.normalise_log(noisy)
    assert norm.startswith("Mulligan:")
    assert "Match Duration N" in norm
