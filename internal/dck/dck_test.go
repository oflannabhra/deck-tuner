package dck

import (
	"strings"
	"testing"

	"github.com/oflannabhra/deck-tuner/internal/deckjson"
)

func TestCardNameByLayout(t *testing.T) {
	tests := []struct {
		name string
		card deckjson.Card
		want string
	}{
		{
			name: "normal",
			card: deckjson.Card{Name: "Sol Ring", Layout: "normal", Faces: []string{"Sol Ring"}},
			want: "Sol Ring",
		},
		{
			name: "modal_dfc",
			card: deckjson.Card{
				Name:   "Extus, Oriq Overlord // Awaken the Blood Avatar",
				Layout: "modal_dfc",
				Faces:  []string{"Extus, Oriq Overlord", "Awaken the Blood Avatar"},
			},
			want: "Extus, Oriq Overlord",
		},
		{
			name: "transform",
			card: deckjson.Card{
				Name:   "Etali, Primal Conqueror // Etali, Primal Sickness",
				Layout: "transform",
				Faces:  []string{"Etali, Primal Conqueror", "Etali, Primal Sickness"},
			},
			want: "Etali, Primal Conqueror",
		},
		{
			name: "adventure",
			card: deckjson.Card{
				Name:   "Murderous Rider // Swift End",
				Layout: "adventure",
				Faces:  []string{"Murderous Rider", "Swift End"},
			},
			want: "Murderous Rider",
		},
		{
			name: "flip",
			card: deckjson.Card{
				Name:   "Erayo, Soratami Ascendant // Erayo's Essence",
				Layout: "flip",
				Faces:  []string{"Erayo, Soratami Ascendant", "Erayo's Essence"},
			},
			want: "Erayo, Soratami Ascendant",
		},
		{
			name: "meld",
			card: deckjson.Card{
				Name:   "Bruna, the Fading Light",
				Layout: "meld",
				Faces:  []string{"Bruna, the Fading Light"},
			},
			want: "Bruna, the Fading Light",
		},
		{
			name: "split room",
			card: deckjson.Card{
				Name:   "Funeral Room // Awakening Hall",
				Layout: "split",
				Faces:  []string{"Funeral Room", "Awakening Hall"},
			},
			want: "Funeral Room // Awakening Hall",
		},
		{
			name: "split aftermath",
			card: deckjson.Card{
				Name:   "Cut // Ribbons",
				Layout: "split",
				Faces:  []string{"Cut", "Ribbons"},
			},
			want: "Cut // Ribbons",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := CardName(tc.card); got != tc.want {
				t.Errorf("CardName() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFormatAggregatesDuplicatesAndPartners(t *testing.T) {
	d := &deckjson.DeckJSON{
		Name: "sample-deck",
		Commanders: []deckjson.Card{
			{Name: "Thrasios, Triton Hero", Layout: "normal", Faces: []string{"Thrasios, Triton Hero"}},
			{Name: "Tymna the Weaver", Layout: "normal", Faces: []string{"Tymna the Weaver"}},
		},
		Cards: []deckjson.Card{
			{Slot: 1, Name: "Island", Layout: "normal", Faces: []string{"Island"}},
			{Slot: 2, Name: "Extus, Oriq Overlord // Awaken the Blood Avatar", Layout: "modal_dfc", Faces: []string{"Extus, Oriq Overlord", "Awaken the Blood Avatar"}},
			{Slot: 3, Name: "Funeral Room // Awakening Hall", Layout: "split", Faces: []string{"Funeral Room", "Awakening Hall"}},
			{Slot: 4, Name: "Island", Layout: "normal", Faces: []string{"Island"}},
		},
	}

	got := Format(d)
	want := strings.Join([]string{
		"[metadata]",
		"Name=sample-deck",
		"[Commander]",
		"1 Thrasios, Triton Hero",
		"1 Tymna the Weaver",
		"[Main]",
		"2 Island",
		"1 Extus, Oriq Overlord",
		"1 Funeral Room // Awakening Hall",
	}, "\n") + "\n"

	if got != want {
		t.Errorf("Format mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}
