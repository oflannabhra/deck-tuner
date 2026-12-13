package events

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReaderPlainGzipAndMagicBytes(t *testing.T) {
	aaA, err := ReadFile(filepath.Join("testdata", "aa_a.events.jsonl"))
	if err != nil {
		t.Fatalf("ReadFile aa_a: %v", err)
	}
	aaB, err := ReadFile(filepath.Join("testdata", "aa_b.events.jsonl"))
	if err != nil {
		t.Fatalf("ReadFile aa_b: %v", err)
	}
	aaBGz, err := ReadFile(filepath.Join("testdata", "aa_b.events.jsonl.gz"))
	if err != nil {
		t.Fatalf("ReadFile aa_b.gz: %v", err)
	}

	if len(aaA) != 2 || len(aaB) != 2 || len(aaBGz) != 2 {
		t.Fatalf("game counts: aaA=%d aaB=%d aaBGz=%d, want 2 each", len(aaA), len(aaB), len(aaBGz))
	}

	// Copy aa_b.events.jsonl.gz to a file WITHOUT .gz suffix to verify magic-byte detection.
	gzBytes, err := os.ReadFile(filepath.Join("testdata", "aa_b.events.jsonl.gz"))
	if err != nil {
		t.Fatalf("read gz bytes: %v", err)
	}
	noSuffix := filepath.Join(t.TempDir(), "magic_only.events.jsonl")
	if err := os.WriteFile(noSuffix, gzBytes, 0o644); err != nil {
		t.Fatalf("write magic_only: %v", err)
	}
	aaBMagic, err := ReadFile(noSuffix)
	if err != nil {
		t.Fatalf("ReadFile magic_only: %v", err)
	}
	if len(aaBMagic) != 2 {
		t.Fatalf("magic_only games = %d, want 2", len(aaBMagic))
	}

	for i := range aaA {
		if Hash(aaA[i]) != Hash(aaB[i]) {
			t.Errorf("game %d: aa_a hash %s != aa_b hash %s", i, Hash(aaA[i]), Hash(aaB[i]))
		}
		if Hash(aaA[i]) != Hash(aaBGz[i]) {
			t.Errorf("game %d: aa_a hash %s != aa_b.gz hash %s", i, Hash(aaA[i]), Hash(aaBGz[i]))
		}
		if Hash(aaA[i]) != Hash(aaBMagic[i]) {
			t.Errorf("game %d: aa_a hash %s != magic_only hash %s", i, Hash(aaA[i]), Hash(aaBMagic[i]))
		}
	}

	// A file with .gz suffix that is not valid gzip should return an error.
	badGz := filepath.Join(t.TempDir(), "corrupt.events.jsonl.gz")
	if err := os.WriteFile(badGz, []byte("not gzip data\n"), 0o644); err != nil {
		t.Fatalf("write corrupt gz: %v", err)
	}
	if _, err := Open(badGz); err == nil {
		t.Error("expected error opening invalid .gz file, got nil")
	}
}

func TestValidFixturesAndAllKindsCovered(t *testing.T) {
	files := []string{
		filepath.Join("testdata", "aa_a.events.jsonl"),
		filepath.Join("testdata", "aa_b.events.jsonl"),
		filepath.Join("testdata", "aa_b.events.jsonl.gz"),
		filepath.Join("testdata", "ab_a.events.jsonl"),
		filepath.Join("testdata", "ab_b.events.jsonl"),
	}

	seenKinds := map[string]bool{}
	for _, f := range files {
		st, valErrs, err := ValidateFile(f)
		if err != nil {
			t.Fatalf("ValidateFile(%s) io err: %v", f, err)
		}
		if len(valErrs) > 0 {
			t.Errorf("ValidateFile(%s) got %d errors: %v", f, len(valErrs), valErrs)
		}
		if st.Games == 0 {
			t.Errorf("ValidateFile(%s): expected games > 0", f)
		}

		games, err := ReadFile(f)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", f, err)
		}
		for _, g := range games {
			for _, rec := range g.Records {
				seenKinds[rec.K] = true
			}
		}
	}

	allKinds := []string{
		"game_start", "opening", "turn", "snap", "draw", "zone", "shuffle",
		"land", "cast", "activate", "trigger", "fizzled", "countered",
		"attack", "block", "damage", "life", "token", "counter", "sacrifice",
		"lose", "game_end",
	}
	for _, k := range allKinds {
		if !seenKinds[k] {
			t.Errorf("record kind %q never used in valid testdata fixtures", k)
		}
	}
}

func TestValidateBadFixture(t *testing.T) {
	path := filepath.Join("testdata", "bad.events.jsonl")
	_, errs, err := ValidateFile(path)
	if err != nil {
		t.Fatalf("ValidateFile(bad) io err: %v", err)
	}

	wantSubstrings := []struct {
		line int
		sub  string
	}{
		{1, "outside a game"},
		{3, "unknown record kind"},
		{4, "invalid card ref"},
		{5, `missing required key "c"`},
		{6, "decreased"},
		{9, "missing game_end"},
	}

	if len(errs) != len(wantSubstrings) {
		t.Fatalf("got %d errors, want %d:\n%v", len(errs), len(wantSubstrings), errs)
	}
	for i, want := range wantSubstrings {
		got := errs[i]
		if got.File != path {
			t.Errorf("err[%d].File = %q, want %q", i, got.File, path)
		}
		if got.Line != want.line {
			t.Errorf("err[%d].Line = %d, want %d (reason: %s)", i, got.Line, want.line, got.Reason)
		}
		if !strings.Contains(got.Reason, want.sub) {
			t.Errorf("err[%d].Reason = %q, want substring %q", i, got.Reason, want.sub)
		}
	}
}

func TestIsValidRef(t *testing.T) {
	cases := []struct {
		ref  string
		want bool
	}{
		{"1.1", true},
		{"1.12", true},
		{"4.99", true},
		{"1.c1", true},
		{"4.c2", true},
		{"t1", true},
		{"t42", true},
		{"x1", true},
		{"x100", true},
		{"", false},
		{"0.1", false},
		{"5.1", false},
		{"1.0", false},
		{"1.01", false},
		{"1.100", false},
		{"1.c0", false},
		{"1.c3", false},
		{"t0", false},
		{"t01", false},
		{"x0", false},
		{"x01", false},
		{"bad", false},
	}
	for _, tc := range cases {
		if got := IsValidRef(tc.ref); got != tc.want {
			t.Errorf("IsValidRef(%q) = %v, want %v", tc.ref, got, tc.want)
		}
	}
}

func TestValidateEdgeCases(t *testing.T) {
	validStart := `{"k":"game_start","schema_version":1,"job_id":"j1","seed":1,"turn_limit_rounds":30,"engine":{"name":"forge","version":"1","build":"b","java":"17"},"first_seat":1,"seats":[{"seat":1,"deck":"d1","deck_sha256":"a","commanders":["C1"],"slots":["Island"],"library":[1]},{"seat":2,"deck":"d2","deck_sha256":"b","commanders":["C2"],"slots":["Forest"],"library":[1]},{"seat":3,"deck":"d3","deck_sha256":"c","commanders":["C3"],"slots":["Plains"],"library":[1]},{"seat":4,"deck":"d4","deck_sha256":"d","commanders":["C4"],"slots":["Swamp"],"library":[1]}]}`
	validEnd := `{"k":"game_end","t":1,"end_reason":"win","winner":1,"places":[1,2,3,4],"rounds":1}`

	cases := []struct {
		name    string
		lines   []string
		wantErr string // empty means valid
	}{
		{
			name: "unknown extra keys allowed",
			lines: []string{
				`{"k":"game_start","schema_version":1,"job_id":"j1","seed":1,"turn_limit_rounds":30,"engine":{"name":"forge","version":"1","build":"b","java":"17"},"first_seat":1,"seats":[{"seat":1,"deck":"d1","deck_sha256":"a","commanders":["C1"],"slots":["Island"],"library":[1],"future_seat_key":true},{"seat":2,"deck":"d2","deck_sha256":"b","commanders":["C2"],"slots":["Forest"],"library":[1]},{"seat":3,"deck":"d3","deck_sha256":"c","commanders":["C3"],"slots":["Plains"],"library":[1]},{"seat":4,"deck":"d4","deck_sha256":"d","commanders":["C4"],"slots":["Swamp"],"library":[1]}],"extra_key":"ok"}`,
				`{"k":"land","t":1,"ph":"main1","seat":1,"c":"1.1","future_field":[1,2,3]}`,
				validEnd,
			},
			wantErr: "",
		},
		{
			name: "wrong schema_version",
			lines: []string{
				strings.Replace(validStart, `"schema_version":1`, `"schema_version":2`, 1),
				validEnd,
			},
			wantErr: `"schema_version" must be 1`,
		},
		{
			name: "invalid phase",
			lines: []string{
				validStart,
				`{"k":"land","t":1,"ph":"declare_attackers","seat":1,"c":"1.1"}`,
				validEnd,
			},
			wantErr: `invalid phase "declare_attackers"`,
		},
		{
			name: "invalid seat 0",
			lines: []string{
				validStart,
				`{"k":"land","t":1,"ph":"main1","seat":0,"c":"1.1"}`,
				validEnd,
			},
			wantErr: `seat (1-4)`,
		},
		{
			name: "negative t",
			lines: []string{
				validStart,
				`{"k":"land","t":-1,"ph":"main1","seat":1,"c":"1.1"}`,
				validEnd,
			},
			wantErr: `non-negative integer`,
		},
		{
			name: "null life and null sacrifice cost allowed",
			lines: []string{
				validStart,
				`{"k":"snap","t":1,"ph":"main1","seat":1,"lands":1,"mana":1,"hand":[],"lib":0,"creatures":0,"power":0,"cmdr_castable":false,"life":[40,null,35,null]}`,
				`{"k":"sacrifice","t":1,"ph":"main1","seat":1,"c":"1.1","cost":null}`,
				validEnd,
			},
			wantErr: "",
		},
		{
			name: "back-to-back game_start flags missing game_end",
			lines: []string{
				validStart,
				validStart,
				validEnd,
			},
			wantErr: "missing game_end",
		},
		{
			name: "invalid cast from zone",
			lines: []string{
				validStart,
				`{"k":"cast","t":1,"ph":"main1","seat":1,"c":"1.1","from":"battlefield","mv":1,"x":null,"paid":1,"free":false,"copy":false,"targets":[]}`,
				validEnd,
			},
			wantErr: `invalid cast "from" zone`,
		},
		{
			name: "invalid cmdr_owner_hand ref",
			lines: []string{
				validStart,
				`{"k":"activate","t":1,"ph":"main1","seat":1,"c":"1.1","paid":0,"targets":["2.c1"],"cmdr_owner_hand":["badref"]}`,
				validEnd,
			},
			wantErr: "invalid card ref",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			content := strings.Join(tc.lines, "\n") + "\n"
			r, err := NewReader(strings.NewReader(content), tc.name+".jsonl")
			if err != nil {
				t.Fatalf("NewReader: %v", err)
			}
			_, errs, err := ValidateReader(r)
			if err != nil {
				t.Fatalf("ValidateReader io err: %v", err)
			}
			if tc.wantErr == "" {
				if len(errs) != 0 {
					t.Fatalf("expected 0 errors, got %v", errs)
				}
				return
			}
			if len(errs) == 0 {
				t.Fatalf("expected error containing %q, got none", tc.wantErr)
			}
			found := false
			for _, e := range errs {
				if strings.Contains(e.Reason, tc.wantErr) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("errors %v do not contain %q", errs, tc.wantErr)
			}
		})
	}
}

func TestHashStabilityAndExactBytes(t *testing.T) {
	games, err := ReadFile(filepath.Join("testdata", "aa_a.events.jsonl"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	for i, g := range games {
		var raw, play bytes.Buffer
		for j, rec := range g.Records {
			if len(rec.Raw) == 0 || rec.Raw[len(rec.Raw)-1] != '\n' {
				t.Errorf("game %d line %d missing trailing newline", i, rec.Line)
			}
			raw.Write(rec.Raw)
			if j > 0 {
				play.Write(rec.Raw)
			}
		}
		sum := sha256.Sum256(play.Bytes())
		want := hex.EncodeToString(sum[:])
		if got := Hash(g); got != want {
			t.Errorf("game %d Hash() = %s, want %s", i, got, want)
		}
		if g.Bytes() != raw.Len() {
			t.Errorf("game %d Bytes() = %d, want %d", i, g.Bytes(), raw.Len())
		}
	}
	if Hash(games[0]) == Hash(games[1]) {
		t.Error("expected different games to have different hashes")
	}
}

func TestStatsPercentilesAndOverBudget(t *testing.T) {
	cases := []struct {
		name       string
		sizes      []int
		wantMed    int
		wantP90    int
		wantMax    int
		wantBudget int
	}{
		{
			name:  "empty",
			sizes: nil,
		},
		{
			name:       "single under budget",
			sizes:      []int{1024},
			wantMed:    1024,
			wantP90:    1024,
			wantMax:    1024,
			wantBudget: 0,
		},
		{
			name:       "budget boundary exact vs over",
			sizes:      []int{1000, BudgetBytes, BudgetBytes + 1},
			wantMed:    BudgetBytes,
			wantP90:    BudgetBytes + 1,
			wantMax:    BudgetBytes + 1,
			wantBudget: 1,
		},
		{
			name:       "ten games unsorted",
			sizes:      []int{100, 10, 90, 20, 80, 30, 70, 40, 60, 50},
			wantMed:    50,
			wantP90:    90,
			wantMax:    100,
			wantBudget: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var perGame []GameStats
			for i, sz := range tc.sizes {
				perGame = append(perGame, GameStats{Seed: int64(i + 1), Bytes: sz, Lines: 10})
			}
			st := ComputeStats("test.jsonl", perGame)
			if st.Games != len(tc.sizes) {
				t.Errorf("Games = %d, want %d", st.Games, len(tc.sizes))
			}
			if st.MedianBytes != tc.wantMed {
				t.Errorf("MedianBytes = %d, want %d", st.MedianBytes, tc.wantMed)
			}
			if st.P90Bytes != tc.wantP90 {
				t.Errorf("P90Bytes = %d, want %d", st.P90Bytes, tc.wantP90)
			}
			if st.MaxBytes != tc.wantMax {
				t.Errorf("MaxBytes = %d, want %d", st.MaxBytes, tc.wantMax)
			}
			if st.OverBudget != tc.wantBudget {
				t.Errorf("OverBudget = %d, want %d", st.OverBudget, tc.wantBudget)
			}
		})
	}

	// Generate big.events.jsonl (> BudgetBytes) and verify ValidateFile stats.
	bigPath := filepath.Join(t.TempDir(), "big.events.jsonl")
	var buf bytes.Buffer
	buf.WriteString(`{"k":"game_start","schema_version":1,"job_id":"big-0001","seed":1,"turn_limit_rounds":30,"engine":{"name":"forge","version":"1","build":"b","java":"17"},"first_seat":1,"seats":[{"seat":1,"deck":"d1","deck_sha256":"a","commanders":["C1"],"slots":["Island"],"library":[1]},{"seat":2,"deck":"d2","deck_sha256":"b","commanders":["C2"],"slots":["Forest"],"library":[1]},{"seat":3,"deck":"d3","deck_sha256":"c","commanders":["C3"],"slots":["Plains"],"library":[1]},{"seat":4,"deck":"d4","deck_sha256":"d","commanders":["C4"],"slots":["Swamp"],"library":[1]}]}` + "\n")
	for i := 1; buf.Len() <= BudgetBytes+1024; i++ {
		fmt.Fprintf(&buf, `{"k":"draw","t":%d,"ph":"draw","seat":1,"c":"1.1","by":null}`+"\n", i)
	}
	buf.WriteString(`{"k":"game_end","t":9999,"end_reason":"turn_cap","winner":null,"places":[1,2,3,4],"rounds":2500}` + "\n")

	if err := os.WriteFile(bigPath, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write big.events.jsonl: %v", err)
	}

	st, valErrs, err := ValidateFile(bigPath)
	if err != nil {
		t.Fatalf("ValidateFile(big): %v", err)
	}
	if len(valErrs) != 0 {
		t.Fatalf("ValidateFile(big) unexpected errors: %v", valErrs)
	}
	if st.Games != 1 || st.OverBudget != 1 || st.MaxBytes <= BudgetBytes {
		t.Errorf("unexpected big stats: %+v", st)
	}
}

func TestDiffAAAndABFixtures(t *testing.T) {
	// A-vs-A: byte-identical games.
	aaA, err := ReadFile(filepath.Join("testdata", "aa_a.events.jsonl"))
	if err != nil {
		t.Fatalf("ReadFile aa_a: %v", err)
	}
	aaB, err := ReadFile(filepath.Join("testdata", "aa_b.events.jsonl.gz"))
	if err != nil {
		t.Fatalf("ReadFile aa_b.gz: %v", err)
	}
	aaRes, err := Diff(aaA, aaB, "")
	if err != nil {
		t.Fatalf("Diff aa: %v", err)
	}
	if len(aaRes.Pairs) != 2 || aaRes.IdenticalCount() != 2 || aaRes.FailCount() != 0 || aaRes.UnpairedCount() != 0 {
		t.Fatalf("unexpected aa diff result: %+v", aaRes)
	}

	// A-vs-B with --slot 1.12.
	abA, err := ReadFile(filepath.Join("testdata", "ab_a.events.jsonl"))
	if err != nil {
		t.Fatalf("ReadFile ab_a: %v", err)
	}
	abB, err := ReadFile(filepath.Join("testdata", "ab_b.events.jsonl"))
	if err != nil {
		t.Fatalf("ReadFile ab_b: %v", err)
	}

	abRes, err := Diff(abA, abB, "1.12")
	if err != nil {
		t.Fatalf("Diff ab: %v", err)
	}
	if len(abRes.Pairs) != 4 {
		t.Fatalf("pairs = %d, want 4", len(abRes.Pairs))
	}

	type wantPair struct {
		seed         int64
		identical    bool
		diffIndex    int // -1 if nil
		slotMentionA int // -1 if nil
		slotMentionB int // -1 if nil
		libMoveA     int // -1 if nil
		libMoveB     int // -1 if nil
		pass         bool
	}
	wants := []wantPair{
		{seed: 1, identical: false, diffIndex: 9, slotMentionA: 8, slotMentionB: 8, libMoveA: -1, libMoveB: -1, pass: true},
		{seed: 2, identical: false, diffIndex: 5, slotMentionA: 8, slotMentionB: 8, libMoveA: -1, libMoveB: -1, pass: false},
		{seed: 3, identical: false, diffIndex: 6, slotMentionA: -1, slotMentionB: -1, libMoveA: 4, libMoveB: 4, pass: true},
		{seed: 4, identical: true, diffIndex: -1, slotMentionA: -1, slotMentionB: -1, libMoveA: -1, libMoveB: -1, pass: true},
	}

	ptrVal := func(p *int) int {
		if p == nil {
			return -1
		}
		return *p
	}

	for i, w := range wants {
		got := abRes.Pairs[i]
		if got.Seed != w.seed ||
			got.Identical != w.identical ||
			ptrVal(got.DiffIndex) != w.diffIndex ||
			ptrVal(got.SlotMentionA) != w.slotMentionA ||
			ptrVal(got.SlotMentionB) != w.slotMentionB ||
			ptrVal(got.LibMoveA) != w.libMoveA ||
			ptrVal(got.LibMoveB) != w.libMoveB ||
			got.Pass != w.pass {
			t.Errorf("seed %d mismatch:\n  got:  %+v (diff=%d slotA=%d slotB=%d libA=%d libB=%d)\n  want: %+v",
				w.seed, got, ptrVal(got.DiffIndex), ptrVal(got.SlotMentionA), ptrVal(got.SlotMentionB), ptrVal(got.LibMoveA), ptrVal(got.LibMoveB), w)
		}
	}

	if abRes.PassCount() != 3 || abRes.FailCount() != 1 || abRes.IdenticalCount() != 1 || abRes.DifferCount() != 3 {
		t.Errorf("summary counts wrong: pass=%d fail=%d identical=%d differ=%d",
			abRes.PassCount(), abRes.FailCount(), abRes.IdenticalCount(), abRes.DifferCount())
	}

	// Without --slot, any differing pair fails.
	abNoSlot, err := Diff(abA, abB, "")
	if err != nil {
		t.Fatalf("Diff ab no-slot: %v", err)
	}
	if abNoSlot.PassCount() != 1 || abNoSlot.FailCount() != 3 {
		t.Errorf("no-slot counts: pass=%d fail=%d, want 1/3", abNoSlot.PassCount(), abNoSlot.FailCount())
	}
}

func TestDiffDuplicateSeedUnpairedAndNestedSlot(t *testing.T) {
	aaA, err := ReadFile(filepath.Join("testdata", "aa_a.events.jsonl"))
	if err != nil {
		t.Fatalf("ReadFile aa_a: %v", err)
	}

	// Same seed under the same job_id: a replayed job, the last copy wins.
	replay := []*Game{aaA[0], aaA[0]}
	if _, err := Diff(replay, aaA, ""); err != nil {
		t.Errorf("replayed job: unexpected error %v", err)
	}

	// Same seed under two job_ids in one file -> error.
	other := *aaA[0]
	other.JobID = aaA[0].JobID + "-other"
	dup := []*Game{aaA[0], &other}
	if _, err := Diff(dup, aaA, ""); err == nil || !strings.Contains(err.Error(), "duplicate seed") {
		t.Errorf("expected duplicate seed error, got %v", err)
	}

	// Unpaired seeds -> listed, not errors.
	unpairedRes, err := Diff(aaA[:1], aaA[1:], "")
	if err != nil {
		t.Fatalf("Diff unpaired: %v", err)
	}
	if len(unpairedRes.Pairs) != 0 || len(unpairedRes.UnpairedA) != 1 || len(unpairedRes.UnpairedB) != 1 || unpairedRes.UnpairedCount() != 2 {
		t.Errorf("unexpected unpaired result: %+v", unpairedRes)
	}

	// Invalid --slot ref -> error.
	if _, err := Diff(aaA, aaA, "t1"); err == nil {
		t.Error("expected error for non-seat slot ref t1")
	}

	// Nested array mention (e.g. opening hands [["1.12"]]) is found at index 0.
	mkGame := func(lib []int, extraLine string) *Game {
		var buf bytes.Buffer
		fmt.Fprintf(&buf, `{"k":"game_start","schema_version":1,"job_id":"j","seed":7,"turn_limit_rounds":30,"engine":{"name":"forge","version":"1","build":"b","java":"17"},"first_seat":1,"seats":[{"seat":1,"deck":"d1","deck_sha256":"a","commanders":["C1"],"slots":["Island"],"library":[%d]},{"seat":2,"deck":"d2","deck_sha256":"b","commanders":["C2"],"slots":["Forest"],"library":[1]},{"seat":3,"deck":"d3","deck_sha256":"c","commanders":["C3"],"slots":["Plains"],"library":[1]},{"seat":4,"deck":"d4","deck_sha256":"d","commanders":["C4"],"slots":["Swamp"],"library":[1]}]}`+"\n", lib[0])
		buf.WriteString(`{"k":"opening","t":1,"ph":"untap","hands":[["1.12"],["2.1"],["3.1"],["4.1"]],"mulligans":[0,0,0,0]}` + "\n")
		buf.WriteString(extraLine + "\n")
		buf.WriteString(`{"k":"game_end","t":1,"end_reason":"win","winner":1,"places":[1,2,3,4],"rounds":1}` + "\n")
		r, err := NewReader(&buf, "mem.jsonl")
		if err != nil {
			t.Fatalf("NewReader: %v", err)
		}
		games, err := ReadAll(r)
		if err != nil {
			t.Fatalf("ReadAll: %v", err)
		}
		return games[0]
	}

	gA := mkGame([]int{12}, `{"k":"land","t":1,"ph":"main1","seat":1,"c":"1.1"}`)
	gB := mkGame([]int{12}, `{"k":"land","t":1,"ph":"main1","seat":1,"c":"1.2"}`)
	res, err := Diff([]*Game{gA}, []*Game{gB}, "1.12")
	if err != nil {
		t.Fatalf("Diff nested: %v", err)
	}
	p := res.Pairs[0]
	if p.SlotMentionA == nil || *p.SlotMentionA != 0 || p.SlotMentionB == nil || *p.SlotMentionB != 0 || !p.Pass {
		t.Errorf("nested slot mention check failed: %+v", p)
	}

	// Differing library in game_start must fail even with --slot.
	gBadLib := mkGame([]int{11}, `{"k":"land","t":1,"ph":"main1","seat":1,"c":"1.1"}`)
	libRes, err := Diff([]*Game{gA}, []*Game{gBadLib}, "1.12")
	if err != nil {
		t.Fatalf("Diff bad lib: %v", err)
	}
	if !libRes.Pairs[0].GameStartDiff || libRes.Pairs[0].Pass {
		t.Errorf("expected GameStartDiff and fail, got %+v", libRes.Pairs[0])
	}
}

func TestNewReaderGzipStreamNoName(t *testing.T) {
	plain, err := os.ReadFile(filepath.Join("testdata", "aa_a.events.jsonl"))
	if err != nil {
		t.Fatalf("read aa_a: %v", err)
	}
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	if _, err := gw.Write(plain); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	r, err := NewReader(&gzBuf, "")
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	games, err := ReadAll(r)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if len(games) != 2 {
		t.Fatalf("games = %d, want 2", len(games))
	}
}
