package jobs

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// SchemaVersion is the jobs.jsonl and result-line schema version supported by this package.
const SchemaVersion = 1

// Seat is a single seat entry in a job.
type Seat struct {
	Deck      string `json:"deck"`
	AIProfile string `json:"ai_profile,omitempty"`
}

// Job is one line of a jobs.jsonl file (schema_version 1).
type Job struct {
	SchemaVersion   int    `json:"schema_version"`
	JobID           string `json:"job_id"`
	Experiment      string `json:"experiment,omitempty"`
	Arm             string `json:"arm,omitempty"`
	Seed            int64  `json:"seed"`
	Pod             string `json:"pod,omitempty"`
	TestSeat        int    `json:"test_seat,omitempty"`
	Seats           []Seat `json:"seats"`
	TurnLimitRounds int    `json:"turn_limit_rounds,omitempty"`
	ClockSec        int    `json:"clock_sec,omitempty"`
	AITimeoutSec    int    `json:"ai_timeout_sec,omitempty"`
	Pilot           string `json:"pilot,omitempty"`
}

// EngineInfo holds engine build metadata recorded on a result line.
type EngineInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Build   string `json:"build"`
	Java    string `json:"java"`
}

// Result is one line of a results.jsonl file written by sim (schema_version 1).
type Result struct {
	SchemaVersion int        `json:"schema_version"`
	JobID         string     `json:"job_id"`
	Experiment    string     `json:"experiment,omitempty"`
	Arm           string     `json:"arm,omitempty"`
	Seed          int64      `json:"seed"`
	Status        string     `json:"status"`
	Error         string     `json:"error,omitempty"`
	EndReason     string     `json:"end_reason,omitempty"`
	Winner        *int       `json:"winner"`
	Places        []int      `json:"places,omitempty"`
	Turns         int        `json:"turns"`
	Censored      bool       `json:"censored"`
	CensorReason  *string    `json:"censor_reason"`
	WallMS        int64      `json:"wall_ms"`
	JVMGameIndex  int        `json:"jvm_game_index"`
	EventsSHA256  string     `json:"events_sha256,omitempty"`
	EventsBytes   int        `json:"events_bytes"`
	EventsCount   int        `json:"events_count"`
	Engine        EngineInfo `json:"engine"`
}

// ValidID reports whether s is a non-empty identifier containing only ASCII letters,
// digits, '.', '_', and '-'.
func ValidID(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '.' || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

// ReadJobs reads and validates all jobs from a jobs.jsonl file.
func ReadJobs(path string) ([]Job, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	return ReadJobsFrom(f, path)
}

type rawJob struct {
	SchemaVersion   int    `json:"schema_version"`
	JobID           string `json:"job_id"`
	Experiment      string `json:"experiment"`
	Arm             string `json:"arm"`
	Seed            *int64 `json:"seed"`
	Pod             string `json:"pod"`
	TestSeat        int    `json:"test_seat"`
	Seats           []Seat `json:"seats"`
	TurnLimitRounds int    `json:"turn_limit_rounds"`
	ClockSec        int    `json:"clock_sec"`
	AITimeoutSec    int    `json:"ai_timeout_sec"`
	Pilot           string `json:"pilot"`
}

// ReadJobsFrom reads and validates jobs from r, attributing errors to name:line.
func ReadJobsFrom(r io.Reader, name string) ([]Job, error) {
	if name == "" {
		name = "<input>"
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	var out []Job
	seen := make(map[string]int)
	lineNum := 0

	for sc.Scan() {
		lineNum++
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "{") {
			return nil, fmt.Errorf("%s:%d: expected JSON object", name, lineNum)
		}
		var raw rawJob
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			return nil, fmt.Errorf("%s:%d: invalid JSON: %w", name, lineNum, err)
		}
		if raw.SchemaVersion != SchemaVersion {
			return nil, fmt.Errorf("%s:%d: unsupported schema_version %d (want %d)", name, lineNum, raw.SchemaVersion, SchemaVersion)
		}
		if raw.JobID == "" {
			return nil, fmt.Errorf("%s:%d: missing job_id", name, lineNum)
		}
		if !ValidID(raw.JobID) {
			return nil, fmt.Errorf("%s:%d: invalid job_id %q (allowed: letters, digits, '.', '_', '-')", name, lineNum, raw.JobID)
		}
		if prev, dup := seen[raw.JobID]; dup {
			return nil, fmt.Errorf("%s:%d: duplicate job_id %q (first seen at line %d)", name, lineNum, raw.JobID, prev)
		}
		if raw.Seed == nil {
			return nil, fmt.Errorf("%s:%d: missing seed", name, lineNum)
		}
		if raw.TestSeat < 0 || raw.TestSeat > 4 {
			return nil, fmt.Errorf("%s:%d: test_seat %d out of range 0..4", name, lineNum, raw.TestSeat)
		}
		if len(raw.Seats) != 4 {
			return nil, fmt.Errorf("%s:%d: expected 4 seats, got %d", name, lineNum, len(raw.Seats))
		}
		for i, seat := range raw.Seats {
			if strings.TrimSpace(seat.Deck) == "" {
				return nil, fmt.Errorf("%s:%d: seat %d has empty deck path", name, lineNum, i+1)
			}
		}

		seen[raw.JobID] = lineNum
		out = append(out, Job{
			SchemaVersion:   raw.SchemaVersion,
			JobID:           raw.JobID,
			Experiment:      raw.Experiment,
			Arm:             raw.Arm,
			Seed:            *raw.Seed,
			Pod:             raw.Pod,
			TestSeat:        raw.TestSeat,
			Seats:           raw.Seats,
			TurnLimitRounds: raw.TurnLimitRounds,
			ClockSec:        raw.ClockSec,
			AITimeoutSec:    raw.AITimeoutSec,
			Pilot:           raw.Pilot,
		})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return out, nil
}

// WriteJobs encodes jobs as compact JSONL (one object per line, '\n' terminated, no HTML escaping).
func WriteJobs(w io.Writer, jobs []Job) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, j := range jobs {
		if err := enc.Encode(j); err != nil {
			return fmt.Errorf("encode job %q: %w", j.JobID, err)
		}
	}
	return nil
}

// ReadResults reads result lines from a results.jsonl file. When a job_id appears more
// than once, the last line wins.
func ReadResults(path string) ([]Result, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	return ReadResultsFrom(f, path)
}

type rawResult struct {
	SchemaVersion int        `json:"schema_version"`
	JobID         string     `json:"job_id"`
	Experiment    string     `json:"experiment"`
	Arm           string     `json:"arm"`
	Seed          *int64     `json:"seed"`
	Status        string     `json:"status"`
	Error         string     `json:"error"`
	EndReason     string     `json:"end_reason"`
	Winner        *int       `json:"winner"`
	Places        []int      `json:"places"`
	Turns         int        `json:"turns"`
	Censored      bool       `json:"censored"`
	CensorReason  *string    `json:"censor_reason"`
	WallMS        int64      `json:"wall_ms"`
	JVMGameIndex  int        `json:"jvm_game_index"`
	EventsSHA256  string     `json:"events_sha256"`
	EventsBytes   int        `json:"events_bytes"`
	EventsCount   int        `json:"events_count"`
	Engine        EngineInfo `json:"engine"`
}

// ReadResultsFrom reads result lines from r, attributing errors to name:line.
// When a job_id appears more than once, the last line replaces the earlier entry.
func ReadResultsFrom(r io.Reader, name string) ([]Result, error) {
	if name == "" {
		name = "<input>"
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	var out []Result
	indexByID := make(map[string]int)
	lineNum := 0

	for sc.Scan() {
		lineNum++
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "{") {
			return nil, fmt.Errorf("%s:%d: expected JSON object", name, lineNum)
		}
		var raw rawResult
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			return nil, fmt.Errorf("%s:%d: invalid JSON: %w", name, lineNum, err)
		}
		if raw.SchemaVersion != SchemaVersion {
			return nil, fmt.Errorf("%s:%d: unsupported schema_version %d (want %d)", name, lineNum, raw.SchemaVersion, SchemaVersion)
		}
		if raw.JobID == "" {
			return nil, fmt.Errorf("%s:%d: missing job_id", name, lineNum)
		}
		if !ValidID(raw.JobID) {
			return nil, fmt.Errorf("%s:%d: invalid job_id %q (allowed: letters, digits, '.', '_', '-')", name, lineNum, raw.JobID)
		}
		if raw.Seed == nil {
			return nil, fmt.Errorf("%s:%d: missing seed", name, lineNum)
		}

		res := Result{
			SchemaVersion: raw.SchemaVersion,
			JobID:         raw.JobID,
			Experiment:    raw.Experiment,
			Arm:           raw.Arm,
			Seed:          *raw.Seed,
			Status:        raw.Status,
			Error:         raw.Error,
			EndReason:     raw.EndReason,
			Winner:        raw.Winner,
			Places:        raw.Places,
			Turns:         raw.Turns,
			Censored:      raw.Censored,
			CensorReason:  raw.CensorReason,
			WallMS:        raw.WallMS,
			JVMGameIndex:  raw.JVMGameIndex,
			EventsSHA256:  raw.EventsSHA256,
			EventsBytes:   raw.EventsBytes,
			EventsCount:   raw.EventsCount,
			Engine:        raw.Engine,
		}
		if idx, exists := indexByID[res.JobID]; exists {
			out[idx] = res
		} else {
			indexByID[res.JobID] = len(out)
			out = append(out, res)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return out, nil
}
