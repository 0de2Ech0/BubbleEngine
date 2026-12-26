package review

import (
	"fmt"
	"slices"
	"strings"
)

// Site preserves occurrence identity. A sibling's caller, runtime policies,
// source projection or proof cache can differ even for the very same ref.
type Site struct {
	Slot          string   `json:"slot"`
	Ref           string   `json:"ref"`
	Role          string   `json:"role"`
	Previous      string   `json:"previous,omitempty"`
	SameVersion   []string `json:"sameVersion,omitempty"`
	OtherVersions []string `json:"otherVersions,omitempty"`
	Callers       []string `json:"callers"`
	Providers     []string `json:"providers"`
	TestCallers   []string `json:"testCallers,omitempty"`
	Wires         []string `json:"wires,omitempty"`
	Declared      string   `json:"declared,omitempty"`
	Static        string   `json:"static,omitempty"`
	UnknownVia    []string `json:"unknownVia,omitempty"`
	Reason        string   `json:"reason,omitempty"`
}

// Effects counts production positions with actual static needs. It does not
// measure operations performed at runtime or infer proof reuse from purity.
type Effects struct {
	Assessed int `json:"assessed"`
	Unknown  int `json:"unknown"`
}

func unique(xs []string) []string { slices.Sort(xs); return slices.Compact(xs) }

type edges map[string][]string

func (r *Report) structure(v View, limit int) {
	net := r.connections(v)
	before := map[string]string{}
	if v.Previous != nil {
		r.Previous = v.Previous.Root
		for _, p := range v.Previous.Positions {
			before[p.Slot] = p.Ref
		}
	}
	family := map[string][]position{}
	for _, p := range v.Positions {
		id := v.Assets[p.Ref].ID
		family[id] = append(family[id], p)
	}
	for _, p := range v.Positions {
		at := p.Slot
		if !under(r.At, at) {
			continue
		}
		s := Site{Slot: at, Ref: p.Ref, Role: p.Role, Previous: before[at], Callers: unique(net.incoming[at]), Providers: unique(net.outgoing[at]), TestCallers: unique(net.test[at]), Wires: unique(net.wires[at])}
		for _, other := range family[v.Assets[p.Ref].ID] {
			if other.Slot == at {
				continue
			}
			if other.Ref == p.Ref {
				s.SameVersion = append(s.SameVersion, other.Slot)
			} else {
				s.OtherVersions = append(s.OtherVersions, other.Slot)
			}
		}
		slices.Sort(s.SameVersion)
		slices.Sort(s.OtherVersions)
		if len(s.Callers) >= limit || len(s.Providers) >= limit {
			r.add("architecture", "high-fan", at, at, fmt.Sprintf("%d callers, %d providers across local imports and wires. Review responsibilities and integration tests.", len(s.Callers), len(s.Providers)))
		}
		r.effects(&s, v.Graph.Effects[at])
		r.Positions = append(r.Positions, s)
	}
	slices.SortFunc(r.Positions, func(a, b Site) int { return strings.Compare(a.Slot, b.Slot) })
}

func (r *Report) effects(s *Site, e effect) {
	s.Declared, s.Static, s.Reason = e.Declared, e.Static, e.Reason
	if len(e.Needs) == 0 {
		return
	}
	r.Effects.Assessed++
	pure, unknown := true, false
	for _, n := range e.Needs {
		if n.Kind != "pure" {
			pure = false
		}
		if n.Kind == "unknown" && (!unknown || len(n.Via) < len(s.UnknownVia)) {
			unknown, s.UnknownVia = true, n.Via
		}
	}
	if unknown {
		r.Effects.Unknown++
	}
	if pure && e.Declared == "read" {
		r.add("architecture", "wide-effect", s.Slot, s.Slot, "Only pure needs appear in the static closure. Recheck the read declaration against supported targets.")
	}
}

type wireEnd struct{ owner, target string }

type neighborhood struct{ incoming, outgoing, test, wires edges }

func (r *Report) connections(v View) neighborhood {
	incoming, outgoing, test, wires := edges{}, edges{}, edges{}, edges{}
	used := map[string]bool{}
	connect := func(a, b string) {
		if a == b || b == "" {
			return
		}
		outgoing[a] = append(outgoing[a], b)
		incoming[b] = append(incoming[b], a)
	}
	for _, u := range v.Graph.Packages {
		for _, path := range u.Imports {
			connect(u.Owner, v.Graph.Packages[path].Owner)
		}
		for _, path := range u.TestImports {
			if target := v.Graph.Packages[path].Owner; target != "" && target != u.Owner {
				test[target] = append(test[target], u.Owner)
			}
		}
	}
	aliases := map[wireEnd][]string{}
	for _, f := range v.Facts {
		at, p := f["at"], f["port"]
		switch f["kind"] {
		case "wire":
			to := f["to"] + "." + f["provider"]
			used[to] = true
			connect(at, f["to"])
			wires[at] = append(wires[at], p+" → "+to)
			aliases[wireEnd{at, to}] = append(aliases[wireEnd{at, to}], p)
		case "binding":
			used[at+"."+p] = true
		}
	}
	r.leads(v, aliases, used)
	return neighborhood{incoming, outgoing, test, wires}
}

func (r *Report) leads(v View, aliases map[wireEnd][]string, used map[string]bool) {
	for key, ports := range aliases {
		at, to := key.owner, key.target
		if ports = unique(ports); len(ports) > 1 {
			r.add("architecture", "wire-alias", at, to, "Several local names share this provider. Check intent before consolidating "+strings.Join(ports, ", ")+".")
		}
	}
	for _, f := range v.Facts {
		at, p := f["at"], f["port"]
		if f["kind"] == "port" && f["direction"] == "give" && at != "." && !used[at+"."+p] {
			r.add("code", "unreferenced-give", at, at+"."+p, "No incoming BE wire or binding. Check native and external consumers before removal.")
		}
	}
}
