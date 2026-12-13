package milestone

import (
	"fmt"
	"strconv"

	"go.yaml.in/yaml/v3"
)

// spec is a parsed `check:` or `also:` mapping. Kind is its first key and
// Value that key's node; the rest are modifiers.
type spec struct {
	Kind  string
	Value *yaml.Node

	ByTurn   int // 0: no limit
	FromTurn int
	While    string
	WhileNot string
	OppsLeft int // when: {opponents_left_at_most}; -1 when absent
	XAtLeast int // with: {x_at_least}; -1 when absent
	SacCost  int // with: {sacrificed_as_cost_at_least}; -1 when absent
	Cards    string
	Sources  *yaml.Node
	SplitBy  string
	Split    []string
	Count    int
	CountStr string // count: casts_per_game / per_cast
	On       string
	Rounds   int
	Per      string
}

func parseSpec(n *yaml.Node) (*spec, error) {
	if n == nil || n.Kind != yaml.MappingNode || len(n.Content) < 2 {
		return nil, fmt.Errorf("check must be a non-empty mapping")
	}
	s := &spec{Kind: n.Content[0].Value, Value: n.Content[1], OppsLeft: -1, XAtLeast: -1, SacCost: -1}
	for i := 2; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i].Value, n.Content[i+1]
		var err error
		switch k {
		case "by_turn":
			s.ByTurn, err = atoi(v)
		case "from_turn":
			s.FromTurn, err = atoi(v)
		case "while":
			s.While = v.Value
		case "while_not":
			s.WhileNot = v.Value
		case "when":
			for j := 0; j+1 < len(v.Content); j += 2 {
				switch v.Content[j].Value {
				case "opponents_left_at_most":
					s.OppsLeft, err = atoi(v.Content[j+1])
				default:
					err = fmt.Errorf("unknown when: %s", v.Content[j].Value)
				}
			}
		case "with":
			for j := 0; j+1 < len(v.Content); j += 2 {
				switch v.Content[j].Value {
				case "x_at_least":
					s.XAtLeast, err = atoi(v.Content[j+1])
				case "sacrificed_as_cost_at_least":
					s.SacCost, err = atoi(v.Content[j+1])
				default:
					err = fmt.Errorf("unknown with: %s", v.Content[j].Value)
				}
			}
		case "cards":
			s.Cards = v.Value
		case "sources":
			s.Sources = v
		case "split_by":
			s.SplitBy = v.Value
		case "split":
			err = v.Decode(&s.Split)
		case "count":
			if n, e := strconv.Atoi(v.Value); e == nil {
				s.Count = n
			} else {
				s.CountStr = v.Value
			}
		case "on":
			s.On = v.Value
		case "rounds":
			s.Rounds, err = atoi(v)
		case "per":
			s.Per = v.Value
		default:
			err = fmt.Errorf("unknown modifier %q", k)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", k, err)
		}
	}
	return s, nil
}

func atoi(n *yaml.Node) (int, error) { return strconv.Atoi(n.Value) }

// strings returns a scalar or sequence of scalars.
func strs(n *yaml.Node) []string {
	switch n.Kind {
	case yaml.ScalarNode:
		return []string{n.Value}
	case yaml.SequenceNode:
		var out []string
		for _, c := range n.Content {
			if c.Kind == yaml.ScalarNode {
				out = append(out, c.Value)
			}
		}
		return out
	}
	return nil
}
