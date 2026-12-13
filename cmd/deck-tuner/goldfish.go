package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"text/tabwriter"

	"github.com/oflannabhra/deck-tuner/internal/cards"
	"github.com/oflannabhra/deck-tuner/internal/goldfish"
)

const goldfishUsage = `usage:
  deck-tuner goldfish cards [--bulk PATH] [--overrides-dir DIR] DECK.json...
  deck-tuner goldfish run [flags] DECK.json [DECK_B.json]   (run -h for flags)`

func runGoldfish(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(stderr, goldfishUsage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "cards":
		return runGoldfishCards(args[1:], stdout, stderr)
	case "run":
		return runGoldfishRun(args[1:], stdout, stderr)
	}
	fmt.Fprintf(stderr, "deck-tuner goldfish: unknown subcommand %q\n%s\n", args[0], goldfishUsage)
	return 2
}

// goldfishInputs holds the flags every goldfish subcommand shares.
type goldfishInputs struct {
	bulk         *string
	overridesDir *string
}

func addGoldfishInputs(fs *flag.FlagSet) (goldfishInputs, error) {
	defaultBulk, err := cards.DefaultBulkPath()
	if err != nil {
		return goldfishInputs{}, err
	}
	return goldfishInputs{
		bulk:         fs.String("bulk", defaultBulk, "path to Scryfall oracle-cards .jsonl.gz or .jsonl"),
		overridesDir: fs.String("overrides-dir", "decks/goldfish", "directory of <deck>.yaml goldfish overrides (\"\" for none)"),
	}, nil
}

func (in goldfishInputs) loadDecks(paths []string) ([]*goldfish.Deck, error) {
	idx, err := cards.Load(*in.bulk)
	if err != nil {
		return nil, err
	}
	decks := make([]*goldfish.Deck, 0, len(paths))
	for _, p := range paths {
		d, err := goldfish.LoadDeck(p, idx, *in.overridesDir)
		if err != nil {
			return nil, err
		}
		decks = append(decks, d)
	}
	return decks, nil
}

func runGoldfishCards(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("goldfish cards", flag.ContinueOnError)
	fs.SetOutput(stderr)
	in, err := addGoldfishInputs(fs)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if err := fs.Parse(reorderFlags(args, map[string]bool{"bulk": true, "overrides-dir": true})); err != nil {
		return 2
	}
	if fs.NArg() == 0 {
		fmt.Fprintln(stderr, goldfishUsage)
		return 2
	}
	decks, err := in.loadDecks(fs.Args())
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	for i, d := range decks {
		if i > 0 {
			fmt.Fprintln(stdout)
		}
		printGoldfishCards(stdout, d)
	}
	return 0
}

func printGoldfishCards(w io.Writer, d *goldfish.Deck) {
	ov := "none"
	if d.Overrides != nil {
		ov = d.Overrides.Path
	}
	fmt.Fprintf(w, "%s  identity %s  overrides %s\n", d.Name, d.Identity, ov)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "slot\tname\tkind\tfrom\tdetail")
	all := append(append([]*goldfish.Profile(nil), d.Commanders...), d.Cards...)
	for _, p := range all {
		slot := fmt.Sprint(p.Slot)
		if p.Commander {
			slot = "cmdr"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", slot, p.Name, p.Kind(), p.From, p.Detail())
	}
	tw.Flush()
	if len(d.Gaps) == 0 {
		fmt.Fprintln(w, "gaps: none")
		return
	}
	fmt.Fprintf(w, "gaps (%d):\n", len(d.Gaps))
	for _, g := range d.Gaps {
		fmt.Fprintln(w, "  "+g)
	}
}

func runGoldfishRun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("goldfish run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	in, err := addGoldfishInputs(fs)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	def := goldfish.DefaultConfig()
	games := fs.Int("games", 10000, "games per deck")
	seed := fs.Int64("seed", 1, "run seed")
	turns := fs.Int("turns", def.Turns, "own turns per game")
	mull := fs.String("mulligan", def.Mulligan, "keep-2-5 or never")
	drawModel := fs.String("draw-model", "on", "on or off: off makes draw effects do nothing")
	sources := fs.String("sources", "on", "on or off: off makes every non-land card a plain spell")
	var deals stringList
	fs.Var(&deals, "deals", "events file, or a quoted glob, whose game_start deals to replay (repeatable)")
	deckName := fs.String("deck-name", "", "with --deals: the deck name whose seat to replay")
	out := fs.String("out", "", "write goldfish.json here")
	recordsPath := fs.String("records", "", "write one JSON line per variant per game here")
	workers := fs.Int("j", 0, "workers (default GOMAXPROCS; output does not depend on it)")
	if err := fs.Parse(reorderFlags(args, map[string]bool{
		"bulk": true, "overrides-dir": true, "games": true, "seed": true, "turns": true, "mulligan": true,
		"draw-model": true, "sources": true, "deals": true, "deck-name": true, "out": true, "records": true, "j": true,
	})); err != nil {
		return 2
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		fmt.Fprintln(stderr, goldfishUsage)
		return 2
	}
	onOff := func(name, v string) (bool, bool) {
		switch v {
		case "on":
			return true, true
		case "off":
			return false, true
		}
		fmt.Fprintf(stderr, "error: --%s %q: want on or off\n", name, v)
		return false, false
	}
	cfg := goldfish.Config{Turns: *turns, Mulligan: *mull}
	var ok bool
	if cfg.DrawModel, ok = onOff("draw-model", *drawModel); !ok {
		return 2
	}
	if cfg.Sources, ok = onOff("sources", *sources); !ok {
		return 2
	}
	if cfg.Mulligan != "keep-2-5" && cfg.Mulligan != "never" {
		fmt.Fprintf(stderr, "error: --mulligan %q: want keep-2-5 or never\n", cfg.Mulligan)
		return 2
	}
	if cfg.Turns < 1 {
		fmt.Fprintln(stderr, "error: --turns must be at least 1")
		return 2
	}
	if len(deals) > 0 && *deckName == "" {
		fmt.Fprintln(stderr, "error: --deals needs --deck-name")
		return 2
	}
	var dealFiles []string
	for _, pat := range deals {
		matches, err := filepath.Glob(pat)
		if err != nil || len(matches) == 0 {
			fmt.Fprintf(stderr, "error: --deals %q matches no file\n", pat)
			return 2
		}
		dealFiles = append(dealFiles, matches...)
	}

	decks, err := in.loadDecks(fs.Args())
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if len(decks) == 2 {
		if !sameCommanders(decks[0], decks[1]) {
			fmt.Fprintf(stderr, "error: %s and %s have different commanders; paired runs compare one deck's variants\n", decks[0].Path, decks[1].Path)
			return 1
		}
	}

	info := goldfish.RunInfo{Games: *games, Seed: *seed, Turns: cfg.Turns, Mulligan: cfg.Mulligan, DrawModel: cfg.DrawModel, Sources: cfg.Sources}
	var starts []goldfish.Start
	if len(deals) > 0 {
		if starts, err = goldfish.ReadDeals(dealFiles, *deckName); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		info.Games, info.Seed = len(starts), 0
		info.Deals = &goldfish.DealInfo{Files: dealFiles, DeckName: *deckName, Deals: len(starts)}
	} else {
		if *games < 1 {
			fmt.Fprintln(stderr, "error: --games must be at least 1")
			return 2
		}
		starts = make([]goldfish.Start, *games)
		for i := range starts {
			starts[i] = goldfish.SeededStart(*seed, i, len(decks[0].Cards))
		}
	}

	records, err := goldfish.Run(decks, cfg, starts, *workers)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	var cd goldfish.CardData
	if idx, ok, err := cards.ReadBulkIndex(*in.bulk); err == nil && ok {
		cd = goldfish.CardData{BulkType: idx.Type, UpdatedAt: idx.UpdatedAt}
	}
	rep, warns := goldfish.BuildReport(decks, records, info, cd)
	for _, w := range warns {
		fmt.Fprintf(stderr, "warning: %s\n", w)
	}
	if *out != "" {
		data, err := rep.Marshal()
		if err == nil {
			err = os.WriteFile(*out, data, 0o644)
		}
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	}
	if *recordsPath != "" {
		if err := writeRecords(*recordsPath, records); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	}
	rep.WriteText(stdout)
	return 0
}

func sameCommanders(a, b *goldfish.Deck) bool {
	if len(a.Commanders) != len(b.Commanders) {
		return false
	}
	for i := range a.Commanders {
		if a.Commanders[i].Name != b.Commanders[i].Name {
			return false
		}
	}
	return true
}

func writeRecords(path string, records [][]goldfish.GameRecord) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	for _, recs := range records {
		for _, r := range recs {
			if err := enc.Encode(r); err != nil {
				f.Close()
				return err
			}
		}
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
