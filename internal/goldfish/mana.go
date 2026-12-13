// Package goldfish plays solo, opponent-free games of a Commander deck for
// mana-base, ramp and draw questions. Contracts: docs/goldfish-overrides.md
// (input) and docs/goldfish-json.md (output, play rules).
package goldfish

import (
	"fmt"
	"math/bits"
	"strconv"
	"strings"
)

// Colours is a set of mana colours (W U B R G and colourless C).
type Colours uint8

const (
	W Colours = 1 << iota
	U
	B
	R
	G
	C
)

// anyIdentity marks a {*} unit before it is resolved against a deck's colour identity.
const anyIdentity Colours = 1 << 7

var colourLetters = []struct {
	c Colours
	s string
}{{W, "W"}, {U, "U"}, {B, "B"}, {R, "R"}, {G, "G"}, {C, "C"}}

func colourOf(s string) (Colours, bool) {
	for _, cl := range colourLetters {
		if cl.s == s {
			return cl.c, true
		}
	}
	return 0, false
}

// IdentityColours turns deck.json colour-identity letters into a set (C when empty).
func IdentityColours(letters []string) Colours {
	var out Colours
	for _, l := range letters {
		if c, ok := colourOf(l); ok {
			out |= c
		}
	}
	if out == 0 {
		out = C
	}
	return out
}

func (c Colours) String() string {
	if c == anyIdentity {
		return "*"
	}
	var parts []string
	for _, cl := range colourLetters {
		if c&cl.c != 0 {
			parts = append(parts, cl.s)
		}
	}
	return strings.Join(parts, "/")
}

func (c Colours) count() int { return bits.OnesCount8(uint8(c &^ anyIdentity)) }

// Mana is what one activation makes: one unit per mana, each unit a choice of colours.
type Mana []Colours

func (m Mana) String() string {
	var b strings.Builder
	for _, u := range m {
		b.WriteString("{" + u.String() + "}")
	}
	return b.String()
}

// resolve replaces {*} units with the deck's identity.
func (m Mana) resolve(identity Colours) Mana {
	out := make(Mana, len(m))
	for i, u := range m {
		if u&anyIdentity != 0 {
			u = (u &^ anyIdentity) | identity
		}
		out[i] = u
	}
	return out
}

// union merges several Mana values into a single one-unit choice.
func union(ms []Mana) Mana {
	var u Colours
	for _, m := range ms {
		for _, x := range m {
			u |= x
		}
	}
	return Mana{u}
}

// ParseMana reads a production string such as "{C}{C}", "{W}{U}", "{C/W/U}" or "{*}".
func ParseMana(s string) (Mana, error) {
	syms, err := symbols(s)
	if err != nil {
		return nil, err
	}
	if len(syms) == 0 {
		return nil, fmt.Errorf("mana %q: no symbols", s)
	}
	out := make(Mana, 0, len(syms))
	for _, sym := range syms {
		var u Colours
		for _, part := range strings.Split(sym, "/") {
			if part == "*" {
				u |= anyIdentity
				continue
			}
			c, ok := colourOf(part)
			if !ok {
				return nil, fmt.Errorf("mana %q: unknown symbol {%s}", s, sym)
			}
			u |= c
		}
		out = append(out, u)
	}
	return out, nil
}

func symbols(s string) ([]string, error) {
	var out []string
	s = strings.TrimSpace(s)
	for len(s) > 0 {
		if s[0] != '{' {
			return nil, fmt.Errorf("mana %q: expected {", s)
		}
		end := strings.IndexByte(s, '}')
		if end < 0 {
			return nil, fmt.Errorf("mana %q: unclosed {", s)
		}
		out = append(out, s[1:end])
		s = strings.TrimSpace(s[end+1:])
	}
	return out, nil
}

// Cost is a mana cost: generic mana plus coloured pips, each pip a set of colours that pays it.
type Cost struct {
	Generic int
	Pips    []Colours
}

// MV is the mana actually paid (X = 0, Phyrexian pips paid with life).
func (c Cost) MV() int { return c.Generic + len(c.Pips) }

func (c Cost) String() string {
	var b strings.Builder
	if c.Generic > 0 || len(c.Pips) == 0 {
		b.WriteString("{" + strconv.Itoa(c.Generic) + "}")
	}
	for _, p := range c.Pips {
		b.WriteString("{" + p.String() + "}")
	}
	return b.String()
}

// ParseCost reads a Scryfall mana_cost. X is 0; hybrid pips accept either colour; a
// two-or-colour pip ({2/W}) is the coloured half; Phyrexian pips are paid with life
// (free); {S} is generic. A split or adventure cost ("{1}{U} // {2}{U}") uses the first half.
func ParseCost(s string) (Cost, error) {
	if i := strings.Index(s, "//"); i >= 0 {
		s = s[:i]
	}
	syms, err := symbols(s)
	if err != nil {
		return Cost{}, err
	}
	var c Cost
	for _, sym := range syms {
		if n, err := strconv.Atoi(sym); err == nil {
			c.Generic += n
			continue
		}
		switch sym {
		case "X", "Y", "Z":
			continue
		case "S":
			c.Generic++
			continue
		}
		parts := strings.Split(sym, "/")
		phyrexian := false
		var u Colours
		for _, p := range parts {
			if p == "P" {
				phyrexian = true
				continue
			}
			if _, err := strconv.Atoi(p); err == nil {
				continue // {2/W}: pay the coloured half
			}
			col, ok := colourOf(p)
			if !ok {
				return Cost{}, fmt.Errorf("cost %q: unknown symbol {%s}", s, sym)
			}
			u |= col
		}
		if phyrexian {
			continue
		}
		if u == 0 {
			return Cost{}, fmt.Errorf("cost %q: empty symbol {%s}", s, sym)
		}
		c.Pips = append(c.Pips, u)
	}
	return c, nil
}
