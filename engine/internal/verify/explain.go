package verify

import (
	"slices"
	"strings"

	"example.org/bubbleengine/internal/selection/model"
)

// Explanation is a forecast with input provenance. It has no verification
// verdict and carries neither raw events nor new evidence.
type Explanation struct {
	Forecast Forecast          `json:"forecast"`
	Packages map[string]Reason `json:"packages"`
	Shared   []FileDelta       `json:"shared,omitempty"`
}

// Reason separates what BE actually found in the evidence window from a
// comparison with a caller-selected baseline. A delta alone proves no miss.
type Reason struct {
	Evidence        string       `json:"evidence"`
	Untracked       []string     `json:"untracked,omitempty"`
	PreviousInputs  string       `json:"previousInputs,omitempty"`
	PreviousKeyHeld bool         `json:"previousKeyHeld,omitempty"`
	Changes         []InputDelta `json:"changes,omitempty"`
}

// InputDelta locates changed active inputs along an actual import chain.
type InputDelta struct {
	Package string      `json:"package"`
	Via     []string    `json:"via"`
	Side    string      `json:"side"`
	Kind    string      `json:"kind"`
	Files   []FileDelta `json:"files,omitempty"`
}

// FileDelta contains digests only. A missing side means added or removed.
type FileDelta struct {
	Name   string `json:"name"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

// Explain consumes a freshly prepared plan just like Forecast. It does not
// reserve evidence. Compare the same active facts used by Analyze, including
// embedding, native sources, inactive build targets and test-only imports.
func (p *Plan) Explain(held map[string][]byte, before *Index) Explanation {
	f := p.Forecast(held)
	result := Explanation{Forecast: f, Packages: map[string]Reason{}}
	if before != nil {
		result.Shared = changedFiles(before.shared, p.idx.shared)
	}
	for _, id := range model.Keys(f.Units) {
		d := f.Units[id]
		var r Reason
		if pkg, dep := untracked(p.idx, id); pkg != "" {
			r.Untracked = append(importPath(p.idx, id, pkg), dep)
		}
		if before != nil {
			if u := before.Units[id]; u != nil {
				r.PreviousInputs = testKey(u, p.Env.ID, p.options.Mode)
			}
			if r.PreviousInputs != d.Inputs {
				r.Changes = inputChanges(*before, p.idx, id)
			}
		}
		r.Evidence, r.PreviousKeyHeld = explainProof(held[id], d, r.PreviousInputs, p.Env.ID)
		result.Packages[id] = r
	}
	return result
}

// The ordinary plan is the sole judge of proof validity. In particular,
// equality of keys never certifies events or overrides untracked effects.
func explainProof(raw []byte, d Decision, prior, environment string) (string, bool) {
	if len(raw) == 0 {
		return "absent", false
	}
	current, previous, foreign := storedKeys(raw, environment)
	if foreign {
		return "different environment", false
	}
	retained := prior != "" && (current == prior || previous == prior)
	switch {
	case d.Evidence != "":
		return "reused", retained
	case current == "":
		return "unreadable record", false
	case current != d.Inputs && previous != d.Inputs:
		return "different inputs", retained
	case d.Reason == "different inputs or invalid events":
		return "invalid or incomplete events", retained
	default:
		return "not replayed", retained
	}
}

// Only the first hop may use a test import. Both import lists are sorted.
func importPath(idx Index, id, target string) []string {
	queue := []string{id}
	prev := map[string]string{id: ""}
	for len(queue) > 0 {
		head := queue[0]
		queue = queue[1:]
		if head == target {
			var route []string
			for name := head; name != ""; name = prev[name] {
				route = append(route, name)
			}
			slices.Reverse(route)
			return route
		}
		u := idx.Units[head]
		imports := idx.Dependencies[head].Imports
		if u != nil {
			imports = u.Imports
			if head == id {
				imports = slices.Concat(imports, u.TestImports)
			}
		}
		for _, dep := range imports {
			if _, seen := prev[dep]; !seen && (idx.Units[dep] != nil || idx.Dependencies[dep].Module != "") {
				prev[dep] = head
				queue = append(queue, dep)
			}
		}
	}
	return nil
}

func inputChanges(old, next Index, id string) []InputDelta {
	a, b := old.Units[id], next.Units[id]
	if a == nil {
		return []InputDelta{{Package: id, Via: []string{id}, Side: "candidate", Kind: "new package"}}
	}
	var changes []InputDelta
	if a.Owner != b.Owner || a.Version != b.Version {
		changes = append(changes, InputDelta{Package: id, Via: []string{id}, Side: "candidate", Kind: "selected position or version"})
	}
	if files := changedFiles(a.tests, b.tests); len(files) != 0 {
		changes = append(changes, InputDelta{Package: id, Via: []string{id}, Side: "candidate", Kind: "tests", Files: files})
	}
	present := map[string]bool{}
	for _, name := range a.Closure {
		present[name] = true
	}
	for _, name := range b.Closure {
		u := next.Units[name]
		if !present[name] {
			changes = append(changes, InputDelta{Package: name, Via: importPath(next, id, name), Side: "candidate", Kind: "added dependency"})
		} else if files := changedFiles(old.Units[name].live, u.live); len(files) != 0 {
			changes = append(changes, InputDelta{Package: name, Via: importPath(next, id, name), Side: "candidate", Kind: "production", Files: files})
		}
		delete(present, name)
	}
	for _, name := range model.Keys(present) {
		changes = append(changes, InputDelta{Package: name, Via: importPath(old, id, name), Side: "baseline", Kind: "removed dependency"})
	}
	for _, name := range b.External {
		if !slices.Contains(a.External, name) || next.Dependencies[name].Inputs != old.Dependencies[name].Inputs {
			changes = append(changes, InputDelta{Package: name, Via: importPath(next, id, name), Side: "candidate", Kind: "fixed dependency"})
		}
	}
	for _, name := range a.External {
		if !slices.Contains(b.External, name) {
			changes = append(changes, InputDelta{Package: name, Via: importPath(old, id, name), Side: "baseline", Kind: "removed fixed dependency"})
		}
	}
	if len(changes) == 0 && slices.Equal(old.shared, next.shared) {
		changes = append(changes, InputDelta{Package: id, Via: []string{id}, Side: "candidate", Kind: "binding context"})
	}
	return changes
}

// Analyze encodes each fact as name, a space and a digest. Names may contain
// spaces. An embedded Go input may appear in the ordinary list as well.
func changedFiles(a, b []string) []FileDelta {
	if slices.Equal(a, b) {
		return nil
	}
	all := map[string]FileDelta{}
	for side, list := range [][]string{a, b} {
		for _, s := range list {
			i := strings.LastIndexByte(s, ' ')
			d := all[s[:i]]
			d.Name = s[:i]
			if side == 0 {
				d.Before = s[i+1:]
			} else {
				d.After = s[i+1:]
			}
			all[d.Name] = d
		}
	}
	var out []FileDelta
	for _, name := range model.Keys(all) {
		if f := all[name]; f.Before != f.After {
			out = append(out, f)
		}
	}
	return out
}

// A single proof predates the two-entry evidence window. A malformed
// record has no usable key.
func singleKey(raw []byte) string {
	var value proof
	if model.Decode(raw, &value) != nil {
		return ""
	}
	return value.Key
}
