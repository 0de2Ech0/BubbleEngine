package verify

import (
	"strconv"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/gosyntax"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/selection/model"
)

// Facts is a deterministic read-only projection. It does not inspect drafts,
// test outcomes, evidence or identities. Test imports do not become runtime
// dependencies of the packages that call a tested implementation.
func Facts(v emit.View, idx Index) []model.Fact {
	var rows []model.Fact
	_ = v.Root.Walk(func(p *graph.Position) error {
		implementation := "composition"
		if p.Go != "" {
			implementation = "go"
		}
		rows = append(rows, model.Fact{"kind": "position", "at": p.Path, "asset": p.ID, "ref": p.Ref, "implementation": implementation, "declared": p.Effect})
		for _, port := range p.Interface() {
			rows = append(rows, model.Fact{"kind": "port", "at": p.Path, "asset": p.ID, "ref": p.Ref, "port": port.ID,
				"direction": port.Dir, "signature": gosyntax.Key(port), "declared": p.Effect})
			if to := p.Routes[port.ID]; to.At != nil {
				rows = append(rows, model.Fact{"kind": "wire", "at": p.Path, "port": port.ID, "to": to.At.Path, "provider": to.Port.ID})
			}
		}
		for _, h := range p.Hooks {
			target, _ := h.Owner.Offer(h.Target)
			rows = append(rows, model.Fact{"kind": "binding", "at": p.Path, "port": target.Port.ID, "owner": h.Owner.Path, "source": h.Owner.Ref,
				"id": h.ID, "timing": h.Timing, "phase": h.Phase, "check": h.Check, "probe": h.Probe, "input": strconv.Itoa(h.Input),
				"want": strconv.Itoa(h.Want), "share": strconv.FormatBool(h.Share), "read": h.Read, "group": h.Group})
		}
		for _, need := range idx.Effects[p.Path].Needs {
			origin := need.Via[len(need.Via)-1]
			rows = append(rows, model.Fact{"kind": "effect", "at": p.Path, "need": need.Kind, "read": need.Read, "source": origin, "static": idx.Effects[origin].Static})
		}
		return nil
	})
	for _, pkg := range model.Keys(idx.Units) {
		u := idx.Units[pkg]
		for _, mode := range []string{"production", "test"} {
			seen := map[string]bool{}
			var add func(string)
			add = func(path string) {
				if seen[path] {
					return
				}
				seen[path] = true
				edges := idx.Dependencies[path].Imports
				if dep := idx.Units[path]; dep != nil {
					edges = dep.Imports
				}
				for _, child := range edges {
					add(child)
				}
			}
			roots := u.Imports
			if mode == "test" {
				roots = u.TestImports
			}
			for _, path := range roots {
				add(path)
			}
			for _, path := range model.Keys(seen) {
				rows = append(rows, model.Fact{"kind": "dependency", "at": u.Owner, "mode": mode, "path": path})
			}
		}
	}
	return rows
}

func Audit(v emit.View, idx Index, scope []string) []policy.Finding {
	var duties []policy.Duty
	for _, d := range v.Duties {
		for _, at := range scope {
			if policy.Within(at, d.Owner) {
				duties = append(duties, d)
				break
			}
		}
	}
	if len(duties) == 0 {
		return nil
	}
	rows := Facts(v, idx)
	for _, d := range duties {
		if d.For["kind"] == "surface" || d.Require["kind"] == "surface" || d.Forbid["kind"] == "surface" {
			rows = append(rows, Public(v, idx).Facts()...)
			break
		}
	}
	return policy.Judge(duties, rows)
}
