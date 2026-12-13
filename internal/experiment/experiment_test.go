package experiment

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseValidBaseline(t *testing.T) {
	yamlText := `
schema_version: 1
experiment: council-base
mode: baseline
test_deck: decks/json/the-council-of-four.deck.json
pods:
  - id: p1
    opponents:
      - decks/json/animar-soul-of-elements.deck.json
      - decks/json/pantlaza-sun-favored.deck.json
      - decks/json/extus-oriq-overlord.deck.json
  - id: p2
    opponents:
      - decks/json/giada-font-of-hope.deck.json
      - decks/json/prosper-tome-bound.deck.json
      - decks/json/animar-soul-of-elements.deck.json
seeds:
  start: 0
  count: 16
turn_limit_rounds: 30
clock_sec: 600
ai_timeout_sec: 300
`
	exp, err := Parse([]byte(yamlText), "exp.yaml")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if exp.SchemaVersion != 1 || exp.Experiment != "council-base" || exp.Mode != ModeBaseline {
		t.Errorf("unexpected header: %+v", exp)
	}
	if exp.Arm != "A" {
		t.Errorf("arm = %q, want default A", exp.Arm)
	}
	if exp.TestDeck != "decks/json/the-council-of-four.deck.json" {
		t.Errorf("test_deck = %q", exp.TestDeck)
	}
	if len(exp.Pods) != 2 || exp.Pods[0].ID != "p1" || exp.Pods[1].ID != "p2" {
		t.Errorf("unexpected pods: %+v", exp.Pods)
	}
	if exp.Seeds != (Seeds{Start: 0, Count: 16}) {
		t.Errorf("unexpected seeds: %+v", exp.Seeds)
	}
	if exp.TurnLimitRounds != 30 || exp.ClockSec != 600 || exp.AITimeoutSec != 300 {
		t.Errorf("unexpected job defaults: %+v", exp)
	}
}

func TestParseValidBaselineOmittedDefaultsAndNegativeStart(t *testing.T) {
	yamlText := `
schema_version: 1
experiment: exp.1_a-b
mode: baseline
arm: base1
test_deck: ./my/deck.json
pods:
  - id: pod_1
    opponents: [a.json, b.json, c.json]
seeds:
  start: -100
  count: 4
`
	exp, err := Parse([]byte(yamlText), "exp.yaml")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if exp.Arm != "base1" {
		t.Errorf("arm = %q, want base1", exp.Arm)
	}
	// Paths must be preserved verbatim.
	if exp.TestDeck != "./my/deck.json" {
		t.Errorf("test_deck = %q, want verbatim ./my/deck.json", exp.TestDeck)
	}
	if exp.Seeds.Start != -100 || exp.Seeds.Count != 4 {
		t.Errorf("seeds = %+v", exp.Seeds)
	}
	if exp.TurnLimitRounds != 0 || exp.ClockSec != 0 || exp.AITimeoutSec != 0 {
		t.Errorf("expected omitted job defaults to be 0, got %+v", exp)
	}
}

func TestParseValidPackageAndLoad(t *testing.T) {
	yamlText := `
schema_version: 1
experiment: council-pkg1
mode: package
arm: B
test_deck: decks/json/council-pkg1.deck.json
baseline_jobs: runs/base/jobs.jsonl
`
	path := filepath.Join(t.TempDir(), "pkg.yaml")
	if err := os.WriteFile(path, []byte(yamlText), 0o644); err != nil {
		t.Fatalf("write temp yaml: %v", err)
	}

	exp, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := &Experiment{
		Path:           path,
		SchemaVersion:  1,
		Experiment:     "council-pkg1",
		Mode:           ModePackage,
		Arm:            "B",
		TestDeck:       "decks/json/council-pkg1.deck.json",
		BaselineJobs:   "runs/base/jobs.jsonl",
		CanaryEvery:    DefaultCanaryEvery,
		GoldfishScreen: ScreenRefuse,
	}
	if !reflect.DeepEqual(exp, want) {
		t.Errorf("Load mismatch:\ngot:  %+v\nwant: %+v", exp, want)
	}

	// canary_every: 0 disables canaries.
	noCanary := yamlText + "canary_every: 0\n"
	exp2, err := Parse([]byte(noCanary), "pkg2.yaml")
	if err != nil {
		t.Fatalf("Parse canary_every=0: %v", err)
	}
	if exp2.CanaryEvery != 0 {
		t.Errorf("CanaryEvery = %d, want 0", exp2.CanaryEvery)
	}

	// Each valid goldfish_screen value.
	for _, val := range []string{ScreenRefuse, ScreenWarn, ScreenOff} {
		got, err := Parse([]byte(yamlText+"goldfish_screen: "+val+"\n"), "pkg-"+val+".yaml")
		if err != nil {
			t.Fatalf("Parse goldfish_screen=%s: %v", val, err)
		}
		if got.GoldfishScreen != val {
			t.Errorf("GoldfishScreen = %q, want %q", got.GoldfishScreen, val)
		}
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		name     string
		yaml     string
		wantSubs []string
	}{
		{
			name:     "empty file",
			yaml:     "",
			wantSubs: []string{"empty"},
		},
		{
			name:     "non-mapping root",
			yaml:     "- a\n- b\n",
			wantSubs: []string{"mapping"},
		},
		{
			name: "missing schema_version",
			yaml: `
experiment: e1
mode: baseline
test_deck: d.json
pods:
  - id: p1
    opponents: [a, b, c]
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"schema_version"},
		},
		{
			name: "bad schema_version",
			yaml: `
schema_version: 2
experiment: e1
mode: baseline
test_deck: d.json
pods:
  - id: p1
    opponents: [a, b, c]
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"schema_version", "2"},
		},
		{
			name: "missing experiment",
			yaml: `
schema_version: 1
mode: baseline
test_deck: d.json
pods:
  - id: p1
    opponents: [a, b, c]
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"experiment"},
		},
		{
			name: "bad experiment chars",
			yaml: `
schema_version: 1
experiment: bad/name
mode: baseline
test_deck: d.json
pods:
  - id: p1
    opponents: [a, b, c]
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"invalid experiment"},
		},
		{
			name: "missing mode",
			yaml: `
schema_version: 1
experiment: e1
test_deck: d.json
`,
			wantSubs: []string{"mode"},
		},
		{
			name: "bad mode",
			yaml: `
schema_version: 1
experiment: e1
mode: canary
test_deck: d.json
`,
			wantSubs: []string{"invalid mode"},
		},
		{
			name: "missing test_deck",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
pods:
  - id: p1
    opponents: [a, b, c]
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"test_deck"},
		},
		{
			name: "unknown top-level key",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
typo_key: true
pods:
  - id: p1
    opponents: [a, b, c]
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"typo_key"},
		},
		{
			name: "baseline missing pods",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"pods"},
		},
		{
			name: "baseline empty pods",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
pods: []
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"pods"},
		},
		{
			name: "baseline duplicate pod id",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
pods:
  - id: p1
    opponents: [a, b, c]
  - id: p1
    opponents: [d, e, f]
seeds: {start: 1, count: 8}
`,
			wantSubs: []string{"duplicate pod id", "p1"},
		},
		{
			name: "baseline bad pod id chars",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
pods:
  - id: "pod 1"
    opponents: [a, b, c]
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"invalid"},
		},
		{
			name: "baseline wrong opponent count",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
pods:
  - id: p1
    opponents: [a, b]
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"3 opponents", "2"},
		},
		{
			name: "baseline empty opponent path",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
pods:
  - id: p1
    opponents: [a, "", c]
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"empty"},
		},
		{
			name: "baseline missing seeds",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
pods:
  - id: p1
    opponents: [a, b, c]
`,
			wantSubs: []string{"seeds"},
		},
		{
			name: "baseline missing seeds.start",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
pods:
  - id: p1
    opponents: [a, b, c]
seeds: {count: 4}
`,
			wantSubs: []string{"seeds.start"},
		},
		{
			name: "baseline non-positive seeds.count",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
pods:
  - id: p1
    opponents: [a, b, c]
seeds: {start: 1, count: 0}
`,
			wantSubs: []string{"seeds.count", "positive"},
		},
		{
			name: "baseline count not multiple of 4 x pods",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
pods:
  - id: p1
    opponents: [a, b, c]
  - id: p2
    opponents: [d, e, f]
seeds: {start: 1, count: 10}
`,
			wantSubs: []string{"10", "8"},
		},
		{
			name: "baseline non-positive turn_limit_rounds",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
pods:
  - id: p1
    opponents: [a, b, c]
seeds: {start: 1, count: 4}
turn_limit_rounds: 0
`,
			wantSubs: []string{"turn_limit_rounds", "positive"},
		},
		{
			name: "baseline negative clock_sec",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
pods:
  - id: p1
    opponents: [a, b, c]
seeds: {start: 1, count: 4}
clock_sec: -5
`,
			wantSubs: []string{"clock_sec", "positive"},
		},
		{
			name: "baseline non-positive ai_timeout_sec",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
pods:
  - id: p1
    opponents: [a, b, c]
seeds: {start: 1, count: 4}
ai_timeout_sec: 0
`,
			wantSubs: []string{"ai_timeout_sec", "positive"},
		},
		{
			name: "baseline with baseline_jobs",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
baseline_jobs: base.jsonl
pods:
  - id: p1
    opponents: [a, b, c]
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"baseline_jobs", "baseline"},
		},
		{
			name: "baseline with canary_every",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
canary_every: 20
pods:
  - id: p1
    opponents: [a, b, c]
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"canary_every", "baseline"},
		},
		{
			name: "baseline with goldfish_screen",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
test_deck: d.json
goldfish_screen: off
pods:
  - id: p1
    opponents: [a, b, c]
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"goldfish_screen", "baseline"},
		},
		{
			name: "baseline bad arm chars",
			yaml: `
schema_version: 1
experiment: e1
mode: baseline
arm: "bad arm"
test_deck: d.json
pods:
  - id: p1
    opponents: [a, b, c]
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"invalid arm"},
		},
		{
			name: "package missing arm",
			yaml: `
schema_version: 1
experiment: e2
mode: package
test_deck: d.json
baseline_jobs: base.jsonl
`,
			wantSubs: []string{"arm", "required"},
		},
		{
			name: "package arm A forbidden",
			yaml: `
schema_version: 1
experiment: e2
mode: package
arm: A
test_deck: d.json
baseline_jobs: base.jsonl
`,
			wantSubs: []string{"arm", "A"},
		},
		{
			name: "package missing baseline_jobs",
			yaml: `
schema_version: 1
experiment: e2
mode: package
arm: B
test_deck: d.json
`,
			wantSubs: []string{"baseline_jobs"},
		},
		{
			name: "package negative canary_every",
			yaml: `
schema_version: 1
experiment: e2
mode: package
arm: B
test_deck: d.json
baseline_jobs: base.jsonl
canary_every: -1
`,
			wantSubs: []string{"canary_every"},
		},
		{
			name: "package invalid goldfish_screen",
			yaml: `
schema_version: 1
experiment: e2
mode: package
arm: B
test_deck: d.json
baseline_jobs: base.jsonl
goldfish_screen: always
`,
			wantSubs: []string{"goldfish_screen", "always"},
		},
		{
			name: "package null goldfish_screen",
			yaml: `
schema_version: 1
experiment: e2
mode: package
arm: B
test_deck: d.json
baseline_jobs: base.jsonl
goldfish_screen: null
`,
			wantSubs: []string{"goldfish_screen"},
		},
		{
			name: "package with seeds",
			yaml: `
schema_version: 1
experiment: e2
mode: package
arm: B
test_deck: d.json
baseline_jobs: base.jsonl
seeds: {start: 1, count: 4}
`,
			wantSubs: []string{"seeds", "package"},
		},
		{
			name: "package with pods",
			yaml: `
schema_version: 1
experiment: e2
mode: package
arm: B
test_deck: d.json
baseline_jobs: base.jsonl
pods:
  - id: p1
    opponents: [a, b, c]
`,
			wantSubs: []string{"pods", "package"},
		},
		{
			name: "package with job defaults",
			yaml: `
schema_version: 1
experiment: e2
mode: package
arm: B
test_deck: d.json
baseline_jobs: base.jsonl
clock_sec: 600
`,
			wantSubs: []string{"clock_sec", "package"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.yaml), "exp.yaml")
			if err == nil {
				t.Fatalf("expected error containing %v, got nil", tc.wantSubs)
			}
			for _, sub := range tc.wantSubs {
				if !strings.Contains(err.Error(), sub) {
					t.Errorf("error = %q, want substring %q", err.Error(), sub)
				}
			}
		})
	}
}
