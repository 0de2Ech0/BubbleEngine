package emit

import (
	"strconv"
	"strings"

	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

// Each claim keeps its own identity even when two owners explicitly request
// one observation of the same operation on the same occurrence.
type Claim struct {
	Owner   string        `json:"owner"`
	Version string        `json:"version"`
	Target  string        `json:"position"`
	Binding model.Binding `json:"binding"`
	Scope   string        `json:"scope"`
	Test    string        `json:"test"`
}

func groupTests(p *graph.Position) [][]graph.Hook {
	grouped := map[string]int{}
	var groups [][]graph.Hook
	for _, h := range p.Hooks {
		if h.Timing != "test" {
			continue
		}
		if h.Share {
			key := h.Binding
			key.ID = ""
			key.Group = ""
			_, key.Target, _ = strings.Cut(h.Target, ".")
			id := string(model.Encode(key))
			if i, ok := grouped[id]; ok {
				groups[i] = append(groups[i], h)
				continue
			}
			grouped[id] = len(groups)
		}
		groups = append(groups, []graph.Hook{h})
	}
	return groups
}

func (v *View) attribute(group []graph.Hook, p *graph.Position, pkg, port string) (string, string) {
	scope := "Internal"
	var labels []string
	for _, h := range group {
		if h.Owner != p {
			scope = "External"
		}
		labels = append(labels, h.Label(p, port))
	}
	if scope == "External" {
		for _, h := range group {
			if h.Owner == p {
				scope = "Shared"
				break
			}
		}
	}
	base := "TestBE" + scope + "_" + group[0].ID
	name := base
	// Keep existing test IDs stable for the usual single owner.
	used := map[string]bool{}
	for _, claim := range v.Claims {
		used[claim.Test] = true
	}
	for i := 2; used[pkg+"::"+name]; i++ {
		name = base + "_" + strconv.Itoa(i)
	}
	for _, h := range group {
		role := "internal"
		if h.Owner != p {
			role = "external"
		}
		v.Claims = append(v.Claims, Claim{h.Owner.Path, h.Owner.Ref, p.Path, h.Binding, role, pkg + "::" + name})
	}
	return name, strings.Join(labels, " and ")
}
