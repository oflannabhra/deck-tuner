package experiment

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/oflannabhra/deck-tuner/internal/jobs"
	"go.yaml.in/yaml/v3"
)

// SchemaVersion is the supported experiment.yaml schema version.
const SchemaVersion = 1

// Experiment modes.
const (
	ModeBaseline = "baseline"
	ModePackage  = "package"
)

// DefaultCanaryEvery is the default canary cadence in package mode.
const DefaultCanaryEvery = 20

// Goldfish screen modes (package mode only).
const (
	ScreenRefuse = "refuse"
	ScreenWarn   = "warn"
	ScreenOff    = "off"
)

// Pod defines one three-opponent pod for a baseline experiment.
type Pod struct {
	ID        string
	Opponents []string
}

// Seeds defines the contiguous seed range for a baseline experiment.
type Seeds struct {
	Start int64
	Count int
}

// Experiment holds a validated schema-1 experiment definition with defaults applied.
type Experiment struct {
	Path            string
	SchemaVersion   int
	Experiment      string
	Mode            string
	Arm             string
	TestDeck        string
	Pods            []Pod
	Seeds           Seeds
	TurnLimitRounds int
	ClockSec        int
	AITimeoutSec    int
	BaselineJobs    string
	CanaryEvery     int
	GoldfishScreen  string
}

type rawPod struct {
	ID        string   `yaml:"id"`
	Opponents []string `yaml:"opponents"`
}

type rawSeeds struct {
	Start *int64 `yaml:"start"`
	Count *int   `yaml:"count"`
}

type rawExperiment struct {
	SchemaVersion   *int      `yaml:"schema_version"`
	Experiment      *string   `yaml:"experiment"`
	Mode            *string   `yaml:"mode"`
	Arm             *string   `yaml:"arm"`
	TestDeck        *string   `yaml:"test_deck"`
	Pods            *[]rawPod `yaml:"pods"`
	Seeds           *rawSeeds `yaml:"seeds"`
	TurnLimitRounds *int      `yaml:"turn_limit_rounds"`
	ClockSec        *int      `yaml:"clock_sec"`
	AITimeoutSec    *int      `yaml:"ai_timeout_sec"`
	BaselineJobs    *string   `yaml:"baseline_jobs"`
	CanaryEvery     *int      `yaml:"canary_every"`
	GoldfishScreen  *string   `yaml:"goldfish_screen"`
}

// Load reads and parses an experiment.yaml file from disk.
func Load(path string) (*Experiment, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return Parse(data, path)
}

// Parse parses and validates experiment.yaml bytes, applying defaults.
func Parse(data []byte, path string) (*Experiment, error) {
	if path == "" {
		path = "<experiment>"
	}

	// Inspect top-level keys so even explicit null values on mode-forbidden keys are caught.
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: parse YAML: %w", path, err)
	}
	if doc.Kind == 0 || len(doc.Content) == 0 {
		return nil, fmt.Errorf("%s: empty experiment file", path)
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: top-level YAML value must be a mapping", path)
	}
	presentKeys := make(map[string]bool, len(root.Content)/2)
	for i := 0; i+1 < len(root.Content); i += 2 {
		presentKeys[root.Content[i].Value] = true
	}

	var raw rawExperiment
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&raw); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s: empty experiment file", path)
		}
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	if raw.SchemaVersion == nil {
		return nil, fmt.Errorf("%s: schema_version is required", path)
	}
	if *raw.SchemaVersion != SchemaVersion {
		return nil, fmt.Errorf("%s: unsupported schema_version %d (want %d)", path, *raw.SchemaVersion, SchemaVersion)
	}

	if raw.Experiment == nil || *raw.Experiment == "" {
		return nil, fmt.Errorf("%s: experiment is required", path)
	}
	if !jobs.ValidID(*raw.Experiment) {
		return nil, fmt.Errorf("%s: invalid experiment %q (allowed: letters, digits, '.', '_', '-')", path, *raw.Experiment)
	}

	if raw.Mode == nil || *raw.Mode == "" {
		return nil, fmt.Errorf("%s: mode is required", path)
	}
	mode := *raw.Mode
	if mode != ModeBaseline && mode != ModePackage {
		return nil, fmt.Errorf("%s: invalid mode %q (want %q or %q)", path, mode, ModeBaseline, ModePackage)
	}

	if raw.TestDeck == nil || strings.TrimSpace(*raw.TestDeck) == "" {
		return nil, fmt.Errorf("%s: test_deck is required", path)
	}

	exp := &Experiment{
		Path:          path,
		SchemaVersion: *raw.SchemaVersion,
		Experiment:    *raw.Experiment,
		Mode:          mode,
		TestDeck:      *raw.TestDeck,
	}

	switch mode {
	case ModeBaseline:
		if err := validateBaseline(exp, &raw, presentKeys, path); err != nil {
			return nil, err
		}
	case ModePackage:
		if err := validatePackage(exp, &raw, presentKeys, path); err != nil {
			return nil, err
		}
	}

	return exp, nil
}

func validateBaseline(exp *Experiment, raw *rawExperiment, presentKeys map[string]bool, path string) error {
	for _, forbidden := range []string{"baseline_jobs", "canary_every", "goldfish_screen"} {
		if presentKeys[forbidden] {
			return fmt.Errorf("%s: %s is not allowed in baseline mode", path, forbidden)
		}
	}

	if raw.Arm == nil || *raw.Arm == "" {
		exp.Arm = "A"
	} else {
		if !jobs.ValidID(*raw.Arm) {
			return fmt.Errorf("%s: invalid arm %q (allowed: letters, digits, '.', '_', '-')", path, *raw.Arm)
		}
		exp.Arm = *raw.Arm
	}

	if raw.Pods == nil || len(*raw.Pods) == 0 {
		return fmt.Errorf("%s: pods is required and must be non-empty in baseline mode", path)
	}
	seenPods := make(map[string]bool, len(*raw.Pods))
	pods := make([]Pod, 0, len(*raw.Pods))
	for i, rp := range *raw.Pods {
		if rp.ID == "" {
			return fmt.Errorf("%s: pods[%d].id is required", path, i)
		}
		if !jobs.ValidID(rp.ID) {
			return fmt.Errorf("%s: pods[%d].id %q is invalid (allowed: letters, digits, '.', '_', '-')", path, i, rp.ID)
		}
		if seenPods[rp.ID] {
			return fmt.Errorf("%s: duplicate pod id %q", path, rp.ID)
		}
		seenPods[rp.ID] = true
		if len(rp.Opponents) != 3 {
			return fmt.Errorf("%s: pod %q must have exactly 3 opponents, got %d", path, rp.ID, len(rp.Opponents))
		}
		opps := make([]string, 3)
		for j, opp := range rp.Opponents {
			if strings.TrimSpace(opp) == "" {
				return fmt.Errorf("%s: pod %q opponent %d is empty", path, rp.ID, j+1)
			}
			opps[j] = opp
		}
		pods = append(pods, Pod{ID: rp.ID, Opponents: opps})
	}
	exp.Pods = pods

	if raw.Seeds == nil {
		return fmt.Errorf("%s: seeds is required in baseline mode", path)
	}
	if raw.Seeds.Start == nil {
		return fmt.Errorf("%s: seeds.start is required in baseline mode", path)
	}
	if raw.Seeds.Count == nil {
		return fmt.Errorf("%s: seeds.count is required in baseline mode", path)
	}
	count := *raw.Seeds.Count
	if count <= 0 {
		return fmt.Errorf("%s: seeds.count must be positive, got %d", path, count)
	}
	strata := 4 * len(pods)
	if count%strata != 0 {
		return fmt.Errorf("%s: seeds.count (%d) must be a multiple of 4 x pods (%d)", path, count, strata)
	}
	exp.Seeds = Seeds{
		Start: *raw.Seeds.Start,
		Count: count,
	}

	if err := validateOptionalPositive(raw.TurnLimitRounds, presentKeys["turn_limit_rounds"], "turn_limit_rounds", path, &exp.TurnLimitRounds); err != nil {
		return err
	}
	if err := validateOptionalPositive(raw.ClockSec, presentKeys["clock_sec"], "clock_sec", path, &exp.ClockSec); err != nil {
		return err
	}
	if err := validateOptionalPositive(raw.AITimeoutSec, presentKeys["ai_timeout_sec"], "ai_timeout_sec", path, &exp.AITimeoutSec); err != nil {
		return err
	}

	return nil
}

func validateOptionalPositive(val *int, present bool, field, path string, dst *int) error {
	if !present {
		return nil
	}
	if val == nil || *val <= 0 {
		if val == nil {
			return fmt.Errorf("%s: %s must be a positive integer", path, field)
		}
		return fmt.Errorf("%s: %s must be positive, got %d", path, field, *val)
	}
	*dst = *val
	return nil
}

func validatePackage(exp *Experiment, raw *rawExperiment, presentKeys map[string]bool, path string) error {
	for _, forbidden := range []string{"pods", "seeds", "turn_limit_rounds", "clock_sec", "ai_timeout_sec"} {
		if presentKeys[forbidden] {
			return fmt.Errorf("%s: %s is not allowed in package mode", path, forbidden)
		}
	}

	if raw.Arm == nil || *raw.Arm == "" {
		return fmt.Errorf("%s: arm is required in package mode", path)
	}
	if *raw.Arm == "A" {
		return fmt.Errorf("%s: arm must not be %q in package mode (reserved for canaries)", path, "A")
	}
	if !jobs.ValidID(*raw.Arm) {
		return fmt.Errorf("%s: invalid arm %q (allowed: letters, digits, '.', '_', '-')", path, *raw.Arm)
	}
	exp.Arm = *raw.Arm

	if raw.BaselineJobs == nil || strings.TrimSpace(*raw.BaselineJobs) == "" {
		return fmt.Errorf("%s: baseline_jobs is required in package mode", path)
	}
	exp.BaselineJobs = *raw.BaselineJobs

	if !presentKeys["canary_every"] {
		exp.CanaryEvery = DefaultCanaryEvery
	} else {
		if raw.CanaryEvery == nil {
			return fmt.Errorf("%s: canary_every must be a non-negative integer", path)
		}
		if *raw.CanaryEvery < 0 {
			return fmt.Errorf("%s: canary_every must be non-negative, got %d", path, *raw.CanaryEvery)
		}
		exp.CanaryEvery = *raw.CanaryEvery
	}

	if !presentKeys["goldfish_screen"] {
		exp.GoldfishScreen = ScreenRefuse
	} else {
		if raw.GoldfishScreen == nil {
			return fmt.Errorf("%s: goldfish_screen must be %q, %q, or %q", path, ScreenRefuse, ScreenWarn, ScreenOff)
		}
		switch *raw.GoldfishScreen {
		case ScreenRefuse, ScreenWarn, ScreenOff:
			exp.GoldfishScreen = *raw.GoldfishScreen
		default:
			return fmt.Errorf("%s: invalid goldfish_screen %q (want %q, %q, or %q)", path, *raw.GoldfishScreen, ScreenRefuse, ScreenWarn, ScreenOff)
		}
	}

	return nil
}
