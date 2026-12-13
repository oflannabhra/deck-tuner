package plan

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/oflannabhra/deck-tuner/internal/deckjson"
	"github.com/oflannabhra/deck-tuner/internal/experiment"
	"github.com/oflannabhra/deck-tuner/internal/jobs"
)

func writeMiniDeck(t *testing.T, path, name string, commanders []deckjson.Card, cards []deckjson.Card) string {
	t.Helper()
	d := &deckjson.DeckJSON{
		SchemaVersion: deckjson.SchemaVersion,
		Name:          name,
		Commanders:    commanders,
		Cards:         cards,
		Unresolved:    []string{},
	}
	if err := d.WriteFile(path); err != nil {
		t.Fatalf("write deck %s: %v", path, err)
	}
	return path
}

func makeCards(prefix string, n int) []deckjson.Card {
	out := make([]deckjson.Card, n)
	for i := 0; i < n; i++ {
		out[i] = deckjson.Card{
			Slot:     i + 1,
			Name:     fmt.Sprintf("%s Card %02d", prefix, i+1),
			OracleID: fmt.Sprintf("%s-oid-%02d", prefix, i+1),
		}
	}
	return out
}

func TestBaselineTwoPods16GamesAndPackageCanaries(t *testing.T) {
	tmp := t.TempDir()
	cmdr := []deckjson.Card{{Name: "The Council of Four", OracleID: "oid-council"}}
	baseCards := makeCards("Base", 15)

	testBase := writeMiniDeck(t, filepath.Join(tmp, "base.deck.json"), "base", cmdr, baseCards)
	opp1 := writeMiniDeck(t, filepath.Join(tmp, "opp1.deck.json"), "opp1", []deckjson.Card{{Name: "Opp1", OracleID: "oid-o1"}}, makeCards("O1", 5))
	opp2 := writeMiniDeck(t, filepath.Join(tmp, "opp2.deck.json"), "opp2", []deckjson.Card{{Name: "Opp2", OracleID: "oid-o2"}}, makeCards("O2", 5))
	opp3 := writeMiniDeck(t, filepath.Join(tmp, "opp3.deck.json"), "opp3", []deckjson.Card{{Name: "Opp3", OracleID: "oid-o3"}}, makeCards("O3", 5))
	opp4 := writeMiniDeck(t, filepath.Join(tmp, "opp4.deck.json"), "opp4", []deckjson.Card{{Name: "Opp4", OracleID: "oid-o4"}}, makeCards("O4", 5))
	opp5 := writeMiniDeck(t, filepath.Join(tmp, "opp5.deck.json"), "opp5", []deckjson.Card{{Name: "Opp5", OracleID: "oid-o5"}}, makeCards("O5", 5))
	opp6 := writeMiniDeck(t, filepath.Join(tmp, "opp6.deck.json"), "opp6", []deckjson.Card{{Name: "Opp6", OracleID: "oid-o6"}}, makeCards("O6", 5))

	baseExp := &experiment.Experiment{
		SchemaVersion:   1,
		Experiment:      "council-base",
		Mode:            experiment.ModeBaseline,
		Arm:             "A",
		TestDeck:        testBase,
		TurnLimitRounds: 30,
		ClockSec:        600,
		AITimeoutSec:    300,
		Pods: []experiment.Pod{
			{ID: "p1", Opponents: []string{opp1, opp2, opp3}},
			{ID: "p2", Opponents: []string{opp4, opp5, opp6}},
		},
		Seeds: experiment.Seeds{Start: 1, Count: 16},
	}

	baseJobs, err := Baseline(baseExp)
	if err != nil {
		t.Fatalf("Baseline: %v", err)
	}
	if len(baseJobs) != 16 {
		t.Fatalf("len(baseJobs) = %d, want 16", len(baseJobs))
	}

	type stratum struct {
		pod  string
		seat int
	}
	counts := make(map[stratum]int)
	for i, j := range baseJobs {
		wantID := fmt.Sprintf("council-base-A-%06d", i)
		if j.JobID != wantID {
			t.Errorf("job %d id = %q, want %q", i, j.JobID, wantID)
		}
		if j.Seed != int64(i+1) {
			t.Errorf("job %d seed = %d, want %d", i, j.Seed, i+1)
		}
		if j.Experiment != "council-base" || j.Arm != "A" {
			t.Errorf("job %d exp/arm = %q/%q", i, j.Experiment, j.Arm)
		}
		if j.TurnLimitRounds != 30 || j.ClockSec != 600 || j.AITimeoutSec != 300 {
			t.Errorf("job %d defaults = %d/%d/%d", i, j.TurnLimitRounds, j.ClockSec, j.AITimeoutSec)
		}
		if j.Seats[j.TestSeat-1].Deck != testBase {
			t.Errorf("job %d test seat %d has %q, want %q", i, j.TestSeat, j.Seats[j.TestSeat-1].Deck, testBase)
		}
		wantOpps := []string{opp1, opp2, opp3}
		if j.Pod == "p2" {
			wantOpps = []string{opp4, opp5, opp6}
		}
		var gotOpps []string
		for sIdx, s := range j.Seats {
			if sIdx != j.TestSeat-1 {
				gotOpps = append(gotOpps, s.Deck)
			}
		}
		if !reflect.DeepEqual(gotOpps, wantOpps) {
			t.Errorf("job %d pod %s seat %d opponents = %v, want %v", i, j.Pod, j.TestSeat, gotOpps, wantOpps)
		}
		counts[stratum{j.Pod, j.TestSeat}]++
	}
	if len(counts) != 8 {
		t.Fatalf("got %d strata, want 8: %+v", len(counts), counts)
	}
	for st, c := range counts {
		if c != 2 {
			t.Errorf("stratum %+v count = %d, want 2", st, c)
		}
	}

	// Give one opponent an ai_profile to verify package preserves it.
	baseJobs[0].Seats[1].AIProfile = "tuned"

	// Package deck with a single clean swap in slot 3 (no warnings).
	pkgCards := makeCards("Base", 15)
	pkgCards[2] = deckjson.Card{Slot: 3, Name: "New Card", OracleID: "new-oid-03"}
	testPkg := writeMiniDeck(t, filepath.Join(tmp, "pkg.deck.json"), "pkg", cmdr, pkgCards)

	// canary_every = 20 -> 16 arm-B + 1 canary (index 0).
	pkgExp20 := &experiment.Experiment{
		SchemaVersion: 1,
		Experiment:    "council-pkg1",
		Mode:          experiment.ModePackage,
		Arm:           "B",
		TestDeck:      testPkg,
		CanaryEvery:   20,
	}
	var warns []string
	pkgJobs, err := Package(pkgExp20, baseJobs, func(w string) { warns = append(warns, w) })
	if err != nil {
		t.Fatalf("Package(20): %v", err)
	}
	if len(warns) != 0 {
		t.Errorf("expected no warnings for single swapped slot, got: %v", warns)
	}
	if len(pkgJobs) != 17 {
		t.Fatalf("len(pkgJobs) = %d, want 17 (16 arm-B + 1 canary)", len(pkgJobs))
	}
	for i := 0; i < 16; i++ {
		pj := pkgJobs[i]
		bj := baseJobs[i]
		wantID := fmt.Sprintf("council-pkg1-B-%06d", i)
		if pj.JobID != wantID {
			t.Errorf("arm-B job %d id = %q, want %q", i, pj.JobID, wantID)
		}
		if pj.Experiment != "council-pkg1" || pj.Arm != "B" {
			t.Errorf("arm-B job %d exp/arm = %q/%q", i, pj.Experiment, pj.Arm)
		}
		if pj.Seed != bj.Seed || pj.Pod != bj.Pod || pj.TestSeat != bj.TestSeat {
			t.Errorf("arm-B job %d mismatch seed/pod/seat", i)
		}
		if pj.TurnLimitRounds != bj.TurnLimitRounds || pj.ClockSec != bj.ClockSec || pj.AITimeoutSec != bj.AITimeoutSec {
			t.Errorf("arm-B job %d defaults mismatch", i)
		}
		if pj.Seats[pj.TestSeat-1].Deck != testPkg {
			t.Errorf("arm-B job %d test seat deck = %q, want %q", i, pj.Seats[pj.TestSeat-1].Deck, testPkg)
		}
		for sIdx := 0; sIdx < 4; sIdx++ {
			if sIdx == pj.TestSeat-1 {
				continue
			}
			if pj.Seats[sIdx] != bj.Seats[sIdx] {
				t.Errorf("arm-B job %d opponent seat %d = %+v, want %+v", i, sIdx+1, pj.Seats[sIdx], bj.Seats[sIdx])
			}
		}
	}
	canary := pkgJobs[16]
	if canary.JobID != "council-base-A-000000-canary" {
		t.Errorf("canary job_id = %q, want council-base-A-000000-canary", canary.JobID)
	}
	if canary.Experiment != "council-pkg1" || canary.Arm != "A" {
		t.Errorf("canary exp/arm = %q/%q, want council-pkg1/A", canary.Experiment, canary.Arm)
	}
	if !reflect.DeepEqual(canary.Seats, baseJobs[0].Seats) || canary.Seed != baseJobs[0].Seed || canary.Pod != baseJobs[0].Pod || canary.TestSeat != baseJobs[0].TestSeat {
		t.Errorf("canary should preserve baseline fields: got %+v, base %+v", canary, baseJobs[0])
	}

	// canary_every = 4 -> 16 arm-B + 4 canaries (indices 0, 4, 8, 12).
	pkgExp4 := *pkgExp20
	pkgExp4.CanaryEvery = 4
	pkgJobs4, err := Package(&pkgExp4, baseJobs, nil)
	if err != nil {
		t.Fatalf("Package(4): %v", err)
	}
	if len(pkgJobs4) != 20 {
		t.Fatalf("len(pkgJobs4) = %d, want 20", len(pkgJobs4))
	}
	wantCanaryIDs := []string{
		"council-base-A-000000-canary",
		"council-base-A-000004-canary",
		"council-base-A-000008-canary",
		"council-base-A-000012-canary",
	}
	for k, wantID := range wantCanaryIDs {
		gotID := pkgJobs4[16+k].JobID
		if gotID != wantID {
			t.Errorf("canary %d id = %q, want %q", k, gotID, wantID)
		}
	}

	// canary_every = 0 -> 16 arm-B + 0 canaries.
	pkgExp0 := *pkgExp20
	pkgExp0.CanaryEvery = 0
	pkgJobs0, err := Package(&pkgExp0, baseJobs, nil)
	if err != nil {
		t.Fatalf("Package(0): %v", err)
	}
	if len(pkgJobs0) != 16 {
		t.Fatalf("len(pkgJobs0) = %d, want 16", len(pkgJobs0))
	}
}

func TestPackageDeckChecks(t *testing.T) {
	tmp := t.TempDir()
	cmdrA := []deckjson.Card{{Name: "Commander A", OracleID: "oid-cmdr-a"}}
	cmdrB := []deckjson.Card{{Name: "Commander B", OracleID: "oid-cmdr-b"}}

	baseCards := makeCards("Base", 15)
	basePath := writeMiniDeck(t, filepath.Join(tmp, "base.deck.json"), "base", cmdrA, baseCards)
	opp1 := writeMiniDeck(t, filepath.Join(tmp, "opp1.deck.json"), "opp1", cmdrB, makeCards("O1", 3))
	opp2 := writeMiniDeck(t, filepath.Join(tmp, "opp2.deck.json"), "opp2", cmdrB, makeCards("O2", 3))
	opp3 := writeMiniDeck(t, filepath.Join(tmp, "opp3.deck.json"), "opp3", cmdrB, makeCards("O3", 3))

	baseJobs := []jobs.Job{
		{
			SchemaVersion: 1,
			JobID:         "b-A-000000",
			Experiment:    "b",
			Arm:           "A",
			Seed:          1,
			Pod:           "p1",
			TestSeat:      1,
			Seats:         []jobs.Seat{{Deck: basePath}, {Deck: opp1}, {Deck: opp2}, {Deck: opp3}},
		},
	}

	t.Run("different commander refused", func(t *testing.T) {
		diffCmdrPath := writeMiniDeck(t, filepath.Join(tmp, "diff-cmdr.deck.json"), "diff", cmdrB, baseCards)
		exp := &experiment.Experiment{
			SchemaVersion: 1,
			Experiment:    "pkg-diff-cmdr",
			Mode:          experiment.ModePackage,
			Arm:           "B",
			TestDeck:      diffCmdrPath,
			CanaryEvery:   20,
		}
		_, err := Package(exp, baseJobs, nil)
		if err == nil || !strings.Contains(err.Error(), "commander") {
			t.Fatalf("expected commander error, got: %v", err)
		}
	})

	t.Run("reassigned slots warns", func(t *testing.T) {
		// Remove slot 1, shift slots 2..15 down by 1, add new card at slot 15.
		shifted := make([]deckjson.Card, 15)
		for i := 0; i < 14; i++ {
			c := baseCards[i+1]
			c.Slot = i + 1
			shifted[i] = c
		}
		shifted[14] = deckjson.Card{Slot: 15, Name: "New Arrival", OracleID: "oid-new"}
		shiftedPath := writeMiniDeck(t, filepath.Join(tmp, "shifted.deck.json"), "shifted", cmdrA, shifted)

		exp := &experiment.Experiment{
			SchemaVersion: 1,
			Experiment:    "pkg-shifted",
			Mode:          experiment.ModePackage,
			Arm:           "B",
			TestDeck:      shiftedPath,
			CanaryEvery:   20,
		}
		var warns []string
		if _, err := Package(exp, baseJobs, func(w string) { warns = append(warns, w) }); err != nil {
			t.Fatalf("Package shifted: %v", err)
		}
		foundReassigned := false
		for _, w := range warns {
			if strings.Contains(w, "deck --base") && strings.Contains(w, "Base Card 02") {
				foundReassigned = true
			}
		}
		if !foundReassigned {
			t.Errorf("expected reassigned-slots warning mentioning deck --base, got: %v", warns)
		}
	})

	t.Run("11 changed slots warns about drift without reassigned warning", func(t *testing.T) {
		// Replace slots 1..11 with 11 brand-new cards; slots 12..15 keep their exact slots.
		drifted := makeCards("Base", 15)
		for i := 0; i < 11; i++ {
			drifted[i] = deckjson.Card{
				Slot:     i + 1,
				Name:     fmt.Sprintf("Swap %02d", i+1),
				OracleID: fmt.Sprintf("swap-oid-%02d", i+1),
			}
		}
		driftedPath := writeMiniDeck(t, filepath.Join(tmp, "drifted.deck.json"), "drifted", cmdrA, drifted)

		exp := &experiment.Experiment{
			SchemaVersion: 1,
			Experiment:    "pkg-drift",
			Mode:          experiment.ModePackage,
			Arm:           "B",
			TestDeck:      driftedPath,
			CanaryEvery:   20,
		}
		var warns []string
		if _, err := Package(exp, baseJobs, func(w string) { warns = append(warns, w) }); err != nil {
			t.Fatalf("Package drift: %v", err)
		}
		if len(warns) != 1 || !strings.Contains(warns[0], "11 slots differ") {
			t.Errorf("expected single drift warning for 11 slots, got: %v", warns)
		}
	})

	t.Run("baseline missing pod or test_seat refused", func(t *testing.T) {
		noPlanJobs := []jobs.Job{
			{
				SchemaVersion: 1,
				JobID:         "hand-0001",
				Seed:          1,
				Seats:         []jobs.Seat{{Deck: basePath}, {Deck: opp1}, {Deck: opp2}, {Deck: opp3}},
			},
		}
		exp := &experiment.Experiment{
			SchemaVersion: 1,
			Experiment:    "pkg-bad-base",
			Mode:          experiment.ModePackage,
			Arm:           "B",
			TestDeck:      basePath,
			CanaryEvery:   20,
		}
		_, err := Package(exp, noPlanJobs, nil)
		if err == nil || !strings.Contains(err.Error(), "not written by plan") {
			t.Fatalf("expected 'not written by plan' error, got: %v", err)
		}
	})

	t.Run("baseline jobs disagree on test deck path", func(t *testing.T) {
		disagree := []jobs.Job{
			baseJobs[0],
			{
				SchemaVersion: 1,
				JobID:         "b-A-000001",
				Experiment:    "b",
				Arm:           "A",
				Seed:          2,
				Pod:           "p1",
				TestSeat:      2,
				Seats:         []jobs.Seat{{Deck: opp1}, {Deck: opp2}, {Deck: opp2}, {Deck: opp3}},
			},
		}
		exp := &experiment.Experiment{
			SchemaVersion: 1,
			Experiment:    "pkg-disagree",
			Mode:          experiment.ModePackage,
			Arm:           "B",
			TestDeck:      basePath,
			CanaryEvery:   20,
		}
		_, err := Package(exp, disagree, nil)
		if err == nil || !strings.Contains(err.Error(), "disagree on test deck path") {
			t.Fatalf("expected disagree error, got: %v", err)
		}
	})
}
