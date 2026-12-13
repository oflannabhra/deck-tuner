package cards

import (
	"path/filepath"
	"slices"
	"testing"
)

// The rules-text fields goldfish reads come through from the bulk record.
func TestRulesTextFields(t *testing.T) {
	idx, err := Load(filepath.Join("testdata", "rules-text.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	sol, err := idx.Resolve("Sol Ring")
	if err != nil {
		t.Fatal(err)
	}
	if sol.ManaCost != "{1}" || sol.OracleText != "{T}: Add {C}{C}." || !slices.Equal(sol.ProducedMana, []string{"C"}) || len(sol.FaceDetails) != 0 {
		t.Errorf("Sol Ring: %+v", sol)
	}

	hf, err := idx.Resolve("Hallowed Fountain")
	if err != nil {
		t.Fatal(err)
	}
	if hf.ManaCost != "" || !slices.Equal(hf.ProducedMana, []string{"U", "W"}) {
		t.Errorf("Hallowed Fountain: %+v", hf)
	}

	gm, err := idx.Resolve("Glasspool Mimic // Glasspool Shore")
	if err != nil {
		t.Fatal(err)
	}
	if len(gm.FaceDetails) != 2 {
		t.Fatalf("Glasspool faces: %+v", gm.FaceDetails)
	}
	front, back := gm.FaceDetails[0], gm.FaceDetails[1]
	if front.ManaCost != "{2}{U}" || back.TypeLine != "Land" || back.OracleText != "This land enters tapped.\n{T}: Add {U}." {
		t.Errorf("Glasspool faces: %+v", gm.FaceDetails)
	}
}
