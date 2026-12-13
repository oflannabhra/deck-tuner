package goldfish

import (
	"math/rand/v2"
	"sort"
)

// Config holds the play parameters (docs/goldfish-json.md "Play rules").
type Config struct {
	Turns     int
	Mulligan  string // "keep-2-5" or "never"
	DrawModel bool   // false: draw effects do nothing
	Sources   bool   // false: every non-land card is a plain spell
}

// DefaultConfig is the documented default.
func DefaultConfig() Config {
	return Config{Turns: 10, Mulligan: "keep-2-5", DrawModel: true, Sources: true}
}

// TurnRecord is one own turn of one game.
type TurnRecord struct {
	Turn          int  `json:"turn"`
	LandsMain1    int  `json:"lands_main1"`
	ManaMain1     int  `json:"mana_main1"`
	Lands         int  `json:"lands"`
	Mana          int  `json:"mana"`
	Spent         int  `json:"spent"`
	HandEnd       int  `json:"hand_end"`
	MissedDrop    bool `json:"missed_drop"`
	ColourScrew   bool `json:"colour_screw"`
	LandDiscards  int  `json:"land_discards"`
	LandCardsSeen int  `json:"land_cards_seen"`
}

// GameRecord is one game.
type GameRecord struct {
	Variant       int          `json:"variant"`
	Game          int          `json:"game"`
	Seed          int64        `json:"seed"`
	JobID         string       `json:"job_id,omitempty"`
	OnPlay        bool         `json:"on_play"`
	Mulligans     int          `json:"mulligans"`
	CommanderTurn *int         `json:"commander_turn"`
	Flood         bool         `json:"flood"`
	Turns         []TurnRecord `json:"turns"`
}

// Deal is where a game starts: library order by slot (top first) and the seat.
type Deal struct {
	Library []int
	OnPlay  bool
}

// unit is one mana in the pool.
type unit struct {
	c        Colours
	treasure bool
}

type perm struct {
	p       *Profile
	land    *Land // the face played, for lands
	tapped  bool  // entered tapped this turn (no mana until next untap)
	fresh   bool  // entered this turn (summoning sickness)
	tappedA bool  // its mana is already in the pool this turn
}

type game struct {
	d   *Deck
	cfg Config
	pcg *rand.PCG
	r   *rand.Rand

	library []*Profile
	hand    []*Profile
	bf      []*perm
	command []*Profile
	pool    []unit

	onPlay        bool
	turn          int
	landsPlayed   int
	landCardsSeen int
	spent         int
	castMV        int
	cmdrCast      bool
}

// Play plays one game. rng drives mulligans and in-game shuffles.
func Play(d *Deck, cfg Config, deal Deal, pcg *rand.PCG) GameRecord {
	g := &game{d: d, cfg: cfg, pcg: pcg, r: rand.New(pcg), onPlay: deal.OnPlay}
	g.library = make([]*Profile, len(deal.Library))
	for i, slot := range deal.Library {
		g.library[i] = d.Cards[slot-1]
	}
	g.command = append([]*Profile(nil), d.Commanders...)
	rec := GameRecord{OnPlay: deal.OnPlay}
	rec.Mulligans = g.mulligan()

	landDiscardsBy6 := 0
	for t := 1; t <= cfg.Turns; t++ {
		g.turn = t
		tr := g.playTurn()
		rec.Turns = append(rec.Turns, tr)
		if g.cmdrCast && rec.CommanderTurn == nil {
			ct := t
			rec.CommanderTurn = &ct
		}
		if t <= 6 {
			landDiscardsBy6 += tr.LandDiscards
		}
		if t == 6 {
			rec.Flood = landDiscardsBy6 > 0 || g.landsInHand() >= 2
		}
	}
	return rec
}

// ---------------------------------------------------------------- setup

func (g *game) draw(n int) {
	for i := 0; i < n && len(g.library) > 0; i++ {
		c := g.library[0]
		g.library = g.library[1:]
		g.hand = append(g.hand, c)
		if c.IsLand() {
			g.landCardsSeen++
		}
	}
}

func (g *game) shuffle() {
	g.r.Shuffle(len(g.library), func(i, j int) { g.library[i], g.library[j] = g.library[j], g.library[i] })
}

func (g *game) landsInHand() int {
	n := 0
	for _, c := range g.hand {
		if c.IsLand() {
			n++
		}
	}
	return n
}

// mulligan deals the opening hand and returns the number of mulligans.
func (g *game) mulligan() int {
	g.draw(7)
	if g.cfg.Mulligan == "never" {
		return 0
	}
	for m := 0; ; m++ {
		bottom := 0
		if m >= 2 {
			bottom = m - 1
		}
		if m > 0 {
			g.library = append(g.library, g.hand...)
			g.hand = nil
			g.landCardsSeen = 0
			g.shuffle()
			g.draw(7)
			g.bottom(bottom)
		}
		lands := g.landsInHand()
		if (lands >= 2 && lands <= 5) || len(g.hand) <= 5 {
			return m
		}
	}
}

// bottom puts n cards from hand on the bottom: lands while more than 3 remain,
// otherwise the highest mana value spells.
func (g *game) bottom(n int) {
	for ; n > 0; n-- {
		idx := -1
		if g.landsInHand() > 3 {
			idx = g.pickLand(func(a, b *Profile) bool { return landValue(a) < landValue(b) })
		} else {
			idx = g.highestSpell()
		}
		if idx < 0 {
			idx = len(g.hand) - 1
		}
		c := g.hand[idx]
		if c.IsLand() {
			g.landCardsSeen--
		}
		g.hand = append(g.hand[:idx], g.hand[idx+1:]...)
		g.library = append(g.library, c)
	}
}

func landValue(p *Profile) int {
	best := 0
	for _, l := range p.Lands {
		v := 0
		for _, u := range l.Produces {
			v += u.count()
		}
		if len(l.Fetch) > 0 {
			v = 3
		}
		if l.Enters.Kind != EntersTapped {
			v++
		}
		if v > best {
			best = v
		}
	}
	return best
}

// pickLand returns the index of the land in hand that sorts first under less.
func (g *game) pickLand(less func(a, b *Profile) bool) int {
	idx := -1
	for i, c := range g.hand {
		if !c.IsLand() {
			continue
		}
		if idx < 0 || less(c, g.hand[idx]) || (!less(g.hand[idx], c) && c.Slot < g.hand[idx].Slot) {
			idx = i
		}
	}
	return idx
}

func (g *game) highestSpell() int {
	idx := -1
	for i, c := range g.hand {
		if c.IsLand() {
			continue
		}
		if idx < 0 || mv(c) > mv(g.hand[idx]) || (mv(c) == mv(g.hand[idx]) && c.Slot < g.hand[idx].Slot) {
			idx = i
		}
	}
	return idx
}

func mv(p *Profile) int {
	if p.Spell == nil {
		return 0
	}
	return p.Spell.Cost.MV()
}

// ---------------------------------------------------------------- the model, as the flags allow

func (g *game) source(p *Profile) *Source {
	if !g.cfg.Sources {
		return nil
	}
	return p.Source
}

func (g *game) effect(e *Effect) *Effect {
	if e == nil || !g.cfg.Sources {
		return nil
	}
	if !g.cfg.DrawModel && e.Draw > 0 {
		c := *e
		c.Draw = 0
		if len(c.Fetch) == 0 && c.UntapLands == 0 && c.Treasures == 0 {
			return nil
		}
		return &c
	}
	return e
}

func (g *game) activation(p *Profile) *Activation {
	if p.Activate == nil || g.effect(&p.Activate.Effect) == nil {
		return nil
	}
	a := *p.Activate
	a.Effect = *g.effect(&p.Activate.Effect)
	return &a
}

func (g *game) isRamp(p *Profile) bool {
	if !g.cfg.Sources {
		return false
	}
	return p.Source != nil || g.effect(p.OnCast).ramps() || g.effect(p.EachTurn).ramps() ||
		(g.activation(p) != nil && g.activation(p).Effect.ramps()) || p.ExtraLandDrops > 0
}

func (g *game) isDraw(p *Profile) bool {
	return g.effect(p.OnCast).draws() || g.effect(p.EachTurn).draws() || (g.activation(p) != nil && g.activation(p).Effect.draws())
}

func (g *game) noMaxHand() bool {
	if !g.cfg.Sources {
		return false
	}
	for _, pm := range g.bf {
		if pm.p.NoMaxHand {
			return true
		}
	}
	return false
}

func (g *game) landDrops() int {
	n := 1
	if g.cfg.Sources {
		for _, pm := range g.bf {
			n += pm.p.ExtraLandDrops
		}
	}
	return n
}

// ---------------------------------------------------------------- a turn

func (g *game) playTurn() TurnRecord {
	tr := TurnRecord{Turn: g.turn}
	for _, pm := range g.bf {
		pm.tapped, pm.fresh, pm.tappedA = false, false, false
	}
	g.spent, g.castMV, g.landsPlayed = 0, 0, 0
	// Treasures persist; everything else in the pool empties between turns.
	var keep []unit
	for _, u := range g.pool {
		if u.treasure {
			keep = append(keep, u)
		}
	}
	g.pool = keep

	// Upkeep.
	for _, pm := range append([]*perm(nil), g.bf...) {
		if e := g.effect(pm.p.EachTurn); e != nil {
			g.apply(e)
		}
	}
	// Draw step.
	if !(g.turn == 1 && g.onPlay) {
		g.draw(1)
	}
	tr.LandCardsSeen = g.landCardsSeen

	// Snapshot at the start of main phase 1.
	g.fillPool()
	tr.LandsMain1 = g.landCount()
	tr.ManaMain1 = g.poolSize(false)

	// Land drop(s), then cast.
	for i := 0; i < g.landDrops(); i++ {
		if !g.playBestLand() {
			break
		}
	}
	tr.MissedDrop = g.landsPlayed == 0
	tr.Lands = g.landCount()
	tr.Mana = g.poolSize(false)
	g.castStep()
	tr.ColourScrew = g.colourScrew()

	// End of turn: activations with leftover mana, then discard.
	g.activations()
	tr.Spent = g.spent
	tr.LandDiscards = g.discard()
	tr.HandEnd = len(g.hand)
	return tr
}

func (g *game) landCount() int {
	n := 0
	for _, pm := range g.bf {
		if pm.land != nil {
			n++
		}
	}
	return n
}

// poolSize counts the mana available now (treasures only when asked).
func (g *game) poolSize(withTreasure bool) int {
	n := 0
	for _, u := range g.pool {
		if withTreasure || !u.treasure {
			n++
		}
	}
	return n
}

// fillPool taps everything that can make mana into the pool. Mana in the pool
// lasts the whole turn here: a simplification that main phase 1 is one phase.
func (g *game) fillPool() {
	var filters []*perm
	for _, pm := range g.bf {
		if pm.tappedA || pm.tapped {
			continue
		}
		prod, cost := g.production(pm)
		if prod == nil {
			continue
		}
		if cost > 0 {
			filters = append(filters, pm)
			continue
		}
		pm.tappedA = true
		g.addMana(prod)
	}
	for _, pm := range filters {
		g.runFilter(pm)
	}
}

// production says what a permanent makes now, and its generic cost.
func (g *game) production(pm *perm) (Mana, int) {
	if pm.land != nil {
		return pm.land.Produces, pm.land.Cost
	}
	s := g.source(pm.p)
	if s == nil || s.Sacrifice || (s.Sick && pm.fresh) || (s.EntersTapped && pm.fresh) {
		return nil, 0
	}
	return s.Produces, s.Cost
}

func (g *game) addMana(m Mana) {
	for _, c := range m {
		g.pool = append(g.pool, unit{c: c})
	}
}

// runFilter pays a filter's cost from the pool (narrowest non-treasure first) and adds its output.
func (g *game) runFilter(pm *perm) {
	prod, cost := g.production(pm)
	if g.poolSize(false) < cost {
		return
	}
	for i := 0; i < cost; i++ {
		g.removeUnit(g.narrowest(false))
	}
	pm.tappedA = true
	g.addMana(prod)
}

func (g *game) narrowest(allowTreasure bool) int {
	idx := -1
	for i, u := range g.pool {
		if u.treasure && !allowTreasure {
			continue
		}
		if idx < 0 || unitLess(u, g.pool[idx]) {
			idx = i
		}
	}
	return idx
}

// unitLess orders units by preference for spending: non-treasure first, then fewer colours, C first.
func unitLess(a, b unit) bool {
	if a.treasure != b.treasure {
		return !a.treasure
	}
	if a.c.count() != b.c.count() {
		return a.c.count() < b.c.count()
	}
	return a.c < b.c
}

func (g *game) removeUnit(i int) {
	g.pool = append(g.pool[:i], g.pool[i+1:]...)
}

func (g *game) removePerm(pm *perm) {
	for i, x := range g.bf {
		if x == pm {
			g.bf = append(g.bf[:i], g.bf[i+1:]...)
			return
		}
	}
}

// ---------------------------------------------------------------- payment

// payPlan returns the pool indices that pay cost, or nil if it cannot be paid.
func payPlan(pool []unit, cost Cost) []int {
	if len(pool) < cost.MV() {
		return nil
	}
	order := make([]int, len(pool))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return unitLess(pool[order[a]], pool[order[b]]) })

	// Coloured pips: bipartite matching (Kuhn), narrowest pips first, narrowest units first.
	pips := append([]Colours(nil), cost.Pips...)
	sort.SliceStable(pips, func(a, b int) bool { return pips[a].count() < pips[b].count() })
	owner := make([]int, len(pool)) // pool index -> pip index, -1 free
	for i := range owner {
		owner[i] = -1
	}
	var try func(p int, seen []bool) bool
	try = func(p int, seen []bool) bool {
		for _, ui := range order {
			if seen[ui] || pool[ui].c&pips[p] == 0 {
				continue
			}
			seen[ui] = true
			if owner[ui] < 0 || try(owner[ui], seen) {
				owner[ui] = p
				return true
			}
		}
		return false
	}
	for p := range pips {
		if !try(p, make([]bool, len(pool))) {
			return nil
		}
	}
	var used []int
	for ui, p := range owner {
		if p >= 0 {
			used = append(used, ui)
		}
	}
	need := cost.Generic
	for _, ui := range order {
		if need == 0 {
			break
		}
		if owner[ui] < 0 {
			used = append(used, ui)
			need--
		}
	}
	if need > 0 {
		return nil
	}
	return used
}

func (g *game) canPay(cost Cost) bool { return payPlan(g.pool, cost) != nil }

func (g *game) pay(cost Cost) bool {
	used := payPlan(g.pool, cost)
	if used == nil {
		return false
	}
	sort.Sort(sort.Reverse(sort.IntSlice(used)))
	for _, i := range used {
		g.removeUnit(i)
	}
	g.spent += cost.MV()
	return true
}

// ---------------------------------------------------------------- lands

type landChoice struct {
	hand int
	face int
}

// playBestLand plays the land that casts the most mana value this turn (ties:
// enters tapped, adds a new colour, not a spell//land card, lowest slot).
func (g *game) playBestLand() bool {
	var choices []landChoice
	plainLand := false
	for _, c := range g.hand {
		if c.IsLand() && c.Spell == nil {
			plainLand = true
		}
	}
	hasLand := g.landCount() > 0
	for i, c := range g.hand {
		if !c.IsLand() || (plainLand && c.Spell != nil) {
			continue
		}
		for f, l := range c.Lands {
			if l.Bounce && !hasLand {
				continue // it would return itself
			}
			choices = append(choices, landChoice{i, f})
		}
	}
	if len(choices) == 0 {
		return false
	}
	best, bestScore := choices[0], landScore{}
	for k, ch := range choices {
		sim := g.clone()
		tapped := sim.playLand(ch)
		sim.castStep()
		s := landScore{castMV: sim.castMV, tapped: tapped, newColour: g.addsColour(g.hand[ch.hand].Lands[ch.face]),
			plain: g.hand[ch.hand].Spell == nil, slot: g.hand[ch.hand].Slot}
		if k == 0 || s.better(bestScore) {
			best, bestScore = ch, s
		}
	}
	g.playLand(best)
	return true
}

type landScore struct {
	castMV    int
	tapped    bool
	newColour bool
	plain     bool
	slot      int
}

func (s landScore) better(o landScore) bool {
	if s.castMV != o.castMV {
		return s.castMV > o.castMV
	}
	if s.tapped != o.tapped {
		return s.tapped
	}
	if s.newColour != o.newColour {
		return s.newColour
	}
	if s.plain != o.plain {
		return s.plain
	}
	return s.slot < o.slot
}

// colours made by lands and sources on the battlefield.
func (g *game) coloursOnBoard() Colours {
	var have Colours
	for _, pm := range g.bf {
		var m Mana
		if pm.land != nil {
			m = pm.land.Produces
		} else if s := g.source(pm.p); s != nil {
			m = s.Produces
		}
		for _, u := range m {
			have |= u
		}
	}
	return have
}

func (g *game) addsColour(l *Land) bool {
	have := g.coloursOnBoard()
	if len(l.Fetch) > 0 {
		return true
	}
	for _, u := range l.Produces {
		if u&^have&^C != 0 {
			return true
		}
	}
	return false
}

// playLand moves a land from hand to the battlefield. It reports whether the land entered tapped.
func (g *game) playLand(ch landChoice) bool {
	c := g.hand[ch.hand]
	g.hand = append(g.hand[:ch.hand], g.hand[ch.hand+1:]...)
	g.landsPlayed++
	return g.enterLand(c, c.Lands[ch.face], false)
}

// enterLand puts a land onto the battlefield, resolving fetches and bounces.
func (g *game) enterLand(c *Profile, l *Land, forceTapped bool) bool {
	if len(l.Fetch) > 0 {
		// A fetch land is sacrificed at once for what it finds.
		for _, f := range l.Fetch {
			g.search(f)
		}
		g.shuffle()
		return false
	}
	tapped := forceTapped || !g.entersUntapped(l)
	pm := &perm{p: c, land: l, tapped: tapped, fresh: true}
	if l.Bounce && !g.bounce() {
		g.hand = append(g.hand, c) // no other land: it returns itself
		return true
	}
	g.bf = append(g.bf, pm)
	if !tapped {
		prod, cost := g.production(pm)
		if cost > 0 {
			g.runFilter(pm)
		} else {
			pm.tappedA = true
			g.addMana(prod)
		}
	}
	return tapped
}

func (g *game) entersUntapped(l *Land) bool {
	e := l.Enters
	others := g.landCount()
	switch e.Kind {
	case EntersUntapped:
		return true
	case EntersTapped:
		return false
	case IfTypes:
		for _, pm := range g.bf {
			if pm.land != nil && pm.land.Types&e.Types != 0 {
				return true
			}
		}
		return false
	case IfLandsAtMost:
		return others <= e.N
	case IfLandsAtLeast:
		return others >= e.N
	case IfBasicLandsAtLeast:
		n := 0
		for _, pm := range g.bf {
			if pm.land != nil && pm.land.Basic {
				n++
			}
		}
		return n >= e.N
	case IfReveal:
		for _, c := range g.hand {
			for _, hl := range c.Lands {
				if hl.Types&e.Types != 0 {
					return true
				}
			}
		}
		return false
	case IfLegendaryCreature:
		for _, pm := range g.bf {
			if pm.p.Commander && pm.p.Spell != nil && pm.p.Spell.Creature {
				return true
			}
		}
		return false
	}
	return false
}

// bounce returns a land to hand: a basic if there is one, else the land making the fewest colours.
// Its mana, if already in the pool, stays. It reports false when there is no land to return.
func (g *game) bounce() bool {
	idx := -1
	for i, pm := range g.bf {
		if pm.land == nil {
			continue
		}
		if idx < 0 || bounceLess(pm, g.bf[idx]) {
			idx = i
		}
	}
	if idx < 0 {
		return false
	}
	pm := g.bf[idx]
	g.bf = append(g.bf[:idx], g.bf[idx+1:]...)
	g.hand = append(g.hand, pm.p)
	return true
}

func bounceLess(a, b *perm) bool {
	if a.land.Basic != b.land.Basic {
		return a.land.Basic
	}
	va, vb := landValue(a.p), landValue(b.p)
	if va != vb {
		return va < vb
	}
	return a.p.Slot < b.p.Slot
}

// search finds up to f.Count lands in the library.
func (g *game) search(f Fetch) {
	for n := 0; n < f.Count; n++ {
		idx := -1
		var bestFace *Land
		have := g.coloursOnBoard()
		for i, c := range g.library {
			// In the library a card has only its front face: spell//land cards are
			// not land cards, and a pathway enters as its front face.
			if !c.IsLand() || c.Spell != nil {
				continue
			}
			l := c.Lands[0]
			if (f.Basic && !l.Basic) || (f.Types != 0 && l.Types&f.Types == 0) {
				continue
			}
			if idx < 0 || g.fetchBetter(l, c, bestFace, g.library[idx], have, f.To != ToBattlefieldTapped) {
				idx, bestFace = i, l
			}
		}
		if idx < 0 {
			return
		}
		c := g.library[idx]
		g.library = append(g.library[:idx], g.library[idx+1:]...)
		switch f.To {
		case ToHand:
			g.hand = append(g.hand, c)
			if c.IsLand() {
				g.landCardsSeen++
			}
		default:
			g.landCardsSeen++
			g.enterLand(c, bestFace, f.To == ToBattlefieldTapped)
		}
	}
}

func (g *game) fetchBetter(l *Land, c *Profile, bl *Land, bc *Profile, have Colours, untappedDest bool) bool {
	newA, newB := newColours(l, have), newColours(bl, have)
	if newA != newB {
		return newA > newB
	}
	ca, cb := landColours(l), landColours(bl)
	if ca != cb {
		return ca > cb
	}
	if untappedDest {
		ua, ub := g.entersUntapped(l), g.entersUntapped(bl)
		if ua != ub {
			return ua
		}
	}
	return c.Slot < bc.Slot
}

func newColours(l *Land, have Colours) int {
	var u Colours
	for _, x := range l.Produces {
		u |= x
	}
	return (u &^ have &^ C).count()
}

func landColours(l *Land) int {
	var u Colours
	for _, x := range l.Produces {
		u |= x
	}
	return (u &^ C).count()
}

// ---------------------------------------------------------------- casting

// castStep casts what it can (docs/goldfish-json.md "Cast").
func (g *game) castStep() {
	if g.commanderPayable() {
		sim := g.clone()
		sim.castLoop(false)
		if !sim.anyCommanderCast(g) {
			g.castLoop(true)
			return
		}
	}
	g.castLoop(false)
}

func (g *game) commanderPayable() bool {
	for _, c := range g.command {
		if g.canPay(c.Spell.Cost) {
			return true
		}
	}
	return false
}

// anyCommanderCast reports whether sim cast a commander that orig still had in the command zone.
func (sim *game) anyCommanderCast(orig *game) bool { return len(sim.command) < len(orig.command) }

func (g *game) castLoop(commanderFirst bool) {
	for {
		if commanderFirst {
			if g.castCommander() {
				continue
			}
		}
		if g.castBest(g.isRamp, rampLess) {
			continue
		}
		if g.castCommander() {
			continue
		}
		if g.castBest(g.isDraw, mvMore) {
			continue
		}
		if g.castBest(func(*Profile) bool { return true }, mvMore) {
			continue
		}
		return
	}
}

func (g *game) castCommander() bool {
	for i, c := range g.command {
		if g.pay(c.Spell.Cost) {
			g.command = append(g.command[:i], g.command[i+1:]...)
			g.cmdrCast = true
			g.resolve(c)
			return true
		}
	}
	return false
}

func rampLess(a, b *Profile) bool {
	ga, gb := rampGain(a), rampGain(b)
	if ga != gb {
		return ga > gb
	}
	if mv(a) != mv(b) {
		return mv(a) < mv(b)
	}
	return a.Slot < b.Slot
}

func rampGain(p *Profile) int {
	if p.Source != nil {
		return len(p.Source.Produces) - p.Source.Cost
	}
	n := 0
	if p.OnCast != nil {
		for _, f := range p.OnCast.Fetch {
			if f.To != ToHand {
				n += f.Count
			}
		}
		n += p.OnCast.UntapLands + p.OnCast.Treasures
	}
	return n
}

func mvMore(a, b *Profile) bool {
	if mv(a) != mv(b) {
		return mv(a) > mv(b)
	}
	return a.Slot < b.Slot
}

// castBest casts the first payable card in hand matching want, in less order.
func (g *game) castBest(want func(*Profile) bool, less func(a, b *Profile) bool) bool {
	var cands []int
	for i, c := range g.hand {
		if c.Spell == nil || !want(c) {
			continue
		}
		cands = append(cands, i)
	}
	sort.SliceStable(cands, func(a, b int) bool { return less(g.hand[cands[a]], g.hand[cands[b]]) })
	for _, i := range cands {
		c := g.hand[i]
		if g.pay(c.Spell.Cost) {
			g.hand = append(g.hand[:i], g.hand[i+1:]...)
			g.resolve(c)
			return true
		}
	}
	return false
}

// resolve puts a cast card into play and applies its effects.
func (g *game) resolve(c *Profile) {
	g.castMV += c.Spell.Cost.MV()
	if c.Spell.Permanent {
		pm := &perm{p: c, fresh: true}
		g.bf = append(g.bf, pm)
		if s := g.source(c); s != nil && s.Sacrifice {
			// A one-use source is a Treasure: it waits until its mana is needed.
			for _, u := range s.Produces {
				g.pool = append(g.pool, unit{c: u, treasure: true})
			}
			g.removePerm(pm)
		} else if s != nil && !(s.Sick || s.EntersTapped) {
			if s.Cost > 0 {
				g.runFilter(pm)
			} else {
				pm.tappedA = true
				g.addMana(s.Produces)
			}
		}
	}
	if e := g.effect(c.OnCast); e != nil {
		g.apply(e)
	}
}

func (g *game) apply(e *Effect) {
	if len(e.Fetch) > 0 {
		for _, f := range e.Fetch {
			g.search(f)
		}
		g.shuffle()
	}
	if e.Draw > 0 {
		g.draw(e.Draw)
	}
	for i := 0; i < e.Treasures; i++ {
		g.pool = append(g.pool, unit{c: g.d.Identity, treasure: true})
	}
	if e.UntapLands > 0 {
		// Untap the lands that make the most mana; their mana goes back into the pool.
		var lands []*perm
		for _, pm := range g.bf {
			if pm.land != nil && pm.land.Cost == 0 && len(pm.land.Produces) > 0 {
				lands = append(lands, pm)
			}
		}
		sort.SliceStable(lands, func(a, b int) bool { return len(lands[a].land.Produces) > len(lands[b].land.Produces) })
		for i := 0; i < e.UntapLands && i < len(lands); i++ {
			lands[i].tapped = false
			lands[i].tappedA = true
			g.addMana(lands[i].land.Produces)
		}
	}
}

// colourScrew: a spell in hand (or a commander) costs no more than the unspent
// mana but cannot be paid for colour reasons.
func (g *game) colourScrew() bool {
	n := g.poolSize(true)
	check := func(c *Profile) bool {
		return c.Spell != nil && c.Spell.Cost.MV() <= n && !g.canPay(c.Spell.Cost)
	}
	for _, c := range g.hand {
		if check(c) {
			return true
		}
	}
	for _, c := range g.command {
		if check(c) {
			return true
		}
	}
	return false
}

// activations uses leftover non-treasure mana at the end of the turn.
func (g *game) activations() {
	for _, pm := range append([]*perm(nil), g.bf...) {
		a := g.activation(pm.p)
		if a == nil {
			continue
		}
		for g.poolSize(false) >= a.Cost {
			for i := 0; i < a.Cost; i++ {
				g.removeUnit(g.narrowest(false))
			}
			g.spent += a.Cost
			e := a.Effect
			g.apply(&e)
			if a.Sacrifice {
				g.removePerm(pm)
				break
			}
			if a.Cost == 0 {
				break
			}
		}
	}
}

// discard to seven: lands first while more than one is in hand, then the highest mana value.
func (g *game) discard() int {
	if g.noMaxHand() {
		return 0
	}
	lands := 0
	for len(g.hand) > 7 {
		var idx int
		if g.landsInHand() > 1 {
			idx = g.pickLand(func(a, b *Profile) bool { return landValue(a) < landValue(b) })
			lands++
		} else {
			idx = g.highestSpell()
			if idx < 0 {
				idx = len(g.hand) - 1
			}
		}
		g.hand = append(g.hand[:idx], g.hand[idx+1:]...)
	}
	return lands
}

// ---------------------------------------------------------------- cloning for look-ahead

func (g *game) clone() *game {
	pcg := *g.pcg
	c := *g
	c.pcg = &pcg
	c.r = rand.New(&pcg)
	c.library = append([]*Profile(nil), g.library...)
	c.hand = append([]*Profile(nil), g.hand...)
	c.command = append([]*Profile(nil), g.command...)
	c.pool = append([]unit(nil), g.pool...)
	c.bf = make([]*perm, len(g.bf))
	for i, pm := range g.bf {
		x := *pm
		c.bf[i] = &x
	}
	return &c
}
