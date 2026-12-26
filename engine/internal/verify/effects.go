package verify

import (
	"fmt"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

// Needs is a conservative reachability explanation. An ordinary Go import
// may only refer to a type. No declaration or observation permits test reuse.
type Effect struct {
	Reason    string        `json:"reason,omitempty"`
	TestNeeds []Requirement `json:"testNeeds,omitempty"`
	Declared  string        `json:"declared"`
	Static    string        `json:"static"`
	Enforced  string        `json:"enforced"`
	Observed  string        `json:"observed"`
	Needs     []Requirement `json:"needs"`
}
type Requirement struct {
	Reason string   `json:"reason,omitempty"`
	Kind   string   `json:"kind"`
	Read   string   `json:"read,omitempty"`
	Via    []string `json:"via"`
}

func (idx *Index) effects(v emit.View) error {
	if v.Root == nil {
		return nil
	}
	idx.Effects = map[string]Effect{}
	nodes := map[string]*graph.Position{}
	edges := map[string][]string{}
	guarded := map[string]string{}
	err := v.Walk(func(p *graph.Position) error {
		nodes[p.Path] = p
		for _, id := range model.Keys(p.Routes) {
			to := p.Routes[id].At.Path
			edges[p.Path] = append(edges[p.Path], to)
			if p.Go == "" {
				for _, h := range p.Hooks {
					if h.Timing == "run" && strings.HasSuffix(h.Target, "."+id) {
						guarded[p.Path] = id
						for other, route := range p.Routes {
							if other != id && route.At.Path == to && route.Port.ID == p.Routes[id].Port.ID {
								return fmt.Errorf("%s.%s could bypass %s", p.Path, other, id)
							}
						}
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, id := range model.Keys(idx.Units) {
		from := idx.Units[id]
		for _, pkg := range from.Imports {
			to := idx.Units[pkg]
			if to == nil {
				continue
			}
			for _, owner := range model.Keys(guarded) {
				if owner != "." && strings.HasPrefix(to.Owner, owner+"/") && from.Owner != owner && !strings.HasPrefix(from.Owner, owner+"/") {
					return fmt.Errorf("%s: direct import of %s could bypass %s.%s", from.Owner, to.Owner, owner, guarded[owner])
				}
			}
			edges[from.Owner] = append(edges[from.Owner], to.Owner)
		}
	}
	// Follow production dependencies only after all local conclusions are
	// available. Each effect has one deterministic shortest path per source.
	local := map[string]Requirement{}
	for _, at := range model.Keys(nodes) {
		p := nodes[at]
		effect := Effect{Declared: p.Effect, Static: "unverified Go", Enforced: "none", Observed: "unknown"}
		want := Requirement{Kind: p.Effect, Read: p.Read}
		root, _, _ := strings.Cut(at, "/")
		switch {
		case strings.HasPrefix(root, "@") && v.Checkers[root[1:]] != nil:
			effect.Static = "restricted verifier"
			effect.Enforced = "no file grant"
			if p.Read != "" {
				effect.Enforced = "ReadRule: " + p.Read
				if effect.Declared == "" {
					effect.Declared = "read"
				}
				if want.Kind != "unknown" {
					want.Kind = "read"
				}
			} else if want.Kind == "" && p.Go != "" {
				want.Kind = "pure"
			}
		case p.Go == "":
			effect.Static = "composition"
		case p.Effect == "report":
			effect.Static = "closed report/1 writer"
			effect.Enforced = "one new .txt file in the caller-authorized directory"
		default:
			kind, why := emit.LocalEffect(v, p)
			want.Kind = kind
			effect.Reason = why
			switch kind {
			case "pure":
				effect.Static = "pure leaf"
			case "read":
				effect.Static = "literal read"
				want.Read = why
			}
		}
		local[at] = want
		idx.Effects[at] = effect
	}
	for _, at := range model.Keys(nodes) {
		effect := idx.Effects[at]
		paths := map[string][]string{at: {at}}
		queue := []string{at}
		for i := 0; i < len(queue); i++ {
			name := queue[i]
			need := local[name]
			if need.Kind != "" {
				need.Via = paths[name]
				effect.Needs = append(effect.Needs, need)
			}
			for _, next := range edges[name] {
				if _, ok := paths[next]; !ok {
					paths[next] = append(slices.Clone(paths[name]), next)
					queue = append(queue, next)
				}
			}
		}
		idx.Effects[at] = effect
	}
	// Only tests in this package run here. A test import pulls in production
	// code, never another package's tests. Keep shared sources in both scopes.
	for _, id := range model.Keys(idx.Units) {
		u := idx.Units[id]
		if len(u.TestFiles) == 0 {
			continue
		}
		e := idx.Effects[u.Owner]
		for _, name := range u.TestFiles {
			kind, why := emit.TestEffect(v, nodes[u.Owner], v.Files[name])
			need := Requirement{Kind: kind, Via: []string{u.Owner, name}, Reason: why}
			if kind == "read" {
				need.Read = why
			}
			e.TestNeeds = append(e.TestNeeds, need)
		}
		e.TestNeeds = append(e.TestNeeds, e.Needs...)
		for _, pkg := range u.TestImports {
			if dep := idx.Units[pkg]; dep != nil && dep.Owner != u.Owner {
				for _, n := range idx.Effects[dep.Owner].Needs {
					n.Via = append([]string{u.Owner}, n.Via...)
					e.TestNeeds = append(e.TestNeeds, n)
				}
			}
		}
		idx.Effects[u.Owner] = e
	}
	idx.ToolNeeds = []Requirement{
		{Kind: "read", Via: []string{"verify", "fixed module and local SDK"}},
		{Kind: "execute", Via: []string{"verify", "go build / go test"}, Reason: "GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0"},
		{Kind: "write", Via: []string{"verify", "temporary be-test-* tree and Go caches"}, Reason: "when build or tests run"},
	}
	return nil
}
