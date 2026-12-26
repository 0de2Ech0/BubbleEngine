package main

import (
	"fmt"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/verify"
)

// One advisory view. Never reserve evidence, run project code, write a
// receipt to history or hand a preview's result to an admission gate.
func explainCommand(r *store.Repo, selected emit.View, args []string) (any, error) {
	o, err := explainOptions(args)
	if err != nil {
		return nil, err
	}
	grant, source, err := explainGrant(r, o)
	if err != nil {
		return nil, err
	}
	c, err := comparison(r, selected, o)
	if err != nil {
		return nil, err
	}
	idx, err := verify.Analyze(c.view)
	if err != nil {
		return nil, err
	}
	scope := []string{o["--at"]}
	plan, err := prepare(r, c.view, idx, scope, settings{quick: o["--quick"] != ""})
	if err != nil {
		return nil, err
	}
	held, err := r.PeekEvidence()
	if err != nil {
		return nil, err
	}
	data := result{"advisory": true, "selected": r.State.Root, "root": c.view.Root.Ref, "scope": scope, "quick": plan.Report.Quick}
	var prior *verify.Index
	if c.before.Root != nil {
		base, err := verify.Analyze(c.before)
		if err != nil {
			return nil, err
		}
		prior = &base
		data["baseline"] = c.before.Root.Ref
		data["withdrawals"] = policy.Withdrawals(c.before.Plan, c.view.Plan)
		if o["--from"] == "" {
			a := policy.NewAdmission(c.before.Plan, c.view.Root, c.choices, c.edits...)
			data["lost"] = a.Lost
			if err := a.Check("before", r.State.Released, nil); err != nil {
				data["beforeConflict"] = err.Error()
			}
			data["rules"] = a.Trace
			if err := verify.Limit(c.before, c.view, idx, grant); err != nil {
				data["changeConflict"] = err.Error()
			}
		}
	}
	data["reuse"] = plan.Explain(held, prior)
	data["capabilities"] = limits(idx, scope[0], grant, source)
	// A local check may exclude an upstream owner. Show project-wide
	// architecture findings and name the original owner at every binding.
	data["architecture"] = verify.Audit(c.view, idx, []string{"."})
	var hooks []model.Fact
	for _, row := range verify.Facts(c.view, idx) {
		if row["kind"] == "binding" && policy.Within(scope[0], row["at"]) {
			hooks = append(hooks, row)
		}
	}
	data["bindings"] = hooks
	if r.Guard != nil {
		if err := r.Guard(); err != nil {
			return nil, err
		}
	}
	return data, nil
}

func explainOptions(args []string) (map[string]string, error) {
	o := map[string]string{}
	comparisons := 0
	for len(args) > 0 {
		k := args[0]
		args = args[1:]
		if o[k] != "" {
			return nil, fmt.Errorf("explain: duplicate %s", k)
		}
		switch k {
		case "--quick":
			o[k] = "yes"
			continue
		case "--draft", "--from", "--plan":
			comparisons++
		case "--at", "--limit", "--test-limit":
		default:
			return nil, fmt.Errorf("explain: unexpected option %q", k)
		}
		if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "--") {
			return nil, fmt.Errorf("explain: %s needs a value", k)
		}
		o[k], args = args[0], args[1:]
	}
	if comparisons > 1 {
		return nil, fmt.Errorf("explain: choose one of --draft, --from and --plan")
	}
	if o["--at"] == "" {
		o["--at"] = "."
	}
	return o, nil
}

type compared struct {
	before, view emit.View
	choices      map[string]string
	edits        []model.Edit
}

func comparison(r *store.Repo, selected emit.View, o map[string]string) (compared, error) {
	c := compared{view: selected}
	var trial string
	var err error
	switch {
	case o["--from"] != "":
		ref := o["--from"]
		if _, err = r.Load(ref); err != nil {
			return c, err
		}
		c.before, err = emit.Render(r.DB, ref)
		return c, err
	case o["--plan"] != "":
		p, err := readPlan(r, o["--plan"])
		if err != nil {
			return c, err
		}
		c.edits = p.Edits
		trial, c.choices, err = r.Rebuild(p, r.Actor)
		if err != nil {
			return c, err
		}
	case o["--draft"] != "":
		c.choices, err = selectedDrafts(r, selected, []string{o["--draft"]}, nil, false)
		if err != nil {
			return c, err
		}
		trial, err = r.DB.SelectMany(r.State.Root, c.choices)
		if err != nil {
			return c, err
		}
	default:
		return c, nil
	}
	c.before = selected
	c.view, err = emit.Render(r.DB, trial)
	if err != nil {
		return c, err
	}
	return c, emit.CheckTransition(selected, c.view, c.choices, c.edits...)
}

// Include only public grant fields. In particular a grant's identity digest
// and revision must never be copied into the diagnostic payload.
type capabilityReview struct {
	Source    string     `json:"source"`
	Scope     string     `json:"scope"`
	Limit     string     `json:"limit"`
	TestLimit string     `json:"testLimit"`
	Conflicts []conflict `json:"conflicts"`
}
type conflict struct {
	At    string             `json:"at"`
	Mode  string             `json:"mode"`
	Limit string             `json:"limit"`
	Need  verify.Requirement `json:"need"`
}

func explainGrant(r *store.Repo, o map[string]string) (policy.Grant, string, error) {
	g := policy.Grant{Scope: ".", Limit: o["--limit"], TestLimit: o["--test-limit"]}
	if team := r.State.Team; team != nil {
		if g.Limit != "" || g.TestLimit != "" {
			return g, "", fmt.Errorf("explain: managed projects use the current grant")
		}
		return team.Members[r.Actor], "team", nil
	}
	if g.Limit == "" && g.TestLimit == "" {
		return g, "local", nil
	}
	for _, bound := range []string{g.Limit, g.TestLimit} {
		if bound != "" && !policy.ValidLimit(bound) {
			return g, "", fmt.Errorf("unknown effect limit %q", bound)
		}
	}
	return g, "hypothetical", nil
}

// A position can exceed a hypothetical ceiling without being an edit in the
// candidate. Limit reports the actual change separately.
func limits(idx verify.Index, at string, g policy.Grant, source string) capabilityReview {
	c := capabilityReview{Source: source, Scope: g.Scope, Limit: g.Limit, TestLimit: g.TestBound()}
	for _, slot := range model.Keys(idx.Effects) {
		if !policy.Within(at, slot) {
			continue
		}
		e := idx.Effects[slot]
		check := func(mode, bound string, needs []verify.Requirement) {
			for _, n := range needs {
				if !policy.Allows(bound, n.Kind) {
					c.Conflicts = append(c.Conflicts, conflict{slot, mode, bound, n})
				}
			}
		}
		check("production", c.Limit, e.Needs)
		check("test", c.TestLimit, e.TestNeeds)
	}
	return c
}

func showExplanation(line func(string, ...any), d result) {
	e := d["reuse"].(verify.Explanation)
	line("只读预测 · 未执行项目 · 可复用 %d · 需实跑 %d · 范围外 %d", len(e.Forecast.Reusable), len(e.Forecast.WouldRun), len(e.Forecast.NotRun))
	files := func(changes []verify.FileDelta) {
		for _, f := range changes {
			line("    %s  %s → %s", f.Name, pin(f.Before), pin(f.After))
		}
	}
	files(e.Shared)
	for _, id := range model.Keys(e.Packages) {
		u, x := e.Forecast.Units[id], e.Packages[id]
		line("%s · %s · %s", u.Slot, u.Reason, x.Evidence)
		if len(x.Untracked) != 0 {
			line("  %s", strings.Join(x.Untracked, " → "))
		}
		for _, ch := range x.Changes {
			line("  %s · %s", ch.Kind, strings.Join(ch.Via, " → "))
			files(ch.Files)
		}
	}
	for _, c := range d["capabilities"].(capabilityReview).Conflicts {
		line("能力冲突 %s · 上限 %s · %s · %s", c.Mode, c.Limit, c.Need.Kind, strings.Join(c.Need.Via, " → "))
	}
	for _, key := range []string{"changeConflict", "beforeConflict"} {
		if msg, ok := d[key].(string); ok {
			line("变更约束 %s", msg)
		}
	}
	for _, a := range d["architecture"].([]policy.Finding) {
		if a.Status != "pass" {
			line("架构 %s · %s/%s · %s · %s", a.Status, a.Owner, a.Rule, a.At, a.Reason)
		}
	}
}
