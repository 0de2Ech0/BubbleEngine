package review

import (
	"slices"
	"strings"
)

// Forecast groups reuse blockers by the import at the end of BE's path.
// These are projected verification decisions, never observations or proof
// of an effect at runtime. A snapshot without a forecast stays unknown.
type Forecast struct {
	Environment string    `json:"environment"`
	Units       int       `json:"units"`
	Untracked   int       `json:"untracked"`
	Blockers    []Blocker `json:"blockers"`
}

// Blocker records the concrete occurrences, including shared attachments.
type Blocker struct {
	Dependency string   `json:"dependency"`
	Slot       string   `json:"slot"`
	Package    string   `json:"package"`
	Via        []string `json:"via"`
}

func (r *Report) forecast(v View) {
	if v.Forecast == nil || v.Forecast.Units == nil {
		return
	}
	f := &Forecast{Environment: v.Forecast.Environment}
	r.Forecast = f
	for pkg, u := range v.Forecast.Units {
		at := v.Graph.Packages[pkg].Owner
		if at == "" || u.Slot != at || !under(r.At, at) {
			continue
		}
		f.Units++
		path, ok := strings.CutPrefix(u.Reason, "untracked effects via ")
		if !ok {
			continue
		}
		f.Untracked++
		via := strings.Split(path, " -> ")
		f.Blockers = append(f.Blockers, Blocker{Dependency: via[len(via)-1], Slot: at, Package: pkg, Via: via})
	}
	slices.SortFunc(f.Blockers, func(a, b Blocker) int {
		if a.Dependency != b.Dependency {
			return strings.Compare(a.Dependency, b.Dependency)
		}
		return strings.Compare(a.Package, b.Package)
	})
}
