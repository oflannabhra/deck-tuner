package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/oflannabhra/deck-tuner/internal/cards"
	"github.com/oflannabhra/deck-tuner/internal/dck"
	"github.com/oflannabhra/deck-tuner/internal/deckjson"
	"github.com/oflannabhra/deck-tuner/internal/decklist"
	"github.com/oflannabhra/deck-tuner/internal/events"
	"github.com/oflannabhra/deck-tuner/internal/experiment"
	"github.com/oflannabhra/deck-tuner/internal/gameplan"
	"github.com/oflannabhra/deck-tuner/internal/goldfish"
	"github.com/oflannabhra/deck-tuner/internal/jobs"
	"github.com/oflannabhra/deck-tuner/internal/plan"
	"github.com/oflannabhra/deck-tuner/internal/reduce"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	switch args[0] {
	case "deck":
		return runDeck(args[1:], stdout, stderr)
	case "bulk":
		return runBulk(args[1:], stdout, stderr)
	case "events":
		return runEvents(args[1:], stdout, stderr)
	case "plan":
		return runPlan(args[1:], stdout, stderr)
	case "reduce":
		return runReduce(args[1:], stdout, stderr)
	case "goldfish":
		return runGoldfish(args[1:], stdout, stderr)
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "deck-tuner: unknown command %q\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "usage: deck-tuner <command> [args]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "commands:")
	fmt.Fprintln(w, "  bulk fetch [--dir PATH]     download Scryfall oracle-cards bulk data")
	fmt.Fprintln(w, "  deck <file.txt> [flags]     normalise a decklist to deck.json and .dck")
	fmt.Fprintln(w, "  deck diff <a.json> <b.json> show slot-by-slot out/in diff")
	fmt.Fprintln(w, "  events check FILE...        validate event files and report size stats")
	fmt.Fprintln(w, "  events hash FILE            print per-game SHA-256 hashes and sizes")
	fmt.Fprintln(w, "  events diff [flags] A B     compare two event files game by game")
	fmt.Fprintln(w, "  plan <exp.yaml> [flags]     generate jobs.jsonl from an experiment file")
	fmt.Fprintln(w, "  reduce [flags] EVENTS...    reduce event files into results.sqlite")
	fmt.Fprintln(w, "  goldfish cards DECK.json... show each card's goldfish mana model and gaps")
	fmt.Fprintln(w, "  goldfish run [flags] A [B]  play solo games; paired differences for two decks")
}

func runBulk(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(stderr, "usage: deck-tuner bulk fetch [--dir PATH]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	if args[0] != "fetch" {
		fmt.Fprintf(stderr, "deck-tuner bulk: unknown subcommand %q\n", args[0])
		return 2
	}
	fs := flag.NewFlagSet("bulk fetch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	defaultDir, err := cards.DefaultBulkDir()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	dir := fs.String("dir", defaultDir, "directory to store Scryfall bulk files")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "deck-tuner bulk fetch: unexpected arguments: %v\n", fs.Args())
		return 2
	}
	res, err := cards.FetchBulk(context.Background(), cards.FetchOptions{Dir: *dir})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "fetched %s (%s): %d cards -> %s\n", res.Index.Type, res.Index.UpdatedAt, res.LineCount, res.DataPath)
	return 0
}

func runDeck(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(stderr, "usage:")
		fmt.Fprintln(stderr, "  deck-tuner deck <file.txt> [--bulk PATH] [--gameplan PATH] [--base old.deck.json] [--out-json PATH] [--out-dck PATH]")
		fmt.Fprintln(stderr, "  deck-tuner deck diff <a.deck.json> <b.deck.json>")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	if args[0] == "diff" {
		return runDeckDiff(args[1:], stdout, stderr)
	}

	fs := flag.NewFlagSet("deck", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultBulk, err := cards.DefaultBulkPath()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	bulkPath := fs.String("bulk", defaultBulk, "path to Scryfall oracle-cards .jsonl.gz or .jsonl")
	gameplanPath := fs.String("gameplan", "", "path to game-plan YAML (default: decks/gameplans/<stem>.yaml if present)")
	basePath := fs.String("base", "", "path to existing deck.json for preserving library slots")
	outJSON := fs.String("out-json", "", "output path for deck.json (default: decks/json/<stem>.deck.json)")
	outDCK := fs.String("out-dck", "", "output path for .dck (default: decks/forge/<stem>.dck)")

	reordered := reorderFlags(args, map[string]bool{
		"bulk":     true,
		"gameplan": true,
		"base":     true,
		"out-json": true,
		"out-dck":  true,
	})
	if err := fs.Parse(reordered); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: deck-tuner deck <file.txt> [--bulk PATH] [--gameplan PATH] [--base old.deck.json] [--out-json PATH] [--out-dck PATH]")
		return 2
	}

	deckPath := fs.Arg(0)
	rawDeck, err := os.ReadFile(deckPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	stem := strings.TrimSuffix(filepath.Base(deckPath), filepath.Ext(deckPath))
	dl, err := decklist.Parse(string(rawDeck), stem, deckPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	idx, err := cards.Load(*bulkPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	cardMeta := deckjson.CardDataMeta{
		Source:   "scryfall",
		BulkType: "oracle_cards",
	}
	if bulkIdx, ok, err := cards.ReadBulkIndex(*bulkPath); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	} else if ok {
		if bulkIdx.Type != "" {
			cardMeta.BulkType = bulkIdx.Type
		}
		cardMeta.UpdatedAt = bulkIdx.UpdatedAt
	}

	// Determine whether --gameplan was explicitly passed.
	gameplanExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "gameplan" {
			gameplanExplicit = true
		}
	})

	resolvedPlanPath := *gameplanPath
	if !gameplanExplicit {
		candidate := filepath.Join("decks", "gameplans", stem+".yaml")
		if _, err := os.Stat(candidate); err == nil {
			resolvedPlanPath = candidate
		}
	}

	var plan *gameplan.Plan
	if resolvedPlanPath != "" {
		plan, err = gameplan.LoadFile(resolvedPlanPath)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	}

	var base *deckjson.DeckJSON
	if *basePath != "" {
		base, err = deckjson.LoadFile(*basePath)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	}

	buildRes, err := deckjson.Build(dl, idx, deckjson.BuildOptions{
		SourcePath:  deckPath,
		SourceBytes: rawDeck,
		CardData:    cardMeta,
		Plan:        plan,
		PlanPath:    resolvedPlanPath,
		Base:        base,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	jsonPath := *outJSON
	if jsonPath == "" {
		jsonPath = filepath.Join("decks", "json", stem+".deck.json")
	}
	dckPath := *outDCK
	if dckPath == "" {
		dckPath = filepath.Join("decks", "forge", stem+".dck")
	}

	hasErrors := false
	if len(buildRes.Deck.Unresolved) > 0 {
		hasErrors = true
	}
	if buildRes.PlanValidation != nil && !buildRes.PlanValidation.Valid() {
		hasErrors = true
	}

	if !hasErrors {
		if err := buildRes.Deck.WriteFile(jsonPath); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if err := dck.WriteFile(dckPath, buildRes.Deck); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	}

	printDeckReport(stdout, stderr, buildRes, jsonPath, dckPath, !hasErrors)
	if hasErrors {
		return 1
	}
	return 0
}

func runDeckDiff(args []string, stdout, stderr io.Writer) int {
	if len(args) != 2 {
		fmt.Fprintln(stderr, "usage: deck-tuner deck diff <a.deck.json> <b.deck.json>")
		return 2
	}
	a, err := deckjson.LoadFile(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	b, err := deckjson.LoadFile(args[1])
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	diff := deckjson.Diff(a, b)
	fmt.Fprint(stdout, diff.Format())
	return 0
}

func runEvents(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(stderr, "usage:")
		fmt.Fprintln(stderr, "  deck-tuner events check FILE...")
		fmt.Fprintln(stderr, "  deck-tuner events hash FILE")
		fmt.Fprintln(stderr, "  deck-tuner events diff [--slot S] [--json] A B")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "check":
		return runEventsCheck(args[1:], stdout, stderr)
	case "hash":
		return runEventsHash(args[1:], stdout, stderr)
	case "diff":
		return runEventsDiff(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "deck-tuner events: unknown subcommand %q\n", args[0])
		return 2
	}
}

func runEventsCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("events check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(stderr, "usage: deck-tuner events check FILE...")
		return 2
	}

	failed := false
	for _, path := range fs.Args() {
		st, valErrs, err := events.ValidateFile(path)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			failed = true
			continue
		}
		for _, ve := range valErrs {
			fmt.Fprintln(stderr, ve.Error())
		}
		if len(valErrs) > 0 {
			failed = true
		}
		fmt.Fprintf(stdout, "%s: games=%d median=%d p90=%d max=%d over_budget=%d\n",
			path, st.Games, st.MedianBytes, st.P90Bytes, st.MaxBytes, st.OverBudget)
	}
	if failed {
		return 1
	}
	return 0
}

func runEventsHash(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("events hash", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: deck-tuner events hash FILE")
		return 2
	}

	r, err := events.Open(fs.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	defer r.Close()

	for {
		g, err := r.NextGame()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		for _, rec := range g.Records {
			if rec.ParseErr != nil {
				fmt.Fprintf(stderr, "error: %s:%d: %v\n", rec.File, rec.Line, rec.ParseErr)
				return 1
			}
		}
		if !g.HasEnd {
			fmt.Fprintf(stderr, "error: %s:%d: missing game_end\n", g.File, g.EndLine)
			return 1
		}
		fmt.Fprintf(stdout, "%s %d %s %d %d\n", g.JobID, g.Seed, events.Hash(g), g.Bytes(), g.Lines())
	}
	if stray := r.StrayRecords(); len(stray) > 0 {
		rec := stray[0]
		fmt.Fprintf(stderr, "error: %s:%d: line outside a game\n", rec.File, rec.Line)
		return 1
	}
	return 0
}

func runEventsDiff(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("events diff", flag.ContinueOnError)
	fs.SetOutput(stderr)
	slot := fs.String("slot", "", "swapped card ref (e.g. 1.12) for A-vs-B divergence checks")
	asJSON := fs.Bool("json", false, "output one JSON object per paired seed")

	reordered := reorderFlags(args, map[string]bool{
		"slot": true,
	})
	if err := fs.Parse(reordered); err != nil {
		return 2
	}
	if fs.NArg() != 2 {
		fmt.Fprintln(stderr, "usage: deck-tuner events diff [--slot S] [--json] A B")
		return 2
	}

	gamesA, err := events.ReadFile(fs.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	gamesB, err := events.ReadFile(fs.Arg(1))
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	res, err := events.Diff(gamesA, gamesB, *slot)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if *asJSON {
		enc := json.NewEncoder(stdout)
		for _, p := range res.Pairs {
			if err := enc.Encode(p); err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
		}
	} else {
		fmt.Fprint(stdout, res.Format())
	}

	if res.FailCount() > 0 {
		return 1
	}
	return 0
}

const planUsage = "usage: deck-tuner plan <experiment.yaml> [-o jobs.jsonl] [--bulk PATH] [--overrides-dir DIR] [--goldfish-out PATH] [--force]"

func runPlan(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(stderr, planUsage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}

	fs := flag.NewFlagSet("plan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outPath := fs.String("o", "", "write jobs to PATH instead of stdout")
	gfIn, err := addGoldfishInputs(fs)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	force := fs.Bool("force", false, "write jobs even when goldfish screen finds no movement")
	goldfishOut := fs.String("goldfish-out", "", "write goldfish.json here (default: <jobs path without .jsonl>.goldfish.json when -o is set)")

	reordered := reorderFlags(args, map[string]bool{
		"o":             true,
		"bulk":          true,
		"overrides-dir": true,
		"goldfish-out":  true,
	})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, planUsage)
		return 2
	}

	exp, err := experiment.Load(fs.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	var (
		planned      []jobs.Job
		primaryCount int
		canaryCount  int
		warns        []string
		screenRes    *plan.ScreenResult
		gfOutPath    string
		gfData       []byte
	)
	switch exp.Mode {
	case experiment.ModeBaseline:
		planned, err = plan.Baseline(exp)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		primaryCount = len(planned)
	case experiment.ModePackage:
		baseJobs, err := jobs.ReadJobs(exp.BaselineJobs)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		planned, err = plan.Package(exp, baseJobs, func(msg string) {
			warns = append(warns, msg)
		})
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		primaryCount = len(baseJobs)
		canaryCount = len(planned) - primaryCount

		if exp.GoldfishScreen != experiment.ScreenOff {
			idx, err := cards.Load(*gfIn.bulk)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					fmt.Fprintf(stderr, "error: bulk card data not found at %s: run `deck-tuner bulk fetch`, or set `goldfish_screen: off` in %s\n", *gfIn.bulk, exp.Path)
					return 1
				}
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			baseDeckPath := baseJobs[0].Seats[baseJobs[0].TestSeat-1].Deck
			baseGF, err := goldfish.LoadDeck(baseDeckPath, idx, *gfIn.overridesDir)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			pkgGF, err := goldfish.LoadDeck(exp.TestDeck, idx, *gfIn.overridesDir)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			screenRes, err = plan.Screen(baseGF, pkgGF, plan.DefaultScreenGames, plan.DefaultScreenSeed)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			if bulkIdx, ok, err := cards.ReadBulkIndex(*gfIn.bulk); err == nil && ok {
				screenRes.Report.CardData = goldfish.CardData{BulkType: bulkIdx.Type, UpdatedAt: bulkIdx.UpdatedAt}
			}

			if screenRes.Outcome == plan.OutcomeNothing {
				if exp.GoldfishScreen == experiment.ScreenRefuse && !*force {
					printGoldfishScreen(stderr, screenRes, "")
					fmt.Fprintln(stderr, "refused: package changes mana/draw slots but moves no goldfish metric (rerun with --force, or set goldfish_screen: warn)")
					return 1
				}
				if *force {
					warns = append(warns, "goldfish screen: package changes mana/draw slots but moves no metric (--force)")
				} else {
					warns = append(warns, "goldfish screen: package changes mana/draw slots but moves no metric (goldfish_screen: warn)")
				}
			}

			gfOutPath = *goldfishOut
			if gfOutPath == "" && *outPath != "" {
				gfOutPath = strings.TrimSuffix(*outPath, ".jsonl") + ".goldfish.json"
			}
			if gfOutPath != "" {
				gfData, err = screenRes.Report.Marshal()
				if err != nil {
					fmt.Fprintf(stderr, "error: %v\n", err)
					return 1
				}
			}
		}
	default:
		fmt.Fprintf(stderr, "error: unsupported mode %q\n", exp.Mode)
		return 1
	}

	if *outPath == "" {
		if err := jobs.WriteJobs(stdout, planned); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	} else {
		if err := writeJobsAtomic(*outPath, planned); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	}
	if gfOutPath != "" {
		if err := writeBytesAtomic(gfOutPath, gfData); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	}

	printPlanSummary(stderr, exp, planned, primaryCount, canaryCount, warns, *outPath, screenRes, gfOutPath)
	return 0
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

const reduceUsage = "usage: deck-tuner reduce --jobs FILE [--jobs FILE ...] --results FILE [--results FILE ...] --out results.sqlite [--rebuild] [--gameplan-dir DIR] EVENTS..."

func runReduce(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(stderr, reduceUsage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}

	fs := flag.NewFlagSet("reduce", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var jobsFiles, resultsFiles stringList
	fs.Var(&jobsFiles, "jobs", "jobs.jsonl file (may be repeated)")
	fs.Var(&resultsFiles, "results", "results.jsonl file (may be repeated)")
	outPath := fs.String("out", "", "output results.sqlite database path")
	rebuild := fs.Bool("rebuild", false, "drop existing tables/views and rebuild database from scratch")
	gameplanDir := fs.String("gameplan-dir", "", "directory of <deck name>.yaml game plans")

	reordered := reorderFlags(args, map[string]bool{
		"jobs":         true,
		"results":      true,
		"out":          true,
		"gameplan-dir": true,
	})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(jobsFiles) == 0 || len(resultsFiles) == 0 || *outPath == "" || fs.NArg() < 1 {
		fmt.Fprintln(stderr, reduceUsage)
		return 2
	}

	summary, err := reduce.Run(reduce.Options{
		JobsPaths:    jobsFiles,
		ResultsPaths: resultsFiles,
		EventsPaths:  fs.Args(),
		OutPath:      *outPath,
		Rebuild:      *rebuild,
		GameplanDir:  *gameplanDir,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	summary.WriteSummary(stderr)
	if summary.Refused > 0 {
		return 1
	}
	return 0
}

func writeJobsAtomic(path string, list []jobs.Job) error {
	var buf bytes.Buffer
	if err := jobs.WriteJobs(&buf, list); err != nil {
		return err
	}
	return writeBytesAtomic(path, buf.Bytes())
}

func writeBytesAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create output dir %s: %w", dir, err)
		}
	}
	tmp, err := os.CreateTemp(dir, ".out-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	renamed := false
	defer func() {
		if !renamed {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", tmpName, err)
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return fmt.Errorf("chmod %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename %s -> %s: %w", tmpName, path, err)
	}
	renamed = true
	return nil
}

func printGoldfishScreen(w io.Writer, res *plan.ScreenResult, gfOutPath string) {
	if res == nil {
		return
	}
	if res.Outcome == plan.OutcomeOutside {
		if gfOutPath != "" {
			fmt.Fprintf(w, "goldfish: %s (report: %s)\n", res.Outcome, gfOutPath)
		} else {
			fmt.Fprintf(w, "goldfish: %s\n", res.Outcome)
		}
		return
	}
	fmt.Fprintf(w, "goldfish: %s (%d games, seed %d)\n", res.Outcome, res.Report.Run.Games, res.Report.Run.Seed)
	if len(res.Visible) == 0 {
		fmt.Fprintln(w, "  visible: none")
	} else {
		fmt.Fprintln(w, "  visible:")
		for _, v := range res.Visible {
			fmt.Fprintf(w, "    %s\n", v)
		}
	}
	if len(res.Moved) > 0 {
		fmt.Fprintln(w, "  moved:")
		for _, m := range res.Moved {
			fmt.Fprintf(w, "    %s\n", m)
		}
	} else {
		fmt.Fprintln(w, "  moved: none")
		if misses := res.ClosestMisses(3); len(misses) > 0 {
			fmt.Fprintln(w, "  closest misses:")
			for _, m := range misses {
				fmt.Fprintf(w, "    %s\n", m)
			}
		}
	}
	if gfOutPath != "" {
		fmt.Fprintf(w, "  report: %s\n", gfOutPath)
	}
}

func printPlanSummary(w io.Writer, exp *experiment.Experiment, planned []jobs.Job, primaryCount, canaryCount int, warns []string, outPath string, screenRes *plan.ScreenResult, gfOutPath string) {
	for _, msg := range warns {
		fmt.Fprintf(w, "warning: %s\n", msg)
	}
	fmt.Fprintf(w, "plan: %s (mode=%s, arm=%s)\n", exp.Experiment, exp.Mode, exp.Arm)
	if exp.Mode == experiment.ModePackage {
		fmt.Fprintf(w, "jobs: %d (%d arm %s, %d canaries)\n", len(planned), primaryCount, exp.Arm, canaryCount)
	} else {
		fmt.Fprintf(w, "jobs: %d\n", len(planned))
	}

	primary := planned[:primaryCount]
	if len(primary) > 0 {
		minSeed, maxSeed := primary[0].Seed, primary[0].Seed
		for _, j := range primary[1:] {
			if j.Seed < minSeed {
				minSeed = j.Seed
			}
			if j.Seed > maxSeed {
				maxSeed = j.Seed
			}
		}
		fmt.Fprintf(w, "seeds: %d..%d\n", minSeed, maxSeed)
	}
	if outPath != "" {
		fmt.Fprintf(w, "wrote: %s\n", outPath)
	}
	printGoldfishScreen(w, screenRes, gfOutPath)

	var podOrder []string
	counts := make(map[string][4]int)
	podWidth := len("pod")
	for _, j := range primary {
		if _, ok := counts[j.Pod]; !ok {
			podOrder = append(podOrder, j.Pod)
			if len(j.Pod) > podWidth {
				podWidth = len(j.Pod)
			}
		}
		if j.TestSeat >= 1 && j.TestSeat <= 4 {
			c := counts[j.Pod]
			c[j.TestSeat-1]++
			counts[j.Pod] = c
		}
	}

	fmt.Fprintf(w, "%-*s  %5s  %5s  %5s  %5s  %6s\n", podWidth, "pod", "seat1", "seat2", "seat3", "seat4", "total")
	for _, pod := range podOrder {
		c := counts[pod]
		total := c[0] + c[1] + c[2] + c[3]
		fmt.Fprintf(w, "%-*s  %5d  %5d  %5d  %5d  %6d\n", podWidth, pod, c[0], c[1], c[2], c[3], total)
	}
}

// reorderFlags moves known value-taking flags before positional args so users can write
// either `deck --base a.json list.txt` or `deck list.txt --base a.json`.
func reorderFlags(args []string, valueFlags map[string]bool) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			pos = append(pos, args[i:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			name := strings.TrimLeft(arg, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				flags = append(flags, arg)
				continue
			}
			flags = append(flags, arg)
			if valueFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		pos = append(pos, arg)
	}
	return append(flags, pos...)
}

var reportRoleOrder = []string{
	"land",
	"ramp",
	"draw",
	"removal",
	"wipe",
	"counter",
	"protection",
	"defence",
	"threat",
	"engine",
	"utility_land",
}

func printDeckReport(stdout, stderr io.Writer, res *deckjson.BuildResult, jsonPath, dckPath string, wrote bool) {
	d := res.Deck
	cmdNames := make([]string, len(d.Commanders))
	for i, c := range d.Commanders {
		cmdNames[i] = c.Name
	}

	fmt.Fprintf(stdout, "deck: %s (%d commander, %d library, %d total)\n",
		d.Name, len(d.Commanders), len(d.Cards), len(d.Commanders)+len(d.Cards))
	if len(cmdNames) > 0 {
		fmt.Fprintf(stdout, "commander: %s\n", strings.Join(cmdNames, " + "))
	}
	if d.Gameplan != nil {
		fmt.Fprintf(stdout, "gameplan: %s (schema %d)\n", d.Gameplan.Path, d.Gameplan.SchemaVersion)
	} else {
		fmt.Fprintln(stdout, "gameplan: none")
	}
	if wrote {
		fmt.Fprintf(stdout, "written: %s, %s\n", filepath.ToSlash(filepath.Clean(jsonPath)), filepath.ToSlash(filepath.Clean(dckPath)))
	}

	// Counts by role across the library.
	roleCounts := map[string]int{}
	for _, c := range d.Cards {
		for _, r := range c.Roles {
			roleCounts[r]++
		}
	}
	var roleParts []string
	for _, r := range reportRoleOrder {
		roleParts = append(roleParts, fmt.Sprintf("%s=%d", r, roleCounts[r]))
	}
	fmt.Fprintf(stdout, "roles: %s\n", strings.Join(roleParts, "  "))

	// Gameplan validation feedback.
	if res.PlanValidation != nil {
		if len(res.PlanValidation.Events) > 0 {
			fmt.Fprintf(stdout, "events (%d): %s\n", len(res.PlanValidation.Events), strings.Join(res.PlanValidation.Events, ", "))
		}
		if len(res.PlanValidation.Warnings) > 0 {
			fmt.Fprintf(stdout, "plan warnings (%d): %s\n", len(res.PlanValidation.Warnings), strings.Join(res.PlanValidation.Warnings, "; "))
		}
		if len(res.PlanValidation.Errors) > 0 {
			fmt.Fprintf(stderr, "gameplan errors (%d):\n", len(res.PlanValidation.Errors))
			for _, e := range res.PlanValidation.Errors {
				fmt.Fprintf(stderr, "  - %s\n", e)
			}
		}
	}

	// Cards in no group (library cards).
	if d.Gameplan == nil {
		fmt.Fprintf(stdout, "ungrouped: all %d library cards (no game plan)\n", len(d.Cards))
	} else {
		nonland, land := ungroupedSummary(d.Cards)
		fmt.Fprintf(stdout, "ungrouped nonland (%d): %s\n", nonland.total, formatAggregatedNames(nonland))
		fmt.Fprintf(stdout, "ungrouped land (%d): %s\n", land.total, formatAggregatedNames(land))
	}

	if len(d.Unresolved) == 0 {
		fmt.Fprintln(stdout, "unresolved: none")
	} else {
		fmt.Fprintf(stdout, "unresolved (%d): %s\n", len(d.Unresolved), strings.Join(d.Unresolved, ", "))
		for _, detail := range res.UnresolvedDetail {
			fmt.Fprintf(stderr, "error: %s\n", detail)
		}
	}
}

type nameBag struct {
	total  int
	counts map[string]int
}

func ungroupedSummary(list []deckjson.Card) (nonland, land nameBag) {
	nonland.counts = map[string]int{}
	land.counts = map[string]int{}
	for _, c := range list {
		if len(c.Groups) > 0 {
			continue
		}
		if slices.Contains(c.Roles, "land") {
			land.total++
			land.counts[c.Name]++
		} else {
			nonland.total++
			nonland.counts[c.Name]++
		}
	}
	return nonland, land
}

func formatAggregatedNames(bag nameBag) string {
	if bag.total == 0 {
		return "none"
	}
	names := make([]string, 0, len(bag.counts))
	for name := range bag.counts {
		names = append(names, name)
	}
	slices.Sort(names)
	parts := make([]string, len(names))
	for i, name := range names {
		if n := bag.counts[name]; n > 1 {
			parts[i] = fmt.Sprintf("%s (x%d)", name, n)
		} else {
			parts[i] = name
		}
	}
	return strings.Join(parts, ", ")
}
