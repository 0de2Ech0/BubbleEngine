package review

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
)

// Options affects recommendations only. No threshold changes admission.
type Options struct {
	At                             string
	Complexity, Lines, Fan, SlowMS int
	Negative                       *Expectation
}

// Expectation delegates exact comparison to the same pinned reader as Atlas.
type Expectation struct {
	Rule, Check, Offer, Input, Want, Probe, Verifier string
	Matches                                          func(map[string]string) bool
	BoundBy                                          func(json.RawMessage) bool
}

// Report keeps structural facts, source coverage and observed costs separate.
type Report struct {
	Version   int       `json:"version"`
	Advisory  bool      `json:"advisory"`
	Root      string    `json:"root"`
	At        string    `json:"at"`
	Previous  string    `json:"previous,omitempty"`
	Positions []Site    `json:"positions"`
	Effects   Effects   `json:"effects"`
	Forecast  *Forecast `json:"forecast,omitempty"`
	Checkout  *Checkout `json:"checkout,omitempty"`
	Negative  *Coverage `json:"negative,omitempty"`
	Cost      *Cost     `json:"cost,omitempty"`
	Findings  []Finding `json:"findings"`
}

// Finding is a review prompt with a stable ID for downstream filtering.
type Finding struct {
	Area   string `json:"area"`
	Rule   string `json:"rule"`
	Slot   string `json:"slot"`
	Where  string `json:"where"`
	Detail string `json:"detail"`
}

func (r *Report) add(area, rule, slot, where, detail string) {
	if under(r.At, slot) {
		r.Findings = append(r.Findings, Finding{area, rule, slot, where, detail})
	}
}

// Analyze limits recommendations to a subtree while retaining callers,
// sibling selections and links from the complete view.
func Analyze(v View, c *Checkout, cost *Cost, opt Options) (Report, error) {
	if v.bySlot[opt.At].Ref == "" {
		return Report{}, fmt.Errorf("unknown position %q", opt.At)
	}
	if min(opt.Complexity, opt.Lines, opt.Fan, opt.SlowMS) < 1 {
		return Report{}, fmt.Errorf("thresholds must be positive")
	}
	r := Report{Version: 1, Advisory: true, Root: v.Root, At: opt.At, Checkout: c, Findings: []Finding{}}
	r.structure(v, opt.Fan)
	r.forecast(v)
	if c != nil {
		r.sources(v, c, opt)
	}
	if opt.Negative != nil {
		r.coverage(v, opt.Negative)
	}
	r.costs(cost, opt.SlowMS)
	slices.SortFunc(r.Findings, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.Slot, b.Slot), cmp.Compare(a.Area, b.Area), cmp.Compare(a.Rule, b.Rule), cmp.Compare(a.Where, b.Where), cmp.Compare(a.Detail, b.Detail))
	})
	return r, nil
}

// Coverage distinguishes a request, matching attachments and BE's judgment.
type Coverage struct {
	Rule        string              `json:"rule"`
	Check       string              `json:"check"`
	Offer       string              `json:"offer"`
	Input       string              `json:"input"`
	Want        string              `json:"want"`
	Probe       string              `json:"probe"`
	Verifier    string              `json:"verifier"`
	Bound       bool                `json:"bound"`
	Decisions   []Decision          `json:"decisions"`
	Attachments map[string][]string `json:"attachments"`
}

// Decision belongs to a root architecture rule, not a behavior test.
type Decision struct {
	At     string `json:"at"`
	Status string `json:"status"`
}

func (r *Report) coverage(v View, e *Expectation) {
	c := &Coverage{Rule: e.Rule, Check: e.Check, Offer: e.Offer, Input: e.Input, Want: e.Want, Probe: e.Probe, Verifier: e.Verifier, Attachments: map[string][]string{}}
	r.Negative = c
	c.checkRule(v, e)
	matches := map[string][]string{}
	for _, f := range v.Facts {
		if e.Matches(f) {
			matches[f["at"]] = append(matches[f["at"]], f["id"])
		}
	}
	for _, p := range v.Facts {
		at := p["at"]
		if !under(r.At, at) || p["kind"] != "port" || p["direction"] != "give" || p["port"] != e.Offer {
			continue
		}
		where := at + "." + e.Offer
		ids := matches[at]
		slices.Sort(ids)
		c.Attachments[where] = ids
		if len(ids) == 0 {
			r.add("test", "missing-negative", at, where, "No root-owned attachment matches this case, expected value, probe and verifier.")
		}
	}
}

func (c *Coverage) checkRule(v View, e *Expectation) {
	c.Bound = slices.ContainsFunc(v.Assets[v.Root].Bindings, e.BoundBy)
	if c.Bound {
		for _, d := range v.Architecture {
			if d.Owner == "." && d.Rule == e.Rule && d.Version == e.Check {
				c.Decisions = append(c.Decisions, Decision{d.At, d.Status})
			}
		}
	}
}
