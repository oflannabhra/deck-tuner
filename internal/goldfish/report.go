package goldfish

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
)

// Report is goldfish.json (docs/goldfish-json.md).
type Report struct {
	SchemaVersion int             `json:"schema_version"`
	Run           RunInfo         `json:"run"`
	CardData      CardData        `json:"card_data"`
	Assumptions   []string        `json:"assumptions"`
	Variants      []VariantReport `json:"variants"`
	Paired        *Paired         `json:"paired"`
}

// RunInfo records the flags.
type RunInfo struct {
	Games     int       `json:"games"`
	Seed      int64     `json:"seed"`
	Turns     int       `json:"turns"`
	Mulligan  string    `json:"mulligan"`
	DrawModel bool      `json:"draw_model"`
	Sources   bool      `json:"sources"`
	Deals     *DealInfo `json:"deals"`
}

// DealInfo describes a --deals run.
type DealInfo struct {
	Files    []string `json:"files"`
	DeckName string   `json:"deck_name"`
	Deals    int      `json:"deals"`
}

// CardData is the bulk file's provenance.
type CardData struct {
	BulkType  string `json:"bulk_type"`
	UpdatedAt string `json:"updated_at"`
}

// ModelRow is one card's model in the report.
type ModelRow struct {
	Slot   int    `json:"slot"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	From   string `json:"from"`
	Detail string `json:"detail"`
}

// Dist is a mean and quartiles.
type Dist struct {
	Mean   float64 `json:"mean"`
	Q1     float64 `json:"q1"`
	Median float64 `json:"median"`
	Q3     float64 `json:"q3"`
}

// TurnReport aggregates one own turn.
type TurnReport struct {
	Turn        int     `json:"turn"`
	LandsMain1  Dist    `json:"lands_main1"`
	ManaMain1   Dist    `json:"mana_main1"`
	Lands       Dist    `json:"lands"`
	Mana        Dist    `json:"mana"`
	Spent       Dist    `json:"spent"`
	HandEnd     Dist    `json:"hand_end"`
	MissedDrop  float64 `json:"missed_drop"`
	ColourScrew float64 `json:"colour_screw"`
}

// CommanderReport is the commander's first-cast turn.
type CommanderReport struct {
	CastBy map[string]float64 `json:"cast_by"`
	Never  float64            `json:"never"`
	Median *float64           `json:"median"`
	Q1     *float64           `json:"q1"`
	Q3     *float64           `json:"q3"`
}

// ManaUse is mana spent over mana available, own turns 1 to 6.
type ManaUse struct {
	Forge    *float64 `json:"forge"`
	PostDrop *float64 `json:"post_drop"`
}

// VariantReport is one deck's numbers.
type VariantReport struct {
	Deck                string             `json:"deck"`
	Name                string             `json:"name"`
	DeckSHA256          string             `json:"deck_sha256"`
	Overrides           *string            `json:"overrides"`
	Models              []ModelRow         `json:"models"`
	Gaps                []string           `json:"gaps"`
	Games               int                `json:"games"`
	OnPlayShare         float64            `json:"on_play_share"`
	MulliganRate        float64            `json:"mulligan_rate"`
	Turns               []TurnReport       `json:"turns"`
	LandDropsHitThrough map[string]float64 `json:"land_drops_hit_through"`
	Commander           CommanderReport    `json:"commander"`
	ManaUseT6           ManaUse            `json:"mana_use_t6"`
	FloodRate           float64            `json:"flood_rate"`
}

// NumericDiff is a paired mean difference (B minus A).
type NumericDiff struct {
	MeanDiff float64    `json:"mean_diff"`
	CI95     [2]float64 `json:"ci95"`
}

// BinaryDiff counts discordant pairs.
type BinaryDiff struct {
	AOnly int        `json:"a_only"`
	BOnly int        `json:"b_only"`
	Diff  float64    `json:"diff"`
	CI95  [2]float64 `json:"ci95"`
}

// Paired compares two variants game by game.
type Paired struct {
	Games          int                    `json:"games"`
	SlotsDiffering int                    `json:"slots_differing"`
	Numeric        map[string]NumericDiff `json:"numeric"`
	Binary         map[string]BinaryDiff  `json:"binary"`
}

// Assumptions lists the fixed play assumptions plus every card with assume: true.
func Assumptions(decks []*Deck) []string {
	out := []string{
		"three opponents; nothing is removed, countered or attacked",
		"\"two or more opponents\" conditions are true",
		"Exotic Orchard, Fellwar Stone and \"chosen color\" mana make any colour in the deck's identity",
		"\"if an opponent controls more lands than you\" is false unless an override says assume: true",
		"mana made in a turn lasts the whole turn",
		"X is 0; Phyrexian mana is paid with life; restricted mana (\"spend this mana only\") is not counted",
	}
	for _, d := range decks {
		for _, p := range append(append([]*Profile(nil), d.Commanders...), d.Cards...) {
			if p.Assume {
				out = append(out, fmt.Sprintf("%s: %s is assumed true", d.Name, p.Name))
			}
		}
	}
	return out
}

// BuildReport aggregates records into a report.
func BuildReport(decks []*Deck, records [][]GameRecord, info RunInfo, cd CardData) (*Report, []string) {
	rep := &Report{SchemaVersion: 1, Run: info, CardData: cd, Assumptions: Assumptions(decks)}
	for v, d := range decks {
		rep.Variants = append(rep.Variants, variantReport(d, records[v], info.Turns))
	}
	var warns []string
	if len(decks) == 2 {
		var p *Paired
		p, warns = paired(decks[0], decks[1], records[0], records[1], info.Turns)
		rep.Paired = p
	}
	return rep, warns
}

func variantReport(d *Deck, recs []GameRecord, turns int) VariantReport {
	vr := VariantReport{Deck: d.Path, Name: d.Name, DeckSHA256: d.SHA256, Gaps: d.Gaps, Games: len(recs)}
	if vr.Gaps == nil {
		vr.Gaps = []string{}
	}
	if d.Overrides != nil {
		p := d.Overrides.Path
		vr.Overrides = &p
	}
	for _, p := range append(append([]*Profile(nil), d.Commanders...), d.Cards...) {
		vr.Models = append(vr.Models, ModelRow{Slot: p.Slot, Name: p.Name, Kind: p.Kind(), From: p.From, Detail: p.Detail()})
	}
	n := float64(len(recs))
	if n == 0 {
		return vr
	}
	var onPlay, mull, flood int
	for _, r := range recs {
		if r.OnPlay {
			onPlay++
		}
		if r.Mulligans > 0 {
			mull++
		}
		if r.Flood {
			flood++
		}
	}
	vr.OnPlayShare, vr.MulliganRate, vr.FloodRate = r4(float64(onPlay)/n), r4(float64(mull)/n), r4(float64(flood)/n)

	for t := 0; t < turns; t++ {
		col := func(f func(TurnRecord) int) Dist {
			xs := make([]float64, len(recs))
			for i, r := range recs {
				xs[i] = float64(f(r.Turns[t]))
			}
			return dist(xs)
		}
		rate := func(f func(TurnRecord) bool) float64 {
			k := 0
			for _, r := range recs {
				if f(r.Turns[t]) {
					k++
				}
			}
			return r4(float64(k) / n)
		}
		vr.Turns = append(vr.Turns, TurnReport{
			Turn:        t + 1,
			LandsMain1:  col(func(x TurnRecord) int { return x.LandsMain1 }),
			ManaMain1:   col(func(x TurnRecord) int { return x.ManaMain1 }),
			Lands:       col(func(x TurnRecord) int { return x.Lands }),
			Mana:        col(func(x TurnRecord) int { return x.Mana }),
			Spent:       col(func(x TurnRecord) int { return x.Spent }),
			HandEnd:     col(func(x TurnRecord) int { return x.HandEnd }),
			MissedDrop:  rate(func(x TurnRecord) bool { return x.MissedDrop }),
			ColourScrew: rate(func(x TurnRecord) bool { return x.ColourScrew }),
		})
	}

	vr.LandDropsHitThrough = map[string]float64{}
	for upto := 2; upto <= 6 && upto <= turns; upto++ {
		k := 0
		for _, r := range recs {
			if missedThrough(r, upto) == 0 {
				k++
			}
		}
		vr.LandDropsHitThrough[strconv.Itoa(upto)] = r4(float64(k) / n)
	}

	vr.Commander.CastBy = map[string]float64{}
	var cast []float64
	for _, by := range []int{4, 5, 6} {
		k := 0
		for _, r := range recs {
			if r.CommanderTurn != nil && *r.CommanderTurn <= by {
				k++
			}
		}
		vr.Commander.CastBy[strconv.Itoa(by)] = r4(float64(k) / n)
	}
	for _, r := range recs {
		if r.CommanderTurn != nil {
			cast = append(cast, float64(*r.CommanderTurn))
		}
	}
	vr.Commander.Never = r4(float64(len(recs)-len(cast)) / n)
	if len(cast) > 0 {
		dd := dist(cast)
		vr.Commander.Median, vr.Commander.Q1, vr.Commander.Q3 = &dd.Median, &dd.Q1, &dd.Q3
	}

	var spent, main1, post int
	for _, r := range recs {
		for t := 0; t < 6 && t < turns; t++ {
			spent += r.Turns[t].Spent
			main1 += r.Turns[t].ManaMain1
			post += r.Turns[t].Mana
		}
	}
	if main1 > 0 {
		x := r4(float64(spent) / float64(main1))
		vr.ManaUseT6.Forge = &x
	}
	if post > 0 {
		x := r4(float64(spent) / float64(post))
		vr.ManaUseT6.PostDrop = &x
	}
	return vr
}

func missedThrough(r GameRecord, upto int) int {
	k := 0
	for t := 0; t < upto && t < len(r.Turns); t++ {
		if r.Turns[t].MissedDrop {
			k++
		}
	}
	return k
}

func paired(a, b *Deck, ra, rb []GameRecord, turns int) (*Paired, []string) {
	p := &Paired{Games: len(ra), Numeric: map[string]NumericDiff{}, Binary: map[string]BinaryDiff{}}
	for i := range a.Cards {
		if i < len(b.Cards) && a.Cards[i].Name != b.Cards[i].Name {
			p.SlotsDiffering++
		}
	}
	var warns []string
	if p.SlotsDiffering > 10 {
		warns = append(warns, fmt.Sprintf("%d slots differ between %s and %s: was the second built with deck --base?", p.SlotsDiffering, a.Path, b.Path))
	}
	at := func(r GameRecord, t int, f func(TurnRecord) int) float64 {
		if t > len(r.Turns) {
			return math.NaN()
		}
		return float64(f(r.Turns[t-1]))
	}
	cmdrTurn := func(r GameRecord) float64 {
		if r.CommanderTurn == nil {
			return float64(turns + 1)
		}
		return float64(*r.CommanderTurn)
	}
	numeric := map[string]func(GameRecord) float64{
		"lands_main1_t3": func(r GameRecord) float64 { return at(r, 3, func(x TurnRecord) int { return x.LandsMain1 }) },
		"lands_main1_t5": func(r GameRecord) float64 { return at(r, 5, func(x TurnRecord) int { return x.LandsMain1 }) },
		"lands_main1_t7": func(r GameRecord) float64 { return at(r, 7, func(x TurnRecord) int { return x.LandsMain1 }) },
		"mana_t5":        func(r GameRecord) float64 { return at(r, 5, func(x TurnRecord) int { return x.Mana }) },
		"spent_through_t6": func(r GameRecord) float64 {
			s := 0
			for t := 0; t < 6 && t < len(r.Turns); t++ {
				s += r.Turns[t].Spent
			}
			return float64(s)
		},
		"commander_turn":          cmdrTurn,
		"missed_drops_through_t4": func(r GameRecord) float64 { return float64(missedThrough(r, 4)) },
	}
	binary := map[string]func(GameRecord) bool{
		"commander_by_5":    func(r GameRecord) bool { return r.CommanderTurn != nil && *r.CommanderTurn <= 5 },
		"missed_drop_by_t4": func(r GameRecord) bool { return missedThrough(r, 4) > 0 },
		"colour_screw_by_t5": func(r GameRecord) bool {
			for t := 0; t < 5 && t < len(r.Turns); t++ {
				if r.Turns[t].ColourScrew {
					return true
				}
			}
			return false
		},
		"flood": func(r GameRecord) bool { return r.Flood },
	}
	for name, f := range numeric {
		var diffs []float64
		for i := range ra {
			x := f(rb[i]) - f(ra[i])
			if !math.IsNaN(x) {
				diffs = append(diffs, x)
			}
		}
		if len(diffs) == 0 {
			continue
		}
		m, se := meanSE(diffs)
		p.Numeric[name] = NumericDiff{MeanDiff: r4(m), CI95: [2]float64{r4(m - 1.96*se), r4(m + 1.96*se)}}
	}
	for name, f := range binary {
		var aOnly, bOnly int
		for i := range ra {
			x, y := f(ra[i]), f(rb[i])
			if x && !y {
				aOnly++
			}
			if y && !x {
				bOnly++
			}
		}
		p.Binary[name] = binaryDiff(aOnly, bOnly, len(ra))
	}
	return p, warns
}

func binaryDiff(aOnly, bOnly, n int) BinaryDiff {
	bd := BinaryDiff{AOnly: aOnly, BOnly: bOnly}
	if n <= 0 {
		return bd
	}
	nf := float64(n)
	delta := float64(bOnly - aOnly)
	diff := delta / nf
	v := float64(aOnly+bOnly) - delta*delta/nf
	if v < 0 {
		v = 0
	}
	se := math.Sqrt(v) / nf
	bd.Diff = r4(diff)
	bd.CI95 = [2]float64{r4(diff - 1.96*se), r4(diff + 1.96*se)}
	return bd
}

func meanSE(xs []float64) (float64, float64) {
	n := float64(len(xs))
	var s float64
	for _, x := range xs {
		s += x
	}
	m := s / n
	if len(xs) < 2 {
		return m, 0
	}
	var ss float64
	for _, x := range xs {
		ss += (x - m) * (x - m)
	}
	return m, math.Sqrt(ss/(n-1)) / math.Sqrt(n)
}

// dist computes the mean and type-7 quartiles (the median matches results.sqlite's rule).
func dist(xs []float64) Dist {
	if len(xs) == 0 {
		return Dist{}
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	var sum float64
	for _, x := range s {
		sum += x
	}
	q := func(p float64) float64 {
		h := p * float64(len(s)-1)
		lo := math.Floor(h)
		if int(lo)+1 >= len(s) {
			return s[len(s)-1]
		}
		return s[int(lo)] + (h-lo)*(s[int(lo)+1]-s[int(lo)])
	}
	return Dist{Mean: r4(sum / float64(len(s))), Q1: r4(q(0.25)), Median: r4(q(0.5)), Q3: r4(q(0.75))}
}

func r4(x float64) float64 { return math.Round(x*1e4) / 1e4 }

// Marshal writes the report as two-space-indented JSON with a trailing newline.
func (r *Report) Marshal() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// WriteText prints the summary table.
func (r *Report) WriteText(w io.Writer) {
	for _, v := range r.Variants {
		fmt.Fprintf(w, "%s  %d games  on the play %.0f%%  mulligan %.1f%%  flood %.1f%%\n",
			v.Name, v.Games, 100*v.OnPlayShare, 100*v.MulliganRate, 100*v.FloodRate)
		c := v.Commander
		med := "never"
		if c.Median != nil {
			med = fmt.Sprintf("median %.1f (q1 %.1f, q3 %.1f)", *c.Median, *c.Q1, *c.Q3)
		}
		fmt.Fprintf(w, "  commander: %s; by 4 %.1f%%, by 5 %.1f%%, by 6 %.1f%%, never %.1f%%\n",
			med, 100*c.CastBy["4"], 100*c.CastBy["5"], 100*c.CastBy["6"], 100*c.Never)
		var drops []string
		for k := 2; k <= 6; k++ {
			if x, ok := v.LandDropsHitThrough[strconv.Itoa(k)]; ok {
				drops = append(drops, fmt.Sprintf("t%d %.1f%%", k, 100*x))
			}
		}
		fmt.Fprintf(w, "  land drops hit through: %s\n", strings.Join(drops, ", "))
		if v.ManaUseT6.Forge != nil && v.ManaUseT6.PostDrop != nil {
			fmt.Fprintf(w, "  mana use t1-6: %.2f of main-1 mana, %.2f of post-drop mana\n", *v.ManaUseT6.Forge, *v.ManaUseT6.PostDrop)
		}
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
		fmt.Fprintln(tw, "  turn\tlands@m1\tmana@m1\tlands\tmana\tspent\thand\tmissed%\tscrew%\t")
		for _, t := range v.Turns {
			fmt.Fprintf(tw, "  %d\t%.2f\t%.2f\t%.2f\t%.2f\t%.2f\t%.2f\t%.1f\t%.1f\t\n", t.Turn,
				t.LandsMain1.Mean, t.ManaMain1.Mean, t.Lands.Mean, t.Mana.Mean, t.Spent.Mean, t.HandEnd.Mean,
				100*t.MissedDrop, 100*t.ColourScrew)
		}
		tw.Flush()
		if len(v.Gaps) > 0 {
			fmt.Fprintf(w, "  gaps: %d (goldfish cards lists them)\n", len(v.Gaps))
		}
		fmt.Fprintln(w)
	}
	if p := r.Paired; p != nil {
		la, lb := r.Variants[0].Name, r.Variants[1].Name
		if la == lb {
			la, lb = r.Variants[0].Deck, r.Variants[1].Deck
		}
		fmt.Fprintf(w, "paired, B minus A (A %s, B %s), %d games, %d slots differ\n", la, lb, p.Games, p.SlotsDiffering)
		names := make([]string, 0, len(p.Numeric))
		for k := range p.Numeric {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			d := p.Numeric[k]
			fmt.Fprintf(w, "  %-24s %+.3f  [%+.3f, %+.3f]\n", k, d.MeanDiff, d.CI95[0], d.CI95[1])
		}
		names = names[:0]
		for k := range p.Binary {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			d := p.Binary[k]
			fmt.Fprintf(w, "  %-24s %+.2f%%  [%+.2f%%, %+.2f%%]  (A only %d, B only %d)\n",
				k, 100*d.Diff, 100*d.CI95[0], 100*d.CI95[1], d.AOnly, d.BOnly)
		}
	}
}
