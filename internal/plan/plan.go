package plan

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/oflannabhra/deck-tuner/internal/deckjson"
	"github.com/oflannabhra/deck-tuner/internal/experiment"
	"github.com/oflannabhra/deck-tuner/internal/jobs"
)

// Baseline generates balanced jobs for a baseline experiment, loading every
// referenced deck.json up front to fail early on invalid or missing decks.
func Baseline(e *experiment.Experiment) ([]jobs.Job, error) {
	if e == nil {
		return nil, fmt.Errorf("experiment is nil")
	}
	if e.Mode != experiment.ModeBaseline {
		return nil, fmt.Errorf("Baseline requires mode %q, got %q", experiment.ModeBaseline, e.Mode)
	}
	if len(e.Pods) == 0 {
		return nil, fmt.Errorf("baseline experiment has no pods")
	}
	if e.Seeds.Count <= 0 {
		return nil, fmt.Errorf("seeds.count must be positive, got %d", e.Seeds.Count)
	}
	strata := 4 * len(e.Pods)
	if e.Seeds.Count%strata != 0 {
		return nil, fmt.Errorf("seeds.count (%d) must be a multiple of 4 x pods (%d)", e.Seeds.Count, strata)
	}

	// Validate all referenced deck files early.
	checked := make(map[string]bool)
	loadOnce := func(path string) error {
		if checked[path] {
			return nil
		}
		if _, err := deckjson.LoadFile(path); err != nil {
			return fmt.Errorf("load deck %s: %w", path, err)
		}
		checked[path] = true
		return nil
	}
	if err := loadOnce(e.TestDeck); err != nil {
		return nil, err
	}
	for _, pod := range e.Pods {
		if len(pod.Opponents) != 3 {
			return nil, fmt.Errorf("pod %q must have 3 opponents, got %d", pod.ID, len(pod.Opponents))
		}
		for _, opp := range pod.Opponents {
			if err := loadOnce(opp); err != nil {
				return nil, err
			}
		}
	}

	out := make([]jobs.Job, 0, e.Seeds.Count)
	for i := 0; i < e.Seeds.Count; i++ {
		s := i % strata
		pod := e.Pods[s/4]
		testSeat := s%4 + 1

		seats := make([]jobs.Seat, 4)
		oppIdx := 0
		for seatIdx := 0; seatIdx < 4; seatIdx++ {
			if seatIdx == testSeat-1 {
				seats[seatIdx] = jobs.Seat{Deck: e.TestDeck}
			} else {
				seats[seatIdx] = jobs.Seat{Deck: pod.Opponents[oppIdx]}
				oppIdx++
			}
		}

		out = append(out, jobs.Job{
			SchemaVersion:   jobs.SchemaVersion,
			JobID:           fmt.Sprintf("%s-%s-%06d", e.Experiment, e.Arm, i),
			Experiment:      e.Experiment,
			Arm:             e.Arm,
			Seed:            e.Seeds.Start + int64(i),
			Pod:             pod.ID,
			TestSeat:        testSeat,
			Seats:           seats,
			TurnLimitRounds: e.TurnLimitRounds,
			ClockSec:        e.ClockSec,
			AITimeoutSec:    e.AITimeoutSec,
		})
	}
	return out, nil
}

// Package generates arm-B paired jobs and canary jobs from a baseline job list.
// Non-fatal warnings (slot drift, reassigned slots) are delivered to warn if non-nil.
func Package(e *experiment.Experiment, baseline []jobs.Job, warn func(string)) ([]jobs.Job, error) {
	if e == nil {
		return nil, fmt.Errorf("experiment is nil")
	}
	if e.Mode != experiment.ModePackage {
		return nil, fmt.Errorf("Package requires mode %q, got %q", experiment.ModePackage, e.Mode)
	}
	if e.CanaryEvery < 0 {
		return nil, fmt.Errorf("canary_every must be non-negative, got %d", e.CanaryEvery)
	}
	if len(baseline) == 0 {
		return nil, fmt.Errorf("baseline jobs list is empty")
	}

	for i, bj := range baseline {
		if bj.Pod == "" || bj.TestSeat < 1 || bj.TestSeat > 4 {
			return nil, fmt.Errorf("baseline job %d (%s) is missing pod or test_seat (not written by plan)", i, bj.JobID)
		}
		if len(bj.Seats) != 4 {
			return nil, fmt.Errorf("baseline job %d (%s) has %d seats (want 4)", i, bj.JobID, len(bj.Seats))
		}
	}

	baseTestDeckPath := baseline[0].Seats[baseline[0].TestSeat-1].Deck
	oppPaths := make([]string, 0)
	seenOpp := make(map[string]bool)

	for i, bj := range baseline {
		td := bj.Seats[bj.TestSeat-1].Deck
		if td != baseTestDeckPath {
			return nil, fmt.Errorf("baseline jobs disagree on test deck path: job 0 has %q, job %d (%s) has %q",
				baseTestDeckPath, i, bj.JobID, td)
		}
		for sIdx, seat := range bj.Seats {
			if sIdx == bj.TestSeat-1 {
				continue
			}
			if !seenOpp[seat.Deck] {
				seenOpp[seat.Deck] = true
				oppPaths = append(oppPaths, seat.Deck)
			}
		}
	}

	baseDeck, err := deckjson.LoadFile(baseTestDeckPath)
	if err != nil {
		return nil, fmt.Errorf("load baseline test deck %s: %w", baseTestDeckPath, err)
	}
	pkgDeck, err := deckjson.LoadFile(e.TestDeck)
	if err != nil {
		return nil, fmt.Errorf("load package test deck %s: %w", e.TestDeck, err)
	}

	for _, opp := range oppPaths {
		info, err := os.Stat(opp)
		if err != nil {
			return nil, fmt.Errorf("opponent deck %s: %w", opp, err)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("opponent deck %s is a directory", opp)
		}
	}

	if err := checkPackageDecks(baseDeck, pkgDeck, warn); err != nil {
		return nil, err
	}

	canaryCount := 0
	if e.CanaryEvery > 0 {
		canaryCount = (len(baseline)-1)/e.CanaryEvery + 1
	}
	out := make([]jobs.Job, 0, len(baseline)+canaryCount)

	// Arm-B jobs in baseline order.
	for i, bj := range baseline {
		seats := slices.Clone(bj.Seats)
		seats[bj.TestSeat-1].Deck = e.TestDeck

		out = append(out, jobs.Job{
			SchemaVersion:   jobs.SchemaVersion,
			JobID:           fmt.Sprintf("%s-%s-%06d", e.Experiment, e.Arm, i),
			Experiment:      e.Experiment,
			Arm:             e.Arm,
			Seed:            bj.Seed,
			Pod:             bj.Pod,
			TestSeat:        bj.TestSeat,
			Seats:           seats,
			TurnLimitRounds: bj.TurnLimitRounds,
			ClockSec:        bj.ClockSec,
			AITimeoutSec:    bj.AITimeoutSec,
			Pilot:           bj.Pilot,
		})
	}

	// Canary jobs in baseline order.
	if e.CanaryEvery > 0 {
		for i, bj := range baseline {
			if i%e.CanaryEvery != 0 {
				continue
			}
			canary := bj
			canary.Seats = slices.Clone(bj.Seats)
			canary.JobID = bj.JobID + "-canary"
			canary.Experiment = e.Experiment
			out = append(out, canary)
		}
	}

	return out, nil
}

func checkPackageDecks(base, pkg *deckjson.DeckJSON, warn func(string)) error {
	// Refuse when commanders differ (comparing oracle_ids in order).
	if !commandersMatch(base.Commanders, pkg.Commanders) {
		return fmt.Errorf("package deck commanders (%s) differ from baseline deck commanders (%s)",
			formatCommanders(pkg.Commanders), formatCommanders(base.Commanders))
	}

	baseBySlot := make(map[int]deckjson.Card, len(base.Cards))
	baseCount := make(map[string]int, len(base.Cards))
	nameByOID := make(map[string]string, len(base.Cards))
	for _, c := range base.Cards {
		baseBySlot[c.Slot] = c
		baseCount[c.OracleID]++
		if nameByOID[c.OracleID] == "" {
			nameByOID[c.OracleID] = cardLabel(c)
		}
	}

	pkgBySlot := make(map[int]deckjson.Card, len(pkg.Cards))
	pkgCount := make(map[string]int, len(pkg.Cards))
	for _, c := range pkg.Cards {
		pkgBySlot[c.Slot] = c
		pkgCount[c.OracleID]++
		if c.Name != "" {
			nameByOID[c.OracleID] = c.Name
		} else if nameByOID[c.OracleID] == "" {
			nameByOID[c.OracleID] = c.OracleID
		}
	}

	// Compare slot-by-slot across the union of slots.
	slotSet := make(map[int]struct{}, len(baseBySlot)+len(pkgBySlot))
	for s := range baseBySlot {
		slotSet[s] = struct{}{}
	}
	for s := range pkgBySlot {
		slotSet[s] = struct{}{}
	}

	changedSlots := 0
	sameSlot := make(map[string]int, len(baseCount))
	for s := range slotSet {
		bc, inBase := baseBySlot[s]
		pc, inPkg := pkgBySlot[s]
		if inBase && inPkg && bc.OracleID == pc.OracleID {
			sameSlot[bc.OracleID]++
		} else {
			changedSlots++
		}
	}

	if changedSlots > 10 && warn != nil {
		warn(fmt.Sprintf("%d slots differ from baseline deck (more than 10); check for unintended deck drift", changedSlots))
	}

	var reassigned []string
	for oid, bc := range baseCount {
		pc := pkgCount[oid]
		if pc == 0 {
			continue
		}
		if sameSlot[oid] < min(bc, pc) {
			reassigned = append(reassigned, nameByOID[oid])
		}
	}
	if len(reassigned) > 0 && warn != nil {
		slices.Sort(reassigned)
		shown := reassigned
		suffix := ""
		if len(shown) > 5 {
			shown = shown[:5]
			suffix = ", ..."
		}
		warn(fmt.Sprintf("package deck looks like it was not built with `deck --base`: %d card(s) reassigned slots (%s%s)",
			len(reassigned), strings.Join(shown, ", "), suffix))
	}

	return nil
}

func commandersMatch(a, b []deckjson.Card) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].OracleID != b[i].OracleID {
			return false
		}
	}
	return true
}

func formatCommanders(cs []deckjson.Card) string {
	if len(cs) == 0 {
		return "none"
	}
	parts := make([]string, len(cs))
	for i, c := range cs {
		parts[i] = cardLabel(c)
	}
	return strings.Join(parts, " + ")
}

func cardLabel(c deckjson.Card) string {
	if c.Name != "" {
		return c.Name
	}
	return c.OracleID
}
