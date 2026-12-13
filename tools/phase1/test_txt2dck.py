from __future__ import annotations

from pathlib import Path

import pytest
import txt2dck

PHASE1_DIR = Path(__file__).resolve().parent
REPO_ROOT = PHASE1_DIR.parent.parent
DECKS_DIR = REPO_ROOT / "decks"
FIXTURES_DIR = PHASE1_DIR / "fixtures"


def _section_lines(dck_text: str, section: str) -> list[str]:
    lines = dck_text.splitlines()
    start = lines.index(f"[{section}]") + 1
    out: list[str] = []
    for line in lines[start:]:
        if line.startswith("[") and line.endswith("]"):
            break
        if line:
            out.append(line)
    return out


def _sum_qty(lines: list[str]) -> int:
    return sum(int(line.split(" ", 1)[0]) for line in lines)


def test_convert_all_real_decks(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    deck_files = sorted(DECKS_DIR.glob("*.txt"))
    assert len(deck_files) >= 4

    rc = txt2dck.main([*(str(p) for p in deck_files), "-o", str(tmp_path)])
    assert rc == 0

    stdout_lines = capsys.readouterr().out.strip().splitlines()
    assert len(stdout_lines) == len(deck_files)

    for src in deck_files:
        dck_path = tmp_path / f"{src.stem}.dck"
        assert dck_path.is_file()
        content = dck_path.read_text(encoding="utf-8")
        assert content.startswith(f"[metadata]\nName={src.stem}\n[Commander]\n")
        cmd_lines = _section_lines(content, "Commander")
        main_lines = _section_lines(content, "Main")
        assert _sum_qty(cmd_lines) + _sum_qty(main_lines) == 100

    extus_text = (tmp_path / "extus-oriq-overlord.dck").read_text(encoding="utf-8")
    assert _section_lines(extus_text, "Commander") == ["1 Extus, Oriq Overlord"]
    extus_main = _section_lines(extus_text, "Main")
    assert "1 Funeral Room // Awakening Hall" in extus_main
    assert "1 Funeral Room/Awakening Hall" not in extus_main

    council_text = (tmp_path / "the-council-of-four.dck").read_text(encoding="utf-8")
    assert _section_lines(council_text, "Commander") == ["1 The Council of Four"]
    assert "Brainstorm" not in council_text


def test_partner_pair_fixture(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    src = FIXTURES_DIR / "partner-pair.txt"
    rc = txt2dck.main([str(src), "-o", str(tmp_path)])
    assert rc == 0

    out = capsys.readouterr().out.strip()
    assert "partner-pair" in out
    assert "main=98" in out
    assert "rewrites=1" in out

    content = (tmp_path / "partner-pair.dck").read_text(encoding="utf-8")
    cmd_lines = _section_lines(content, "Commander")
    main_lines = _section_lines(content, "Main")
    assert cmd_lines == ["1 Thrasios, Triton Hero", "1 Tymna the Weaver"]
    assert _sum_qty(cmd_lines) == 2
    assert _sum_qty(main_lines) == 98
    assert "1 Fire // Ice" in main_lines
    assert "1 Wear // Tear" in main_lines
    assert "Demonic Tutor" not in content


def test_ninety_nine_cards_fails(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    src = FIXTURES_DIR / "ninety-nine-cards.txt"
    rc = txt2dck.main([str(src), "-o", str(tmp_path)])
    assert rc != 0

    err = capsys.readouterr().err
    assert "100" in err
    assert "99" in err
    assert not (tmp_path / "ninety-nine-cards.dck").exists()


def test_rewrite_card_name() -> None:
    assert txt2dck.rewrite_card_name("Funeral Room/Awakening Hall") == (
        "Funeral Room // Awakening Hall",
        1,
    )
    assert txt2dck.rewrite_card_name("Wear // Tear") == ("Wear // Tear", 0)
    assert txt2dck.rewrite_card_name("Extus, Oriq Overlord") == (
        "Extus, Oriq Overlord",
        0,
    )
