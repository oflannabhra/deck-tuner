package cards

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func loadFixtureIndex(t *testing.T) *Index {
	t.Helper()
	idx, err := Load(filepath.Join("testdata", "oracle-cards-fixture.jsonl.gz"))
	if err != nil {
		t.Fatalf("Load fixture: %v", err)
	}
	return idx
}

func TestLoadBothGzipAndPlainJSONL(t *testing.T) {
	gzPath := filepath.Join("testdata", "oracle-cards-fixture.jsonl.gz")
	gzIdx, err := Load(gzPath)
	if err != nil {
		t.Fatalf("Load gz: %v", err)
	}
	if gzIdx.Len() == 0 {
		t.Fatal("expected non-empty index")
	}

	// Decompress into a plain .jsonl temp file and verify identical indexing.
	f, err := os.Open(gzPath)
	if err != nil {
		t.Fatalf("open gz: %v", err)
	}
	defer f.Close()
	gzr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer gzr.Close()
	plain, err := io.ReadAll(gzr)
	if err != nil {
		t.Fatalf("read gz: %v", err)
	}

	plainPath := filepath.Join(t.TempDir(), "oracle-cards.jsonl")
	if err := os.WriteFile(plainPath, plain, 0o644); err != nil {
		t.Fatalf("write plain: %v", err)
	}
	plainIdx, err := Load(plainPath)
	if err != nil {
		t.Fatalf("Load plain: %v", err)
	}
	if plainIdx.Len() != gzIdx.Len() {
		t.Fatalf("plain len = %d, gz len = %d", plainIdx.Len(), gzIdx.Len())
	}
}

func TestResolveForms(t *testing.T) {
	idx := loadFixtureIndex(t)

	tests := []struct {
		query      string
		wantName   string
		wantLayout string
		wantFaces  []string
		wantBasic  bool
		wantLand   bool
	}{
		{
			query:      "Extus, Oriq Overlord",
			wantName:   "Extus, Oriq Overlord // Awaken the Blood Avatar",
			wantLayout: "modal_dfc",
			wantFaces:  []string{"Extus, Oriq Overlord", "Awaken the Blood Avatar"},
		},
		{
			query:      "Awaken the Blood Avatar",
			wantName:   "Extus, Oriq Overlord // Awaken the Blood Avatar",
			wantLayout: "modal_dfc",
			wantFaces:  []string{"Extus, Oriq Overlord", "Awaken the Blood Avatar"},
		},
		{
			query:      "Extus, Oriq Overlord // Awaken the Blood Avatar",
			wantName:   "Extus, Oriq Overlord // Awaken the Blood Avatar",
			wantLayout: "modal_dfc",
			wantFaces:  []string{"Extus, Oriq Overlord", "Awaken the Blood Avatar"},
		},
		{
			query:      "Funeral Room/Awakening Hall",
			wantName:   "Funeral Room // Awakening Hall",
			wantLayout: "split",
			wantFaces:  []string{"Funeral Room", "Awakening Hall"},
		},
		{
			query:      "Funeral Room // Awakening Hall",
			wantName:   "Funeral Room // Awakening Hall",
			wantLayout: "split",
			wantFaces:  []string{"Funeral Room", "Awakening Hall"},
		},
		{
			query:      "Funeral Room",
			wantName:   "Funeral Room // Awakening Hall",
			wantLayout: "split",
			wantFaces:  []string{"Funeral Room", "Awakening Hall"},
		},
		{
			query:      "Murderous Rider",
			wantName:   "Murderous Rider // Swift End",
			wantLayout: "adventure",
			wantFaces:  []string{"Murderous Rider", "Swift End"},
		},
		{
			query:      "Fire/Ice",
			wantName:   "Fire // Ice",
			wantLayout: "split",
			wantFaces:  []string{"Fire", "Ice"},
		},
		{
			query:      "Fire // Ice",
			wantName:   "Fire // Ice",
			wantLayout: "split",
			wantFaces:  []string{"Fire", "Ice"},
		},
		{
			query:      "fire // ice",
			wantName:   "Fire // Ice",
			wantLayout: "split",
			wantFaces:  []string{"Fire", "Ice"},
		},
		{
			query:      "Thrasios, Triton Hero",
			wantName:   "Thrasios, Triton Hero",
			wantLayout: "normal",
			wantFaces:  []string{"Thrasios, Triton Hero"},
		},
		{
			query:      "Tymna the Weaver",
			wantName:   "Tymna the Weaver",
			wantLayout: "normal",
			wantFaces:  []string{"Tymna the Weaver"},
		},
		{
			query:      "Island",
			wantName:   "Island",
			wantLayout: "normal",
			wantFaces:  []string{"Island"},
			wantBasic:  true,
			wantLand:   true,
		},
		{
			query:      "Gishath, Sun's Avatar",
			wantName:   "Gishath, Sun's Avatar",
			wantLayout: "normal",
			wantFaces:  []string{"Gishath, Sun's Avatar"},
		},
		{
			query:      "Sea Gate Restoration",
			wantName:   "Sea Gate Restoration // Sea Gate, Reborn",
			wantLayout: "modal_dfc",
			wantFaces:  []string{"Sea Gate Restoration", "Sea Gate, Reborn"},
			wantLand:   true,
		},
		{
			query:      "Hengegate Pathway",
			wantName:   "Hengegate Pathway // Mistgate Pathway",
			wantLayout: "modal_dfc",
			wantFaces:  []string{"Hengegate Pathway", "Mistgate Pathway"},
			wantLand:   true,
		},
		{
			query:      "Summon: Choco/Mog",
			wantName:   "Summon: Choco/Mog",
			wantLayout: "saga",
			wantFaces:  []string{"Summon: Choco/Mog"},
		},
		{
			// Exact match must beat face match on "Grave Researcher // Reanimate".
			query:      "Reanimate",
			wantName:   "Reanimate",
			wantLayout: "normal",
			wantFaces:  []string{"Reanimate"},
		},
		{
			// Playtest duplicate of Pick Your Poison is skipped, leaving the paper-legal card.
			query:      "Pick Your Poison",
			wantName:   "Pick Your Poison",
			wantLayout: "normal",
			wantFaces:  []string{"Pick Your Poison"},
		},
		{
			// Playtest "Start // Fire" is skipped, so "Fire" uniquely resolves to "Fire // Ice".
			query:      "Fire",
			wantName:   "Fire // Ice",
			wantLayout: "split",
			wantFaces:  []string{"Fire", "Ice"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.query, func(t *testing.T) {
			c, err := idx.Resolve(tc.query)
			if err != nil {
				t.Fatalf("Resolve(%q) error: %v", tc.query, err)
			}
			if c.Name != tc.wantName {
				t.Errorf("Name = %q, want %q", c.Name, tc.wantName)
			}
			if c.Layout != tc.wantLayout {
				t.Errorf("Layout = %q, want %q", c.Layout, tc.wantLayout)
			}
			if !slices.Equal(c.Faces, tc.wantFaces) {
				t.Errorf("Faces = %v, want %v", c.Faces, tc.wantFaces)
			}
			if c.Basic != tc.wantBasic {
				t.Errorf("Basic = %v, want %v", c.Basic, tc.wantBasic)
			}
			if c.IsLand() != tc.wantLand {
				t.Errorf("IsLand() = %v, want %v", c.IsLand(), tc.wantLand)
			}
		})
	}
}

func TestResolveAmbiguousFace(t *testing.T) {
	idx := loadFixtureIndex(t)
	_, err := idx.Resolve("Peer Review")
	if err == nil {
		t.Fatal("expected ambiguity error for Peer Review")
	}
	var amb *AmbiguousError
	if !errors.As(err, &amb) {
		t.Fatalf("expected *AmbiguousError, got %T (%v)", err, err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "Fatehold Chronologist // Peer Review") ||
		!strings.Contains(msg, "Semester Foreseer // Peer Review") {
		t.Errorf("error %q should name both matching cards", msg)
	}
}

func TestResolveSkipsNonPaperLayouts(t *testing.T) {
	raw := strings.Join([]string{
		`{"name":"Art Card // Art Card","id":"a1","oracle_id":"oa1","layout":"art_series","type_line":"Card // Card","cmc":0,"color_identity":[],"games":["paper"],"legalities":{"commander":"not_legal"}}`,
		`{"name":"Knight","id":"t1","oracle_id":"ot1","layout":"token","type_line":"Token Creature — Knight","cmc":0,"color_identity":["W"],"games":["paper"],"legalities":{"commander":"not_legal"}}`,
		`{"name":"Sol Ring","id":"s1","oracle_id":"os1","layout":"normal","type_line":"Artifact","cmc":1,"color_identity":[],"games":["paper"],"legalities":{"commander":"legal"}}`,
	}, "\n") + "\n"

	idx, err := LoadReader(bytes.NewBufferString(raw))
	if err != nil {
		t.Fatalf("LoadReader: %v", err)
	}
	if idx.Len() != 1 {
		t.Fatalf("Len() = %d, want 1", idx.Len())
	}
	if _, err := idx.Resolve("Knight"); err == nil {
		t.Error("expected token Knight to be skipped")
	}
	if _, err := idx.Resolve("Art Card"); err == nil {
		t.Error("expected art_series card to be skipped")
	}
	if _, err := idx.Resolve("Sol Ring"); err != nil {
		t.Errorf("expected Sol Ring to resolve: %v", err)
	}
}

func TestResolveNotFound(t *testing.T) {
	idx := loadFixtureIndex(t)
	_, err := idx.Resolve("Not A Real Card Name")
	if err == nil {
		t.Fatal("expected not found error")
	}
	var nf *NotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("expected *NotFoundError, got %T (%v)", err, err)
	}
}
