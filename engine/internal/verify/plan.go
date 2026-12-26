package verify

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

const (
	buildID      = "@build"
	buildSuccess = "go build ./... exited 0"
)

type Options struct {
	Scope []string
	Quick bool
	Force bool
	Mode  string
}

// Optional eviction hint from the last successful build. A retention
// policy can omit it. Only the exact package, input key and raw events
// can satisfy a check.
type placement struct {
	Package string `json:"package"`
	Version string `json:"version"`
}

type Plan struct {
	Report   Verification
	Env      Environment
	view     emit.View
	idx      Index
	options  Options
	buildKey string
	want     map[string][]string
	run      []string
	prior    map[string]*proof
	previous map[string]placement
}

// Prepare separates obligations from impact. An unaffected unit without
// adequate proof can still be mandatory, and must be run.
func Prepare(v emit.View, idx Index, e Environment, o Options) (*Plan, error) {
	if idx.target != v.Target || e.Platform != "" && e.Platform != string(v.Target) {
		return nil, fmt.Errorf("target mismatch between files %q, index %q and toolchain %q", v.Target, idx.target, e.Platform)
	}
	if o.Mode == "" {
		o.Mode = "all"
	}
	if o.Mode != "all" && o.Mode != "external" && o.Mode != "internal" {
		return nil, fmt.Errorf("invalid test mode %q", o.Mode)
	}
	selected, err := testScope(v, idx, o)
	if err != nil {
		return nil, err
	}
	plan := &Plan{view: v, idx: idx, Env: e, options: o, want: map[string][]string{}}
	report := &plan.Report
	if v.Root != nil {
		report.Root = v.Root.Ref
	}
	report.Scope = o.Scope
	report.Quick = o.Quick
	report.Environment = e.ID
	report.Mode = o.Mode
	report.CompilerCache = "Go build cache enabled, test result cache disabled (-count=1)"
	report.Units = map[string]Decision{}
	plan.buildKey = model.Digest(model.Encode([]string{idx.Build, e.ID, emit.ModuleMode(v), "build"}))
	whole := slices.Contains(o.Scope, ".")
	hasPackage := false
	for _, id := range model.Keys(idx.Units) {
		unit := idx.Units[id]
		all, err := requirements(v, idx, id, "all")
		if err != nil {
			return nil, err
		}
		if !selected(unit) {
			report.NotRun = append(report.NotRun, all...)
			continue
		}
		// A standalone verifier can be the whole project. In a local scope
		// an auxiliary package cannot substitute for an inactive position.
		// Count packages before filtering internal or external tests.
		if whole || !strings.HasPrefix(unit.Owner, "@") {
			hasPackage = true
		}
		wanted := all
		if o.Mode != "all" {
			// Partition the sorted declarations once. Keep excluded checks
			// visible without parsing the same test files again.
			wanted = all[:0]
			prefix := id + "::"
			for _, name := range all {
				if inMode(strings.TrimPrefix(name, prefix), o.Mode) {
					wanted = append(wanted, name)
				} else {
					report.NotRun = append(report.NotRun, name)
				}
			}
			if len(wanted) == 0 {
				continue
			}
		}
		plan.want[id] = wanted
		report.Required = append(report.Required, wanted...)
	}
	if !hasPackage {
		return nil, fmt.Errorf("no verifiable Go package in %v", o.Scope)
	}
	return plan, nil
}

// Decide is called once inside the reservation. Return exactly the records
// to invalidate before we release the lock and start fresh processes.
func (p *Plan) Decide(held map[string][]byte) []string {
	report := &p.Report
	var retire []string
	if bytes.Equal(p.lookup(buildID, p.buildKey, held[buildID]), pack(p.buildKey, []byte(buildSuccess))) {
		report.Build = "reused"
	} else {
		report.Build = "required"
		retire = append(retire, buildID)
	}
	// An earlier build can still name packages missing from the current
	// selection. Allow at most one sibling set on a hit. On a new build
	// keep only the preceding names of moved, still-pinned packages.
	if p.options.Mode == "all" && slices.Contains(p.options.Scope, ".") {
		retire = append(retire, p.obsolete(held)...)
	}
	for _, id := range model.Keys(p.want) {
		unit := p.idx.Units[id]
		d := Decision{Slot: unit.Owner, Version: unit.Version, Inputs: testKey(unit, p.Env.ID, p.options.Mode)}
		switch {
		case p.options.Force:
			d.Reason = "forced"
		case p.options.Mode != "all":
			d.Reason = "filtered checks require fresh events"
		case len(held[id]) == 0:
			d.Reason = "no evidence"
		default:
			if reason := unstable(p.idx, id); reason != "" {
				d.Reason = reason
				break
			}
			candidate := p.lookup(id, d.Inputs, held[id])
			if events, ok := replay(candidate, d.Inputs, id, p.want[id]); ok {
				d.Reason = "matching evidence"
				d.Evidence = model.Digest(candidate)
				report.Reused = append(report.Reused, events.Passed...)
				report.Unconfigured = append(report.Unconfigured, events.Unconfigured...)
			} else {
				d.Reason = "different inputs or invalid events"
			}
		}
		if d.Evidence == "" {
			retire = append(retire, id)
			p.run = append(p.run, id)
		}
		report.Units[id] = d
	}
	return retire
}

func (p *Plan) obsolete(held map[string][]byte) []string {
	// A standalone verifier only sees its own synthetic project.
	project := false
	for _, u := range p.idx.Units {
		if !strings.HasPrefix(u.Owner, "@") {
			project = true
			break
		}
	}
	if !project {
		return nil
	}
	var missing []string
	for _, id := range model.Keys(held) {
		if id != buildID && p.idx.Units[id] == nil {
			missing = append(missing, id)
		}
	}
	if p.Report.Build == "reused" && len(missing) <= len(p.idx.Units) {
		return nil
	}
	if len(p.previous) != 0 {
		keep := map[string]bool{}
		for id, u := range p.idx.Units {
			if old, ok := p.previous[u.Owner]; ok && old.Version == u.Version && old.Package != id {
				keep[old.Package] = true
			}
		}
		missing = slices.DeleteFunc(missing, func(name string) bool { return keep[name] })
	}
	return missing
}

type Outcome struct {
	emit.Claim
	Result string `json:"result"`
}

func (p *Plan) assignClaims() {
	r := &p.Report
	for _, claim := range p.view.Claims {
		id := claim.Test
		status := "blocked"
		switch {
		case !slices.Contains(r.Required, id) || p.options.Mode != "all" && p.options.Mode != claim.Scope:
			status = "outside selection"
		case slices.Contains(r.Passed, id):
			status = "pass"
		case slices.Contains(r.Reused, id):
			status = "reused"
		case slices.Contains(r.Failed, id):
			status = "fail"
		case slices.Contains(r.Skipped, id):
			status = "skip"
		}
		r.Claims = append(r.Claims, Outcome{claim, status})
	}
}

// Forecast does not reserve a ticket, execute code or promote any result.
type Forecast struct {
	Build       string              `json:"build"`
	Units       map[string]Decision `json:"units"`
	Required    []string            `json:"required"`
	WouldRun    []string            `json:"wouldRun"`
	Reusable    []string            `json:"reusable"`
	NotRun      []string            `json:"notRun"`
	Environment string              `json:"environment"`
}

func (p *Plan) Forecast(held map[string][]byte) Forecast {
	p.Decide(held)
	var run []string
	for _, id := range p.run {
		run = append(run, p.want[id]...)
	}
	r := p.Report
	return Forecast{r.Build, r.Units, r.Required, run, r.Reused, r.NotRun, r.Environment}
}
