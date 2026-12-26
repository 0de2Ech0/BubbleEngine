package review

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Cost reports one invocation, never the forecast or the sum of overlapping
// package, test and subtest wall times. Missing cost is different from zero.
type Cost struct {
	OK          bool     `json:"ok"`
	Scope       []string `json:"scope"`
	Mode        string   `json:"mode"`
	Quick       bool     `json:"quick"`
	Required    int      `json:"required"`
	Build       string   `json:"build"`
	Environment string   `json:"environment"`
	Ran         int      `json:"ran"`
	Reused      int      `json:"reused"`
	NotRun      int      `json:"notRun"`
	Ignored     int      `json:"ignoredTimings"`
	Packages    []Sample `json:"packages"`
	Tests       []Sample `json:"tests"`
}

// Sample binds a directly observed duration to one selected use, not all
// occurrences of the same immutable version.
type Sample struct {
	Slot string  `json:"slot"`
	ID   string  `json:"id"`
	MS   float64 `json:"ms"`
}

type receipt struct {
	Schema int
	OK     *bool
	Data   struct {
		Root, Mode, Build, Environment       string
		Quick                                bool
		Scope, Required, Ran, Reused, NotRun []string
		Units                                map[string]struct{ Slot, Version, Inputs, Reason string }
	}
	Observations struct {
		PackagesMS, TestsMS map[string]*float64
	}
}

// ReadReceipt accepts an unmodified be test envelope, including the top-level
// outcome. A refusal is not a successful benchmark even if tests completed.
func (v View) ReadReceipt(raw []byte) (*Cost, error) {
	var r receipt
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("receipt: %w", err)
	}
	d := r.Data
	if r.Schema != 1 || r.OK == nil || d.Root != v.Root || d.Units == nil || len(d.Scope) == 0 {
		return nil, fmt.Errorf("expected a schema 1 be test receipt for %s", v.Root)
	}
	c := &Cost{OK: *r.OK, Scope: d.Scope, Mode: d.Mode, Build: d.Build, Environment: d.Environment, Ran: len(d.Ran), Reused: len(d.Reused), NotRun: len(d.NotRun)}
	c.Quick, c.Required = d.Quick, len(d.Required)
	obs := r.Observations
	if !c.OK {
		c.Ignored = len(obs.PackagesMS) + len(obs.TestsMS)
		return c, nil
	}
	if err := v.checkUnits(r); err != nil {
		return nil, err
	}
	ran, packages, err := r.executions()
	if err != nil {
		return nil, err
	}
	collect := func(times map[string]*float64, live map[string]bool) []Sample {
		var out []Sample
		for id, ms := range times {
			if !live[id] || ms == nil || *ms < 0 {
				c.Ignored++
				continue
			}
			pkg, _, _ := strings.Cut(id, "::")
			out = append(out, Sample{d.Units[pkg].Slot, id, *ms})
		}
		slices.SortFunc(out, func(a, b Sample) int {
			if n := cmp.Compare(b.MS, a.MS); n != 0 {
				return n
			}
			return strings.Compare(a.ID, b.ID)
		})
		return out
	}
	c.Packages = collect(obs.PackagesMS, packages)
	c.Tests = collect(obs.TestsMS, ran)
	return c, nil
}

func (r *Report) costs(c *Cost, limit int) {
	if c == nil {
		return
	}
	copy := *c
	selectTimes := func(group string, times []Sample) []Sample {
		var keep []Sample
		for _, s := range times {
			if !under(r.At, s.Slot) {
				continue
			}
			keep = append(keep, s)
			if s.MS >= float64(limit) {
				r.add("test", "slow-"+group, s.Slot, s.ID, fmt.Sprintf("%.3f ms in this run. Isolate the cause before benchmarking.", s.MS))
			}
		}
		return keep
	}
	copy.Tests = selectTimes("test", c.Tests)
	copy.Packages = selectTimes("package", c.Packages)
	r.Cost = &copy
}

func (v View) checkUnits(r receipt) error {
	d := r.Data
	for id, u := range d.Units {
		p, ok := v.Graph.Packages[id]
		if !ok || u.Slot != p.Owner || u.Version != p.Version {
			return fmt.Errorf("receipt unit %q does not match this view", id)
		}
		// The graph indexes source inputs. Only the all-mode forecast includes
		// the same environment and test mode as an ordinary verification.
		if f := v.Forecast; f != nil && d.Mode == "all" && d.Environment != "" && f.Environment == d.Environment {
			if key := f.Units[id].Inputs; key != "" && key != u.Inputs {
				return fmt.Errorf("receipt unit %q has a different verification key", id)
			}
		}
	}
	return nil
}

func (r receipt) executions() (map[string]bool, map[string]bool, error) {
	d := r.Data
	ran := map[string]bool{}
	packages := map[string]bool{}
	for _, id := range d.Ran {
		pkg, name, ok := strings.Cut(id, "::")
		if !ok || name == "" || d.Units[pkg].Slot == "" {
			return nil, nil, fmt.Errorf("unknown executed test %q", id)
		}
		ran[id] = true
		packages[pkg] = true
	}
	for _, id := range d.Reused {
		if ran[id] {
			return nil, nil, fmt.Errorf("executed and reused: %q", id)
		}
	}
	return ran, packages, nil
}
