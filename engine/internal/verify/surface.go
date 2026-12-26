package verify

import (
	"maps"
	"slices"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

// A consumer can pin an exact public surface with an ordinary architecture
// assertion. Keep implementation versions, test drivers and paths out of the
// stamp. Never provide a positive stamp for an unresolved type.
type Surface struct {
	Ports    map[string]emit.API `json:"ports"`
	Declared string              `json:"declared,omitempty"`
	Needs    []string            `json:"needs"`
	Stamp    string              `json:"stamp,omitempty"`
}
type Surfaces map[string]Surface

func Public(v emit.View, idx Index) Surfaces {
	out := Surfaces{}
	for at, ports := range emit.Interfaces(v) {
		e := idx.Effects[at]
		s := Surface{Ports: ports, Declared: e.Declared}
		kinds := map[string]bool{}
		for _, n := range e.Needs {
			name := n.Kind
			if n.Read != "" {
				name += " " + n.Read
			}
			kinds[name] = true
		}
		s.Needs = model.Keys(kinds)
		known := true
		for _, a := range ports {
			if a.Unknown != "" {
				known = false
			}
		}
		if known {
			s.Stamp = "go/1:" + model.Digest(model.Encode(s))
		}
		out[at] = s
	}
	return out
}

func (surfaces Surfaces) Facts() []model.Fact {
	var out []model.Fact
	for _, at := range model.Keys(surfaces) {
		row := model.Fact{"kind": "surface", "at": at}
		if stamp := surfaces[at].Stamp; stamp != "" {
			row["stamp"] = stamp
		}
		out = append(out, row)
	}
	return out
}

// PublicChange points to potential callers. Imports may only reference
// types; test-only dependencies are already visible in the impact report.
type PublicChange struct {
	Slot      string   `json:"slot"`
	Port      string   `json:"port,omitempty"`
	Kind      string   `json:"kind"`
	Before    any      `json:"before"`
	After     any      `json:"after"`
	Callers   []string `json:"callers"`
	Migration string   `json:"migration"`
}

func consumers(idx Index) map[string]map[string]bool {
	callers := map[string]map[string]bool{}
	for _, u := range idx.Units {
		for _, pkg := range u.Imports {
			if provider := idx.Units[pkg]; provider != nil {
				if callers[provider.Owner] == nil {
					callers[provider.Owner] = map[string]bool{}
				}
				callers[provider.Owner][u.Owner] = true
			}
		}
	}
	return callers
}

func union[T any](left, right map[string]T) []string {
	keys := model.Keys(left)
	for k := range right {
		if _, ok := left[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

// Compare fixed selections; callers and stamps come from the same
// projections that supply the architecture judge.
func PublicChanges(a, b Surfaces, old, next Index) []PublicChange {
	before, after := consumers(old), consumers(next)
	var changes []PublicChange
	for _, at := range union(a, b) {
		x, y := a[at], b[at]
		if x.Stamp != "" && x.Stamp == y.Stamp {
			continue
		}
		callers := union(before[at], after[at])
		add := func(port, kind string, was, now any, help string) {
			changes = append(changes, PublicChange{at, port, kind, was, now, callers, help})
		}
		if x.Declared != y.Declared || !slices.Equal(x.Needs, y.Needs) {
			add("", "capability", append([]string{"declared " + x.Declared}, x.Needs...), append([]string{"declared " + y.Declared}, y.Needs...), "核对调用方、读写范围和双方授权，或保留旧选择")
		}
		for _, id := range union(x.Ports, y.Ports) {
			p, had := x.Ports[id]
			q, has := y.Ports[id]
			switch {
			case !has:
				add(id, "removed", p, nil, "保留旧端口，或先迁移调用者")
			case !had && q.Direction == "need":
				add(id, "new-need", nil, q, "为新增需求接入明确的提供者")
			case !had:
				add(id, "added", nil, q, "按需接入，已有调用方可维持原选择")
			default:
				if p.Direction != q.Direction {
					add(id, "direction", p.Direction, q.Direction, "保留原方向，或一起更新提供者和接线")
				}
				if p.Identity != q.Identity {
					add(id, "identity", p.Identity, q.Identity, "恢复原类型归属，或同步迁移签名与调用者")
				}
				if !maps.Equal(p.Types, q.Types) {
					add(id, "shared-type", p.Types, q.Types, "核对字段与方法，或并存新旧类型再迁移")
				}
				if !maps.Equal(p.Failures, q.Failures) {
					add(id, "failures", p.Failures, q.Failures, "核对失败分支、重复许可和恢复要求")
				}
				if p.Unknown != q.Unknown {
					add(id, "unverified", p.Unknown, q.Unknown, "使用可解析的固定声明再要求精确监督")
				}
			}
		}
	}
	return changes
}
