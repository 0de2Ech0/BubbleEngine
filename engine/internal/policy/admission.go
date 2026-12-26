package policy

import (
	"fmt"
	"strings"

	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

type Decision struct {
	Owner   string            `json:"owner"`
	Version string            `json:"version"`
	Rule    string            `json:"rule"`
	Phase   string            `json:"phase"`
	Check   string            `json:"check"`
	Targets map[string]string `json:"targets"`
	Verdict string            `json:"verdict"`
}

type Admission struct {
	rules []Decision
	Lost  []string   `json:"lost,omitempty"`
	Trace []Decision `json:"trace"`
}

func actionRule(owner *graph.Position, rule model.Binding) error {
	if rule.Input != 0 || rule.Want != 0 {
		return fmt.Errorf("operation binding takes slot names only")
	}
	names := strings.Split(rule.Target, ",")
	seen := map[string]bool{}
	for _, name := range names {
		if owner.Children[name] == nil || seen[name] {
			return fmt.Errorf("missing or duplicate child %q", name)
		}
		seen[name] = true
	}
	switch {
	case rule.Check == "published/1" && rule.Phase == "before":
	case rule.Check == "same_batch/1" && rule.Phase == "after" && len(names) > 1:
	case rule.Check == "cause/1" && rule.Phase == "on_failure":
	default:
		return fmt.Errorf("unsupported adopt rule %s at %s", rule.Check, rule.Phase)
	}
	return nil
}

// NewAdmission reads the effective owner's requirements, never a substitute
// carried by the incoming candidate. Cover ancestor selections as well as
// explicit child names. Repeated positions remain independent.
func NewAdmission(old Plan, next *graph.Position, selected map[string]string, edits ...model.Edit) *Admission {
	a := &Admission{}
	_ = old.Root.Walk(func(owner *graph.Position) error {
		if len(owner.Bindings) > 0 {
			current, _ := next.Find(owner.Path)
			a.Lost = append(a.Lost, lostRequirements(owner, current, edits...)...)
		}
		for _, rule := range owner.Bindings {
			if rule.Timing != "adopt" {
				continue
			}
			targets := map[string]string{}
			for _, name := range strings.Split(rule.Target, ",") {
				prior := owner.Children[name]
				now, err := next.Find(prior.Path)
				if err != nil {
					targets[prior.Path] = ""
					continue
				}
				if _, ok := selected[prior.Path]; ok || prior.Ref != now.Ref {
					targets[prior.Path] = now.Ref
				}
			}
			if len(targets) > 0 {
				a.rules = append(a.rules, Decision{owner.Path, owner.Ref, rule.ID, rule.Phase, rule.Check, targets, ""})
			}
		}
		return nil
	})
	return a
}

func (a *Admission) Check(phase string, published func(string) bool, together func([]string) bool) error {
	if phase == "before" && len(a.Lost) > 0 {
		return fmt.Errorf("root would lose requirements %v, withdraw explicitly", a.Lost)
	}
	for _, d := range a.rules {
		if d.Phase != phase {
			continue
		}
		d.Verdict = "pass"
		refs := []string{}
		for _, at := range model.Keys(d.Targets) {
			ref := d.Targets[at]
			refs = append(refs, ref)
			if ref == "" || (d.Check == "published/1" && !published(ref)) {
				d.Verdict = "reject"
			}
		}
		if d.Check == "same_batch/1" && len(refs) > 1 && !together(refs) {
			d.Verdict = "reject"
		}
		a.Trace = append(a.Trace, d)
		if d.Verdict == "reject" {
			return fmt.Errorf("%s binding %s %s %s rejected %v", d.Owner, d.Rule, d.Phase, d.Check, d.Targets)
		}
	}
	return nil
}

func (a *Admission) Failed(cause error) error {
	for _, d := range a.rules {
		if d.Phase == "on_failure" {
			d.Verdict = "observed"
			a.Trace = append(a.Trace, d)
			cause = fmt.Errorf("%s binding %s on_failure %v: %w", d.Owner, d.Rule, d.Targets, cause)
		}
	}
	return cause
}
