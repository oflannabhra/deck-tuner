package goldfish

import (
	"math/rand/v2"
	"reflect"
	"testing"
)

// Hand-made profiles, so these tests need no card data.

func basicLand(name string, c Colours, t LandTypes) *Profile {
	return &Profile{Name: name, Lands: []*Land{{Face: name, Produces: Mana{c}, Types: t, Basic: true}}}
}

func plains() *Profile { return basicLand("Plains", W, Plains) }
func island() *Profile { return basicLand("Island", U, Island) }

func land(name string, m Mana, e Enters) *Profile {
	return &Profile{Name: name, Lands: []*Land{{Face: name, Produces: m, Enters: e}}}
}

func spell(name, cost string) *Profile {
	c, err := ParseCost(cost)
	if err != nil {
		panic(err)
	}
	return &Profile{Name: name, Spell: &Spell{Face: name, Cost: c}}
}

func permanent(name, cost string) *Profile {
	p := spell(name, cost)
	p.Spell.Permanent = true
	return p
}

func rock(name, cost string, m Mana, filter int) *Profile {
	p := permanent(name, cost)
	p.Source = &Source{Produces: m, Cost: filter}
	return p
}

func commander(name, cost string) *Profile {
	p := permanent(name, cost)
	p.Spell.Creature, p.Spell.Legendary, p.Commander = true, true, true
	return p
}

// filler is an uncastable spell, so it never uses mana.
func filler(n int) []*Profile {
	out := make([]*Profile, n)
	for i := range out {
		out[i] = spell("Filler", "{9}{W}{U}")
	}
	return out
}

// stack builds a deck whose library is exactly cards, top first, and a deal that keeps that order.
func stack(onPlay bool, cmdr *Profile, cards ...*Profile) (*Deck, Deal) {
	d := &Deck{Name: "test", Identity: W | U}
	if cmdr != nil {
		d.Commanders = []*Profile{cmdr}
	} else {
		d.Commanders = []*Profile{commander("Big Commander", "{20}")}
	}
	deal := Deal{OnPlay: onPlay}
	for i, c := range cards {
		cc := *c
		cc.Slot = i + 1
		d.Cards = append(d.Cards, &cc)
		deal.Library = append(deal.Library, i+1)
	}
	return d, deal
}

func play(t *testing.T, cfg Config, d *Deck, deal Deal) GameRecord {
	t.Helper()
	cfg.Mulligan = "never"
	return Play(d, cfg, deal, rand.NewPCG(1, 2))
}

func cat(parts ...[]*Profile) []*Profile {
	var out []*Profile
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func of(ps ...*Profile) []*Profile { return ps }

func TestLandEveryTurn(t *testing.T) {
	cards := make([]*Profile, 40)
	for i := range cards {
		if i%2 == 0 {
			cards[i] = plains()
		} else {
			cards[i] = spell("Bear", "{1}{W}")
		}
	}
	d, deal := stack(true, nil, cards...)
	rec := play(t, DefaultConfig(), d, deal)
	// Half the cards are lands: on the play, 7 lands by turn 7, then none left in hand.
	for _, tr := range rec.Turns[:7] {
		if tr.MissedDrop || tr.LandsMain1 != tr.Turn-1 || tr.Lands != tr.Turn {
			t.Fatalf("turn %d: %+v", tr.Turn, tr)
		}
	}
	if rec.Turns[1].Spent != 2 {
		t.Errorf("turn 2 spent %d, want 2 (a bear)", rec.Turns[1].Spent)
	}
}

func TestSolRingTurnOne(t *testing.T) {
	sol := rock("Sol Ring", "{1}", Mana{C, C}, 0)
	d, deal := stack(true, nil, cat(of(plains(), plains(), sol), filler(20))...)
	rec := play(t, DefaultConfig(), d, deal)
	if got := rec.Turns[1]; got.ManaMain1 != 3 || got.Mana != 4 {
		t.Errorf("turn 2: mana_main1 %d mana %d, want 3 and 4", got.ManaMain1, got.Mana)
	}
	if rec.Turns[0].Spent != 1 {
		t.Errorf("turn 1 spent %d, want 1", rec.Turns[0].Spent)
	}
}

func TestSignetNeedsInput(t *testing.T) {
	signet := rock("Azorius Signet", "{2}", Mana{W, U}, 1)
	d, deal := stack(true, nil, cat(of(plains(), island(), plains(), signet), filler(20))...)
	rec := play(t, DefaultConfig(), d, deal)
	if rec.Turns[1].Spent != 2 {
		t.Fatalf("turn 2 spent %d, want 2 (the Signet)", rec.Turns[1].Spent)
	}
	if got := rec.Turns[2]; got.ManaMain1 != 3 || got.Mana != 4 {
		t.Errorf("turn 3: mana_main1 %d mana %d, want 3 and 4", got.ManaMain1, got.Mana)
	}
}

func TestCheckLand(t *testing.T) {
	fortress := func() *Profile {
		return land("Glacial Fortress", Mana{W | U}, Enters{Kind: IfTypes, Types: Plains | Island})
	}
	// Alone, it enters tapped.
	d, deal := stack(true, nil, cat(of(fortress()), filler(20))...)
	if rec := play(t, DefaultConfig(), d, deal); rec.Turns[0].Mana != 0 {
		t.Errorf("alone: turn 1 mana %d, want 0", rec.Turns[0].Mana)
	}
	// After a Plains, untapped. The 8th card is drawn on turn 2 (on the play).
	d, deal = stack(true, nil, cat(of(plains()), filler(6), of(fortress()), filler(20))...)
	if rec := play(t, DefaultConfig(), d, deal); rec.Turns[1].Mana != 2 {
		t.Errorf("after Plains: turn 2 mana %d, want 2", rec.Turns[1].Mana)
	}
}

func TestBounceLand(t *testing.T) {
	chancery := land("Azorius Chancery", Mana{W, U}, Enters{Kind: EntersTapped})
	chancery.Lands[0].Bounce = true
	d, deal := stack(true, nil, cat(of(plains(), chancery), filler(20))...)
	rec := play(t, DefaultConfig(), d, deal)
	// Turn 1 Plains (Chancery would return itself); turn 2 Chancery returns the Plains
	// after tapping it; turn 3 the Plains again.
	t1, t2, t3 := rec.Turns[0], rec.Turns[1], rec.Turns[2]
	if t1.Lands != 1 || t2.Lands != 1 || t2.Mana != 1 || t3.LandsMain1 != 1 || t3.Lands != 2 || t3.Mana != 3 {
		t.Errorf("turns: %+v %+v %+v", t1, t2, t3)
	}
}

func TestTaplandFirstWhenNothingToCast(t *testing.T) {
	gate := land("Azorius Guildgate", Mana{W | U}, Enters{Kind: EntersTapped})
	d, deal := stack(true, nil, cat(of(plains(), gate), filler(20))...)
	rec := play(t, DefaultConfig(), d, deal)
	if rec.Turns[0].Mana != 0 || rec.Turns[1].Mana != 2 {
		t.Errorf("want the Guildgate on turn 1: %+v %+v", rec.Turns[0], rec.Turns[1])
	}
	// With a one-drop in hand, the Plains goes first and the one-drop is cast.
	d, deal = stack(true, nil, cat(of(plains(), gate, spell("Path", "{W}")), filler(20))...)
	rec = play(t, DefaultConfig(), d, deal)
	if rec.Turns[0].Spent != 1 {
		t.Errorf("want Plains and the one-drop on turn 1: %+v", rec.Turns[0])
	}
}

func TestFetchFindsMissingColour(t *testing.T) {
	strand := land("Flooded Strand", nil, Enters{})
	strand.Lands[0].Produces = nil
	strand.Lands[0].Fetch = []Fetch{{Types: Plains | Island, Count: 1, To: ToBattlefield}}
	d, deal := stack(true, nil, cat(of(plains(), strand), filler(5), of(plains(), plains(), island()), filler(10))...)
	g := &game{d: d, cfg: DefaultConfig(), pcg: rand.NewPCG(1, 2), onPlay: true}
	g.r = rand.New(g.pcg)
	for _, slot := range deal.Library {
		g.library = append(g.library, d.Cards[slot-1])
	}
	g.draw(7)
	g.turn = 1
	g.fillPool()
	g.enterLand(g.hand[0], g.hand[0].Lands[0], false) // the Plains
	g.enterLand(g.hand[1], g.hand[1].Lands[0], false) // the Strand
	if g.coloursOnBoard() != W|U {
		t.Errorf("colours on board %s, want W/U", g.coloursOnBoard())
	}
}

func TestCommanderOnCurveAndColourScrew(t *testing.T) {
	cmdr := commander("Kwain", "{1}{W}{U}")
	d, deal := stack(true, cmdr, cat(of(plains(), plains(), island()), filler(20))...)
	rec := play(t, DefaultConfig(), d, deal)
	if rec.CommanderTurn == nil || *rec.CommanderTurn != 3 {
		t.Errorf("commander turn %v, want 3", rec.CommanderTurn)
	}
	d, deal = stack(true, cmdr, cat(of(plains(), plains(), plains()), filler(20))...)
	rec = play(t, DefaultConfig(), d, deal)
	if rec.CommanderTurn != nil || !rec.Turns[2].ColourScrew {
		t.Errorf("no blue: commander %v, turn 3 %+v", rec.CommanderTurn, rec.Turns[2])
	}
}

func TestCommanderBeforeRampWhenOnlyOneFits(t *testing.T) {
	cmdr := commander("Kwain", "{1}{W}{U}")
	signet := rock("Azorius Signet", "{2}", Mana{W, U}, 1)
	d, deal := stack(true, cmdr, cat(of(plains(), island(), plains(), signet), filler(20))...)
	rec := play(t, DefaultConfig(), d, deal)
	// Turn 2: Signet (nothing else fits). Turn 3: 3 lands + Signet = 4 mana: the
	// commander (3) is cast; nothing else is castable.
	if rec.CommanderTurn == nil || *rec.CommanderTurn != 3 {
		t.Errorf("commander turn %v, want 3", rec.CommanderTurn)
	}
}

func TestEachTurnDrawAndNoMaxHand(t *testing.T) {
	mine := permanent("Howling Mine", "{2}")
	mine.EachTurn = &Effect{Draw: 1}
	d, deal := stack(true, nil, cat(of(plains(), plains(), mine), filler(30))...)
	rec := play(t, DefaultConfig(), d, deal)
	// Turn 2: Mine cast. Turn 3: two cards drawn, no land left to play.
	if rec.Turns[2].HandEnd-rec.Turns[1].HandEnd != 2 {
		t.Errorf("hand turn 2 %d turn 3 %d", rec.Turns[1].HandEnd, rec.Turns[2].HandEnd)
	}
	off := DefaultConfig()
	off.DrawModel = false
	rec = play(t, off, d, deal)
	if rec.Turns[2].HandEnd-rec.Turns[1].HandEnd != 1 {
		t.Errorf("draw model off: hand turn 2 %d turn 3 %d", rec.Turns[1].HandEnd, rec.Turns[2].HandEnd)
	}

	// Discard to seven, unless a no-maximum-hand-size card is out.
	vessel := rock("Thought Vessel", "{2}", Mana{C}, 0)
	vessel.NoMaxHand = true
	d, deal = stack(true, nil, cat(filler(7), filler(30))...)
	rec = play(t, DefaultConfig(), d, deal)
	if rec.Turns[1].HandEnd != 7 {
		t.Errorf("hand at end of turn 2 %d, want 7", rec.Turns[1].HandEnd)
	}
	d, deal = stack(true, nil, cat(of(plains(), plains(), vessel), filler(30))...)
	rec = play(t, DefaultConfig(), d, deal)
	if rec.Turns[5].HandEnd <= 7 {
		t.Errorf("with Thought Vessel, hand at end of turn 6 %d, want more than 7", rec.Turns[5].HandEnd)
	}
}

func TestDeterministic(t *testing.T) {
	cards := cat(of(plains(), island()), filler(3))
	for i := 0; i < 30; i++ {
		cards = append(cards, plains(), spell("Bear", "{1}{W}"), island())
	}
	d, _ := stack(false, nil, cards...)
	deal := Deal{Library: rand.New(rand.NewPCG(7, 7)).Perm(len(d.Cards))}
	for i := range deal.Library {
		deal.Library[i]++
	}
	cfg := DefaultConfig()
	a := Play(d, cfg, deal, rand.NewPCG(3, 4))
	b := Play(d, cfg, deal, rand.NewPCG(3, 4))
	if !reflect.DeepEqual(a, b) {
		t.Error("same input, different records")
	}
}
