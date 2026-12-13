#!/usr/bin/env -S uv run --script
# /// script
# requires-python = ">=3.12"
# dependencies = []
# ///
"""Convert Moxfield text deck exports to Forge .dck format."""

from __future__ import annotations

import argparse
import re
import sys
from dataclasses import dataclass
from pathlib import Path

CARD_LINE_RE = re.compile(r"^(\d+)\s+(.+)$")
SINGLE_SLASH_RE = re.compile(r"(?<=\S)/(?=\S)")


@dataclass(frozen=True)
class Deck:
    name: str
    commanders: list[tuple[int, str]]
    main: list[tuple[int, str]]
    rewrites: int

    @property
    def main_count(self) -> int:
        return sum(qty for qty, _ in self.main)

    @property
    def commander_count(self) -> int:
        return sum(qty for qty, _ in self.commanders)

    @property
    def total_count(self) -> int:
        return self.main_count + self.commander_count


def rewrite_card_name(name: str) -> tuple[str, int]:
    """Rewrite A/B to A // B while leaving names with ' // ' untouched."""
    if " // " in name:
        return name, 0
    return SINGLE_SLASH_RE.subn(" // ", name)


def _split_blocks(text: str) -> list[list[str]]:
    blocks: list[list[str]] = []
    current: list[str] = []
    for raw_line in text.splitlines():
        line = raw_line.strip()
        if line:
            current.append(line)
        elif current:
            blocks.append(current)
            current = []
    if current:
        blocks.append(current)
    return blocks


def _parse_block(lines: list[str], source: str) -> tuple[list[tuple[int, str]], int]:
    cards: list[tuple[int, str]] = []
    rewrites = 0
    for line in lines:
        match = CARD_LINE_RE.match(line)
        if not match:
            raise ValueError(f"{source}: invalid card line: {line!r}")
        qty = int(match.group(1))
        if qty <= 0:
            raise ValueError(f"{source}: quantity must be positive: {line!r}")
        card_name, count = rewrite_card_name(match.group(2).strip())
        rewrites += count
        cards.append((qty, card_name))
    return cards, rewrites


def parse_moxfield_text(text: str, name: str, source: str = "<input>") -> Deck:
    """Parse Moxfield text export into a validated 100-card Commander Deck."""
    blocks = _split_blocks(text)
    if len(blocks) < 2:
        raise ValueError(
            f"{source}: expected main deck and commander blocks separated by blank lines"
        )

    commander_block = blocks[-1]
    if commander_block[0].upper() == "SIDEBOARD:":
        raise ValueError(f"{source}: missing commander block after SIDEBOARD:")

    main_lines: list[str] = []
    for block in blocks[:-1]:
        if block[0].upper() == "SIDEBOARD:":
            continue
        main_lines.extend(block)

    if not main_lines:
        raise ValueError(f"{source}: empty main deck")

    main_cards, main_rewrites = _parse_block(main_lines, source)
    commander_cards, cmd_rewrites = _parse_block(commander_block, source)
    deck = Deck(
        name=name,
        commanders=commander_cards,
        main=main_cards,
        rewrites=main_rewrites + cmd_rewrites,
    )
    if deck.total_count != 100:
        raise ValueError(
            f"{source}: expected 100 cards total, got {deck.total_count} "
            f"(main={deck.main_count}, commander={deck.commander_count})"
        )
    return deck


def format_dck(deck: Deck) -> str:
    """Render a Deck in Forge .dck format."""
    lines = ["[metadata]", f"Name={deck.name}", "[Commander]"]
    lines.extend(f"{qty} {card}" for qty, card in deck.commanders)
    lines.append("[Main]")
    lines.extend(f"{qty} {card}" for qty, card in deck.main)
    return "\n".join(lines) + "\n"


def convert_file(input_path: Path, output_dir: Path) -> tuple[Deck, Path]:
    """Read a Moxfield .txt deck, validate, and write the .dck file."""
    text = input_path.read_text(encoding="utf-8")
    deck = parse_moxfield_text(text, name=input_path.stem, source=str(input_path))
    output_dir.mkdir(parents=True, exist_ok=True)
    output_path = output_dir / f"{input_path.stem}.dck"
    output_path.write_text(format_dck(deck), encoding="utf-8")
    return deck, output_path


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description="Convert Moxfield text exports into Forge .dck files."
    )
    parser.add_argument(
        "inputs",
        nargs="+",
        type=Path,
        help="Input Moxfield .txt deck file(s).",
    )
    parser.add_argument(
        "-o",
        "--output-dir",
        required=True,
        type=Path,
        help="Directory to write generated .dck files.",
    )
    args = parser.parse_args(argv)

    for input_path in args.inputs:
        try:
            deck, _ = convert_file(input_path, args.output_dir)
        except (OSError, ValueError) as exc:
            print(f"error: {exc}", file=sys.stderr)
            return 1
        commanders = " + ".join(card for _, card in deck.commanders)
        print(
            f"{deck.name}: main={deck.main_count} "
            f"commander={commanders!r} rewrites={deck.rewrites}"
        )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
