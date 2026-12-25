package analysis

import "slices"

// Describe the supplied run and the next-run estimate separately. This
// summary has no authority to permit a change or to populate BE's cache.
type evidence struct {
	Status          string    `json:"status"`
	Checkout        string    `json:"checkout"`
	Operation       string    `json:"operation,omitempty"`
	Confirmed       bool      `json:"confirmed"`
	Environment     string    `json:"environment,omitempty"`
	ViewEnvironment string    `json:"viewEnvironment,omitempty"`
	Scope           []string  `json:"scope,omitempty"`
	Mode            string    `json:"mode,omitempty"`
	Required        int       `json:"required"`
	Ran             int       `json:"ran"`
	Reused          int       `json:"reused"`
	Failed          int       `json:"failed"`
	Unconfigured    []string  `json:"unconfigured,omitempty"`
	Forecast        *estimate `json:"forecast,omitempty"`
}
type estimate struct {
	Required int `json:"required"`
	WouldRun int `json:"wouldRun"`
	Reusable int `json:"reusable"`
}

func assess(v view, r Report) evidence {
	e := evidence{Status: "unknown", Checkout: "unknown"}
	if c := r.Checkout; c != nil {
		e.Checkout = "different"
		if c.Total > 0 && c.Total == c.Matched && c.Special == 0 && c.Extra == 0 && len(c.Drift) == 0 {
			e.Checkout = "matched"
		}
	}
	f := v.Forecast
	if f != nil {
		e.ViewEnvironment = f.Environment
		e.Forecast = &estimate{len(f.Required), declarations(f.Required, f.WouldRun), declarations(f.Required, f.Reusable)}
	}
	a := r.Actual
	if r.Refused {
		e.Status = "refused"
		return e
	}
	if a == nil {
		return e
	}
	e.Mode = a.Mode
	e.Environment = a.Environment
	e.Scope = a.Scope
	e.Operation = a.operation
	e.Confirmed = a.changed && v.selected && v.ProposalSHA256 == "" && a.Root == v.Root && v.head != "" && a.operation == v.head
	e.Required = len(a.Required)
	e.Ran = declarations(a.Required, a.Ran)
	e.Reused = declarations(a.Required, a.Reused)
	e.Failed = len(a.Failed)
	e.Unconfigured = a.Unconfigured
	processFailed := false
	for _, p := range a.Processes {
		if p.Exit != 0 {
			processFailed = true
			break
		}
	}
	switch {
	case a.Root != v.Root:
		e.Status = "wrong-root"
	case a.refused:
		e.Status = "refused"
	case !a.Success || len(a.Failed)+len(a.Blocked) > 0 || processFailed:
		e.Status = "failed"
	case v.ProposalSHA256 != "" || a.preview:
		e.Status = "preview"
	case a.operation != "" && v.head != "" && v.head != a.operation:
		e.Status = "superseded"
	case a.Mode != "all" || !slices.Equal(a.Scope, []string{"."}):
		e.Status = "scope-mismatch"
	case f == nil || f.Environment == "" || a.Environment == "":
		e.Status = "environment-unknown"
	case f.Environment != a.Environment:
		e.Status = "environment-mismatch"
	case e.Checkout == "different":
		e.Status = "checkout-mismatch"
	case slices.ContainsFunc(v.Architecture, func(x finding) bool { return x.Status != "pass" }):
		e.Status = "blocked"
	case e.Required == 0 && len(f.Required) == 0:
		e.Status = "unconfigured"
	case !complete(a, f):
		e.Status = "incomplete"
	default:
		e.Status = "passed"
	}
	return e
}

// BE's reused obligations are recorded in Reused, not Passed. A subtest
// event or a package build cannot stand in for the top-level declaration.
func complete(a *receipt, f *forecast) bool {
	if (a.Build != "built" && a.Build != "reused") || len(a.NotRun)+len(a.Skipped) > 0 || len(f.Required) != len(a.Required) {
		return false
	}
	type event struct{ expected, ran, reused, passed bool }
	events := map[string]*event{}
	for _, id := range f.Required {
		if id == "" || events[id] != nil {
			return false
		}
		events[id] = &event{expected: true}
	}
	for _, id := range a.Ran {
		if x := events[id]; x != nil {
			x.ran = true
		}
	}
	for _, id := range a.Passed {
		if x := events[id]; x != nil {
			x.passed = true
		}
	}
	for _, id := range a.Reused {
		if x := events[id]; x != nil {
			x.reused = true
		}
	}
	for _, id := range a.Required {
		x := events[id]
		if x == nil || !x.expected || x.ran == x.reused || x.ran != x.passed {
			return false
		}
		x.expected = false
	}
	return true
}
