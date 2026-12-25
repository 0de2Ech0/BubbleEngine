package analysis

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
	"strings"
)

// Facts already resolve relative wires and hooks in compositions. Joining on
// a version alone would make a rule for one child look like a rule for all.
type declaration struct {
	ID, Target, Group, Timing, Check, Phase string
	With                                    map[string]string
}
type claim struct {
	Owner, Version, Position, Test string
	Binding                        declaration
}

// Guide describes each matching site and the evidence available for the selected view.
type Guide struct {
	Query          string   `json:"query"`
	Root           string   `json:"root"`
	Stage          string   `json:"stage"`
	ProposalSHA256 string   `json:"proposalSHA256,omitempty"`
	Ambiguous      bool     `json:"ambiguous"`
	Sites          []site   `json:"sites"`
	Evidence       evidence `json:"evidence"`
}
type site struct {
	Owner        string        `json:"slot"`
	Ref          string        `json:"ref"`
	Port         string        `json:"port,omitempty"`
	Direction    string        `json:"direction,omitempty"`
	Signature    string        `json:"signature,omitempty"`
	SameVersion  []string      `json:"sameVersion"`
	Wires        []string      `json:"declaredUsers"`
	Providers    []string      `json:"wiredTo"`
	Imports      []string      `json:"importers"`
	TestImports  []string      `json:"testImporters"`
	Unconfigured []string      `json:"unconfigured,omitempty"`
	Runtime      string        `json:"runtimeCalls"`
	Sources      []string      `json:"sourceFiles"`
	Generated    []string      `json:"generatedFiles"`
	Rules        []rule        `json:"architecture"`
	Bindings     []requirement `json:"bindings"`
}
type rule struct {
	Owner   string `json:"owner"`
	Ref     string `json:"ownerRef"`
	ID      string `json:"id"`
	Part    string `json:"part,omitempty"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Missing string `json:"missing,omitempty"`
	Check   string `json:"check,omitempty"`
}
type requirement struct {
	Owner  string            `json:"owner"`
	Ref    string            `json:"ownerRef"`
	ID     string            `json:"id"`
	Target string            `json:"target"`
	When   string            `json:"timing"`
	Phase  string            `json:"phase,omitempty"`
	Group  string            `json:"group,omitempty"`
	Check  string            `json:"check"`
	Input  string            `json:"input,omitempty"`
	Want   string            `json:"want,omitempty"`
	Probe  string            `json:"probe,omitempty"`
	With   map[string]string `json:"with,omitempty"`
	Test   string            `json:"test,omitempty"`
}

// CheckProposal matches the original bytes against both preview and receipt when available.
func (g *Guide) CheckProposal(raw []byte, v View, a *Receipt) error {
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	if v.ProposalSHA256 != "" && hash != v.ProposalSHA256 {
		return fmt.Errorf("proposal bytes do not match the preview")
	}
	// Two edits can yield the same root. Check both supplied sources.
	if v.ProposalSHA256 == "" || a != nil && len(a.proposal) != 0 {
		if a == nil || !sameDocument(raw, a.proposal) {
			return fmt.Errorf("proposal does not match the receipt")
		}
	} else if a != nil && a.refused {
		return fmt.Errorf("refusal does not identify this proposal")
	}
	g.ProposalSHA256 = hash
	return nil
}

// A confirmed receipt contains a re-encoded proposal. Keep integer values
// exact and compare its complete JSON content, independent of whitespace.
func sameDocument(a, b []byte) bool {
	canonical := func(raw []byte) string {
		if !json.Valid(raw) {
			return ""
		}
		var obj map[string]any
		d := json.NewDecoder(strings.NewReader(string(raw)))
		d.UseNumber()
		if d.Decode(&obj) != nil || len(obj) == 0 {
			return ""
		}
		normalizeProposal(obj)
		packed, err := json.Marshal(obj)
		if err != nil {
			return ""
		}
		return string(packed)
	}
	x := canonical(a)
	return x != "" && x == canonical(b)
}

// The v1 receipt re-encodes BE's typed edits. Match only known omitted
// defaults. In particular, empty file data and unknown fields must survive.
func normalizeProposal(doc map[string]any) {
	if doc["version"] != json.Number("1") {
		return
	}
	omit := func(o map[string]any, key string, zero any) {
		if o[key] == nil || zero != nil && o[key] == zero {
			delete(o, key)
		}
	}
	edits, _ := doc["edits"].([]any)
	for _, raw := range edits {
		e, _ := raw.(map[string]any)
		omit(e, "select", "")
		omit(e, "replace", false)
		omit(e, "file", nil)
		file, _ := e["file"].(map[string]any)
		omit(file, "delete", false)
		omit(file, "data", nil)
		for _, kind := range []string{"slot", "binding", "link"} {
			omit(e, kind, nil)
			delta, _ := e[kind].(map[string]any)
			for _, side := range []string{"before", "after"} {
				omit(delta, side, nil)
				b, _ := delta[side].(map[string]any)
				switch kind {
				case "slot":
					omit(b, "dir", "")
					omit(b, "open", false)
				case "binding":
					omit(b, "input", json.Number("0"))
					omit(b, "want", json.Number("0"))
					omit(b, "share", false)
					for _, k := range []string{"phase", "group", "read", "probe"} {
						omit(b, k, "")
					}
					if m, ok := b["with"].(map[string]any); b["with"] == nil || ok && len(m) == 0 {
						delete(b, "with")
					}
				}
			}
		}
	}
}

func endpoint(slot, port string) string {
	if port == "" {
		return slot
	}
	if slot == "." {
		slot = "self"
	}
	return slot + "." + port
}

// Locate resolves an endpoint, slot or file, preserving all ambiguous candidates.
func Locate(v View, r Report, query string) (*Guide, error) {
	g := &Guide{Query: query, Root: v.Root, Stage: "reference", ProposalSHA256: v.ProposalSHA256}
	if v.ProposalSHA256 != "" {
		g.Stage = "preview"
	} else if v.selected {
		g.Stage = "selected"
	}
	refs := map[string]string{}
	for _, p := range v.Positions {
		refs[p.Slot] = p.Ref
	}
	name := strings.TrimPrefix(strings.ReplaceAll(query, `\`, "/"), "./")
	if !fs.ValidPath(name) || strings.Contains(name, ":") {
		return nil, fmt.Errorf("expected a position, endpoint or relative file")
	}
	owner := v.Files[name].Owner
	for _, p := range v.Positions {
		all := name == p.Slot || owner == p.Slot
		ports := v.Assets[p.Ref].Ports
		if all && len(ports) == 0 {
			g.Sites = append(g.Sites, site{Owner: p.Slot, Ref: p.Ref})
		}
		for _, data := range ports {
			var port struct{ ID, Dir, Sig string }
			if json.Unmarshal(data, &port) != nil || port.ID == "" {
				return nil, fmt.Errorf("invalid port declaration at %s", p.Slot)
			}
			if all || name == endpoint(p.Slot, port.ID) {
				g.Sites = append(g.Sites, site{Owner: p.Slot, Ref: p.Ref, Port: port.ID, Direction: port.Dir, Signature: port.Sig})
			}
		}
	}
	if len(g.Sites) == 0 {
		return nil, fmt.Errorf("no matching slot, port or file %q", query)
	}
	for i := range g.Sites {
		if err := g.Sites[i].describe(v, refs); err != nil {
			return nil, err
		}
	}
	g.Ambiguous = len(g.Sites) > 1
	g.Evidence = assess(v, r)
	for i := range g.Sites {
		s := &g.Sites[i]
		for _, pkg := range g.Evidence.Unconfigured {
			if v.Graph.Packages[pkg].Owner == s.Owner {
				s.Unconfigured = append(s.Unconfigured, pkg)
			}
		}
	}
	return g, nil
}

func (s *site) describe(v view, refs map[string]string) error {
	s.Runtime = "unknown"
	for slot, ref := range refs {
		if slot != s.Owner && ref == s.Ref {
			s.SameVersion = append(s.SameVersion, slot)
		}
	}
	for name, f := range v.Files {
		if f.Owner != s.Owner {
			continue
		}
		if f.Generated {
			s.Generated = append(s.Generated, name)
		} else {
			s.Sources = append(s.Sources, name)
		}
	}
	// Direct imports are package-level observations. The dependency facts
	// include transitive paths and cannot identify a caller of a function.
	for _, u := range v.Graph.Packages {
		if u.Owner == s.Owner {
			continue
		}
		imports := func(list []string) bool {
			return slices.ContainsFunc(list, func(key string) bool { return v.Graph.Packages[key].Owner == s.Owner })
		}
		if imports(u.Imports) {
			s.Imports = append(s.Imports, u.Owner)
		}
		if imports(u.TestImports) {
			s.TestImports = append(s.TestImports, u.Owner)
		}
	}
	for _, d := range v.Architecture {
		if d.At == s.Owner && (d.Port == s.Port || d.Port == "") {
			x := rule{Owner: d.Owner, Ref: refs[d.Owner], ID: d.Rule, Part: Display(d.Part), Status: d.Status, Reason: Display(d.Reason), Check: d.Version}
			// Classify the fact before redacting any private diagnostic text.
			if raw, ok := strings.CutPrefix(d.Reason, "missing "); ok && d.Status == "reject" {
				var fact struct{ Kind, Timing string }
				if json.Unmarshal([]byte(raw), &fact) == nil && fact.Kind == "binding" {
					x.Missing = "binding"
					if fact.Timing == "test" {
						x.Missing = "test"
					}
				}
			}
			s.Rules = append(s.Rules, x)
		}
	}
	for _, f := range v.Facts {
		at := f["at"] == s.Owner && f["port"] == s.Port
		switch f["kind"] {
		case "wire":
			if f["to"] == s.Owner && f["provider"] == s.Port {
				s.Wires = append(s.Wires, endpoint(f["at"], f["port"]))
			}
			if at {
				s.Providers = append(s.Providers, endpoint(f["to"], f["provider"]))
			}
		case "binding":
			if at {
				b, err := bindingAt(v, refs, f)
				if err != nil {
					return err
				}
				s.Bindings = append(s.Bindings, b)
			}
		}
	}
	for _, list := range []*[]string{&s.SameVersion, &s.Sources, &s.Generated, &s.Wires, &s.Providers, &s.Imports, &s.TestImports} {
		slices.Sort(*list)
		*list = slices.Compact(*list)
	}
	return nil
}

// Resolve the declared target at its owner, then the test at the exact
// physical position. Several declarations can intentionally share one test.
func bindingAt(v view, refs map[string]string, f map[string]string) (requirement, error) {
	owner := f["owner"]
	b := requirement{Owner: owner, Ref: refs[owner], ID: f["id"], When: f["timing"], Phase: f["phase"], Group: f["group"], Check: f["check"], Probe: f["probe"]}
	if b.When == "test" {
		b.Input, b.Want = f["input"], f["want"]
	} else if b.When == "run" && (b.Check == "minimum/1" || b.Check == "default/1") {
		b.Want = f["want"]
	}
	if b.Ref == "" || b.Ref != f["source"] {
		return b, fmt.Errorf("incorrect binding owner at %s/%s", owner, b.ID)
	}
	for _, raw := range v.Assets[b.Ref].Bindings {
		var d declaration
		if json.Unmarshal(raw, &d) != nil {
			return b, fmt.Errorf("invalid binding at %s", owner)
		}
		if d.ID != b.ID {
			continue
		}
		if b.Target != "" || d.Group != b.Group || d.Timing != b.When || d.Check != b.Check || d.Phase != b.Phase {
			return b, fmt.Errorf("conflicting binding %s/%s", owner, b.ID)
		}
		b.Target = d.Target
		if len(d.With) > 0 {
			b.With = map[string]string{}
			for key, value := range d.With {
				b.With[key] = Display(value)
			}
		}
	}
	if b.Target == "" {
		return b, fmt.Errorf("missing declared target %s/%s", owner, b.ID)
	}
	for _, c := range v.Claims {
		if c.Owner == owner && c.Version == b.Ref && c.Position == f["at"] && c.Binding.ID == b.ID {
			b.Test = c.Test
		}
	}
	return b, nil
}
