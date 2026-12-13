package jobs

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestJobsRoundTripAndFieldOrder(t *testing.T) {
	in := []Job{
		{
			SchemaVersion: SchemaVersion,
			JobID:         "exp-A-000000",
			Experiment:    "exp",
			Arm:           "A",
			Seed:          0,
			Pod:           "p1",
			TestSeat:      1,
			Seats: []Seat{
				{Deck: "decks/a&b.deck.json"},
				{Deck: "decks/opp1.deck.json", AIProfile: "default"},
				{Deck: "decks/opp2.deck.json"},
				{Deck: "decks/opp3.deck.json"},
			},
			TurnLimitRounds: 30,
			ClockSec:        600,
			AITimeoutSec:    300,
			Pilot:           "sim",
		},
		{
			SchemaVersion: SchemaVersion,
			JobID:         "exp-A-000001",
			Experiment:    "exp",
			Arm:           "A",
			Seed:          -42,
			Pod:           "p1",
			TestSeat:      2,
			Seats: []Seat{
				{Deck: "decks/opp1.deck.json"},
				{Deck: "decks/a&b.deck.json"},
				{Deck: "decks/opp2.deck.json"},
				{Deck: "decks/opp3.deck.json"},
			},
		},
	}

	var buf bytes.Buffer
	if err := WriteJobs(&buf, in); err != nil {
		t.Fatalf("WriteJobs: %v", err)
	}

	raw := buf.String()
	// Ensure no HTML escaping of '&'.
	if strings.Contains(raw, `\u0026`) {
		t.Fatalf("expected no HTML escaping in output: %s", raw)
	}
	// Check exact JSON key order on line 1.
	lines := strings.Split(strings.TrimSuffix(raw, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2", len(lines))
	}
	wantLine0 := `{"schema_version":1,"job_id":"exp-A-000000","experiment":"exp","arm":"A","seed":0,"pod":"p1","test_seat":1,"seats":[{"deck":"decks/a&b.deck.json"},{"deck":"decks/opp1.deck.json","ai_profile":"default"},{"deck":"decks/opp2.deck.json"},{"deck":"decks/opp3.deck.json"}],"turn_limit_rounds":30,"clock_sec":600,"ai_timeout_sec":300,"pilot":"sim"}`
	if lines[0] != wantLine0 {
		t.Errorf("line 0 mismatch:\ngot:  %s\nwant: %s", lines[0], wantLine0)
	}
	// Line 2 omits optional fields.
	wantLine1 := `{"schema_version":1,"job_id":"exp-A-000001","experiment":"exp","arm":"A","seed":-42,"pod":"p1","test_seat":2,"seats":[{"deck":"decks/opp1.deck.json"},{"deck":"decks/a&b.deck.json"},{"deck":"decks/opp2.deck.json"},{"deck":"decks/opp3.deck.json"}]}`
	if lines[1] != wantLine1 {
		t.Errorf("line 1 mismatch:\ngot:  %s\nwant: %s", lines[1], wantLine1)
	}

	tmp := filepath.Join(t.TempDir(), "jobs.jsonl")
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write temp jobs: %v", err)
	}
	got, err := ReadJobs(tmp)
	if err != nil {
		t.Fatalf("ReadJobs: %v", err)
	}
	if !reflect.DeepEqual(got, in) {
		t.Errorf("round-trip mismatch:\ngot:  %+v\nwant: %+v", got, in)
	}
}

func TestReadJobsPhase3WithoutPodOrTestSeatAndUnknownFields(t *testing.T) {
	input := "\n" +
		`{"schema_version":1,"job_id":"phase3-aa-a-0042","experiment":"phase3-aa","arm":"A","seed":42,` +
		`"seats":[{"deck":"d1"},{"deck":"d2"},{"deck":"d3"},{"deck":"d4"}],` +
		`"turn_limit_rounds":30,"clock_sec":600,"ai_timeout_sec":300,"placements":[],"future_key":123}` + "\n\n"

	got, err := ReadJobsFrom(strings.NewReader(input), "phase3.jsonl")
	if err != nil {
		t.Fatalf("ReadJobsFrom: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len(got) = %d, want 1", len(got))
	}
	j := got[0]
	if j.JobID != "phase3-aa-a-0042" || j.Seed != 42 || j.Pod != "" || j.TestSeat != 0 {
		t.Errorf("unexpected job: %+v", j)
	}
	if j.TurnLimitRounds != 30 || j.ClockSec != 600 || j.AITimeoutSec != 300 {
		t.Errorf("unexpected defaults: %+v", j)
	}
}

func TestReadJobsErrors(t *testing.T) {
	validSeats := `"seats":[{"deck":"d1"},{"deck":"d2"},{"deck":"d3"},{"deck":"d4"}]`
	cases := []struct {
		name    string
		input   string
		wantSub string
	}{
		{
			name:    "bad JSON",
			input:   `{bad json`,
			wantSub: "test.jsonl:1:",
		},
		{
			name:    "non-object JSON",
			input:   `[1,2,3]`,
			wantSub: "test.jsonl:1:",
		},
		{
			name:    "wrong schema_version",
			input:   `{"schema_version":2,"job_id":"j1","seed":1,` + validSeats + `}`,
			wantSub: "test.jsonl:1: unsupported schema_version 2",
		},
		{
			name:    "missing schema_version",
			input:   `{"job_id":"j1","seed":1,` + validSeats + `}`,
			wantSub: "test.jsonl:1: unsupported schema_version 0",
		},
		{
			name:    "missing job_id",
			input:   `{"schema_version":1,"seed":1,` + validSeats + `}`,
			wantSub: "test.jsonl:1: missing job_id",
		},
		{
			name:    "bad job_id chars",
			input:   `{"schema_version":1,"job_id":"bad/id","seed":1,` + validSeats + `}`,
			wantSub: "test.jsonl:1: invalid job_id",
		},
		{
			name:    "missing seed",
			input:   `{"schema_version":1,"job_id":"j1",` + validSeats + `}`,
			wantSub: "test.jsonl:1: missing seed",
		},
		{
			name:    "too few seats",
			input:   `{"schema_version":1,"job_id":"j1","seed":1,"seats":[{"deck":"d1"},{"deck":"d2"},{"deck":"d3"}]}`,
			wantSub: "test.jsonl:1: expected 4 seats, got 3",
		},
		{
			name:    "too many seats",
			input:   `{"schema_version":1,"job_id":"j1","seed":1,"seats":[{"deck":"d1"},{"deck":"d2"},{"deck":"d3"},{"deck":"d4"},{"deck":"d5"}]}`,
			wantSub: "test.jsonl:1: expected 4 seats, got 5",
		},
		{
			name:    "empty deck path",
			input:   `{"schema_version":1,"job_id":"j1","seed":1,"seats":[{"deck":"d1"},{"deck":""},{"deck":"d3"},{"deck":"d4"}]}`,
			wantSub: "test.jsonl:1: seat 2 has empty deck path",
		},
		{
			name:    "test_seat negative",
			input:   `{"schema_version":1,"job_id":"j1","seed":1,"test_seat":-1,` + validSeats + `}`,
			wantSub: "test.jsonl:1: test_seat -1 out of range",
		},
		{
			name:    "test_seat too large",
			input:   `{"schema_version":1,"job_id":"j1","seed":1,"test_seat":5,` + validSeats + `}`,
			wantSub: "test.jsonl:1: test_seat 5 out of range",
		},
		{
			name: "duplicate job_id",
			input: `{"schema_version":1,"job_id":"j1","seed":1,` + validSeats + "}\n" +
				`{"schema_version":1,"job_id":"j1","seed":2,` + validSeats + `}`,
			wantSub: "test.jsonl:2: duplicate job_id",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ReadJobsFrom(strings.NewReader(tc.input), "test.jsonl")
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestReadResultsIncludingNullWinnerAndDuplicateLastWins(t *testing.T) {
	input := strings.Join([]string{
		"",
		`{"schema_version":1,"job_id":"exp-A-000001","experiment":"exp","arm":"A","seed":1,"status":"ok","end_reason":"win","winner":3,"places":[3,1,4,2],"turns":31,"censored":false,"censor_reason":null,"wall_ms":41234,"jvm_game_index":1,"events_sha256":"abc","events_bytes":18342,"events_count":512,"engine":{"name":"sim","version":"1.0","build":"2026-01-01","java":"17"}}`,
		`{"schema_version":1,"job_id":"exp-A-000002","experiment":"exp","arm":"A","seed":2,"status":"ok","end_reason":"turn_cap","winner":null,"places":[1,2,3,4],"turns":120,"censored":false,"censor_reason":null,"wall_ms":50000,"jvm_game_index":2,"events_sha256":"def","events_bytes":20000,"events_count":600,"engine":{"name":"sim","version":"1.0","build":"2026-01-01","java":"17"}}`,
		// Replay of exp-A-000001 with error + censor_reason: last line must win.
		`{"schema_version":1,"job_id":"exp-A-000001","experiment":"exp","arm":"A","seed":1,"status":"error","error":"timeout","end_reason":"stopped","winner":null,"places":[1,2,3,4],"turns":10,"censored":true,"censor_reason":"clock","wall_ms":600001,"jvm_game_index":3,"events_sha256":"ghi","events_bytes":1000,"events_count":20,"engine":{"name":"sim","version":"1.0","build":"2026-01-01","java":"17"}}`,
	}, "\n")

	tmp := filepath.Join(t.TempDir(), "results.jsonl")
	if err := os.WriteFile(tmp, []byte(input), 0o644); err != nil {
		t.Fatalf("write results: %v", err)
	}

	got, err := ReadResults(tmp)
	if err != nil {
		t.Fatalf("ReadResults: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want 2", len(got))
	}

	r0 := got[0]
	if r0.JobID != "exp-A-000001" || r0.Status != "error" || r0.Error != "timeout" || !r0.Censored {
		t.Errorf("expected replayed last line for job 1, got: %+v", r0)
	}
	if r0.Winner != nil {
		t.Errorf("expected nil winner on censored result, got %d", *r0.Winner)
	}
	if r0.CensorReason == nil || *r0.CensorReason != "clock" {
		t.Errorf("expected censor_reason=clock, got %v", r0.CensorReason)
	}
	if r0.WallMS != 600001 || r0.JVMGameIndex != 3 || r0.Engine.Java != "17" {
		t.Errorf("unexpected metadata on r0: %+v", r0)
	}

	r1 := got[1]
	if r1.JobID != "exp-A-000002" || r1.Winner != nil || r1.EndReason != "turn_cap" || r1.CensorReason != nil {
		t.Errorf("unexpected r1: %+v", r1)
	}
	if !reflect.DeepEqual(r1.Places, []int{1, 2, 3, 4}) || r1.EventsBytes != 20000 || r1.EventsCount != 600 {
		t.Errorf("unexpected r1 counts: %+v", r1)
	}

	// Verify non-null winner parses cleanly.
	single := `{"schema_version":1,"job_id":"w1","seed":0,"status":"ok","end_reason":"win","winner":2,"places":[2,1,3,4],"turns":20,"censored":false,"censor_reason":null,"wall_ms":100,"jvm_game_index":1,"events_sha256":"aaa","events_bytes":100,"events_count":5,"engine":{"name":"sim","version":"1","build":"b","java":"17"}}`
	ws, err := ReadResultsFrom(strings.NewReader(single), "single.jsonl")
	if err != nil {
		t.Fatalf("ReadResultsFrom single: %v", err)
	}
	if len(ws) != 1 || ws[0].Winner == nil || *ws[0].Winner != 2 {
		t.Fatalf("expected winner=2, got %+v", ws)
	}
}

func TestReadResultsErrors(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantSub string
	}{
		{
			name:    "bad JSON",
			input:   `{nope`,
			wantSub: "res.jsonl:1:",
		},
		{
			name:    "bad schema_version",
			input:   `{"schema_version":9,"job_id":"j1","seed":1}`,
			wantSub: "res.jsonl:1: unsupported schema_version 9",
		},
		{
			name:    "missing job_id",
			input:   `{"schema_version":1,"seed":1}`,
			wantSub: "res.jsonl:1: missing job_id",
		},
		{
			name:    "bad job_id",
			input:   `{"schema_version":1,"job_id":"a b","seed":1}`,
			wantSub: "res.jsonl:1: invalid job_id",
		},
		{
			name:    "missing seed",
			input:   `{"schema_version":1,"job_id":"j1"}`,
			wantSub: "res.jsonl:1: missing seed",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ReadResultsFrom(strings.NewReader(tc.input), "res.jsonl")
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantSub)
			}
		})
	}
}
