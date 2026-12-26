package policy

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

// Every field on which a contract can decide is explicitly versioned.
// There is no expression interpreter, execution hook or writable handle.
var fields = map[string]string{
	"position":   "at asset ref implementation declared",
	"port":       "at asset ref port direction signature declared",
	"wire":       "at port to provider",
	"binding":    "at owner source id port check probe timing phase input want read share group",
	"dependency": "at path mode",
	"effect":     "at source need read static",
	"surface":    "at stamp",
}

type Criterion struct {
	Part string `json:"part"`
	model.Assertion
}

type Duty struct {
	Owner   string
	Binding model.Binding
	Criterion
	// Resolved occurrences, independent of physical directory changes.
	Dependencies []string
}

type Finding struct {
	Owner   string `json:"owner"`
	Rule    string `json:"rule"`
	Version string `json:"version"`
	Part    string `json:"part"`
	At      string `json:"at"`
	Port    string `json:"port,omitempty"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
}

func validatePattern(row model.Fact, source string) error {
	kind := row["kind"]
	if fields[kind] == "" {
		return fmt.Errorf("unknown architecture fact %q", kind)
	}
	for _, key := range model.Keys(row) {
		value := row[key]
		if key != "kind" && !slices.Contains(strings.Fields(fields[kind]), key) {
			return fmt.Errorf("unknown fact %s.%s", kind, key)
		}
		if arg, ok := strings.CutPrefix(value, "="); ok && !slices.Contains(strings.Fields(fields[source]), arg) {
			return fmt.Errorf("unknown source field %s.%s", source, arg)
		}
		if key == "kind" && strings.HasPrefix(value, "$") {
			return fmt.Errorf("fact kind must be fixed")
		}
	}
	return nil
}

func Compile(db model.Catalog, ref string) ([]Criterion, error) {
	p, err := graph.Expand(db, ref)
	if err != nil {
		return nil, err
	}
	var rules []Criterion
	err = p.Walk(func(part *graph.Position) error {
		if part.Go != "" || part.Read != "" || part.Effect != "" && part.Effect != "pure" || len(part.Files)+len(part.Bindings)+len(part.Examples)+len(part.Links)+len(part.Ports)+len(part.Targets) != 0 {
			return fmt.Errorf("%s: only read-only architecture assertions and subrules are allowed", part.Path)
		}
		if len(part.Assertions)+len(part.Slots) == 0 {
			return fmt.Errorf("%s: empty rule", part.Path)
		}
		for n, rule := range part.Assertions {
			if rule.Version != 1 || (len(rule.Require) > 0) == (len(rule.Forbid) > 0) {
				return fmt.Errorf("%s: expected architecture v1 and exactly one requirement or prohibition", part.Path)
			}
			if err := validatePattern(rule.For, ""); err != nil {
				return err
			}
			if err := validatePattern(expected(rule), rule.For["kind"]); err != nil {
				return err
			}
			rules = append(rules, Criterion{fmt.Sprintf("%s#%d", part.Path, n+1), rule})
		}
		return nil
	})
	return rules, err
}

func Architecture(db model.Catalog, owner *graph.Position, b model.Binding) ([]Duty, error) {
	if b.Target != "self" || b.Phase != "" || b.Read != "" || b.Probe != "" || b.Share || b.Input != 0 || b.Want != 0 {
		return nil, fmt.Errorf("architecture uses a self scope and named parameters only")
	}
	rules, err := Compile(db, b.Check)
	if err != nil {
		return nil, err
	}
	var duties []Duty
	used := map[string]bool{}
	for _, rule := range rules {
		for _, pattern := range []model.Fact{rule.For, expected(rule.Assertion)} {
			for _, key := range model.Keys(pattern) {
				if name, ok := strings.CutPrefix(pattern[key], "$"); ok {
					if _, ok := b.With[name]; !ok || !model.ValidID(name) {
						return nil, fmt.Errorf("missing parameter %q", name)
					}
					used[name] = true
				}
			}
		}
		duties = append(duties, Duty{Owner: owner.Path, Binding: b, Criterion: rule})
	}
	if len(used) != len(b.With) {
		return nil, fmt.Errorf("unused architecture parameters")
	}
	return duties, nil
}

func expected(rule model.Assertion) model.Fact {
	if len(rule.Forbid) > 0 {
		return rule.Forbid
	}
	return rule.Require
}

// Bind values once. Values supplied as parameters or in facts are literals,
// including strings that happen to start with a substitution character.
func (d Duty) resolve(out, pattern, source model.Fact) error {
	clear(out)
	maps.Copy(out, pattern)
	for _, k := range model.Keys(out) {
		value := out[k]
		switch {
		case value == "@owner":
			out[k] = d.Owner
		case strings.HasPrefix(value, "$"):
			out[k] = d.Binding.With[value[1:]]
		case strings.HasPrefix(value, "="):
			item, ok := source[value[1:]]
			if !ok {
				return fmt.Errorf("missing fact %s", value)
			}
			out[k] = item
		}
	}
	return nil
}

func Within(owner, at string) bool {
	return owner == "." || owner == at || strings.HasPrefix(at, owner+"/")
}

func matching(rows []model.Fact, pattern model.Fact) ([]model.Fact, error) {
	var hits []model.Fact
	keys := model.Keys(pattern)
	kind := pattern["kind"]
	if kind != "" {
		// The scope index has already matched this nonempty kind.
		keys = slices.DeleteFunc(keys, func(k string) bool { return k == "kind" })
	}
	for _, row := range rows {
		match := true
		for _, k := range keys {
			got, present := row[k]
			if !present {
				return nil, fmt.Errorf("missing fact %s.%s", row["kind"], k)
			}
			// Even after a mismatch, report any missing field in key order.
			if match && got != pattern[k] {
				match = false
			}
		}
		if match {
			hits = append(hits, row)
		}
	}
	return hits, nil
}

func Judge(duties []Duty, rows []model.Fact) []Finding {
	// Repeated assertions share the same owner and fact kind. Keep
	// source order and check every other field even after a mismatch.
	type scope struct{ owner, kind string }
	index := map[scope][]model.Fact{}
	candidates := func(owner, kind string) []model.Fact {
		key := scope{owner, kind}
		if group, ok := index[key]; ok {
			return group
		}
		var group []model.Fact
		for _, row := range rows {
			if row["kind"] == kind && Within(owner, row["at"]) {
				group = append(group, row)
			}
		}
		index[key] = group
		return group
	}
	// Findings retain only strings. The next match may reuse this scratch map.
	pattern := model.Fact{}
	var findings []Finding
	for _, d := range duties {
		record := func(row model.Fact, status, reason string) {
			at := row["at"]
			if at == "" {
				at = d.Owner
			}
			findings = append(findings, Finding{d.Owner, d.Binding.ID, d.Binding.Check, d.Part, at, row["port"], status, reason})
		}
		err := d.resolve(pattern, d.For, nil)
		if err != nil {
			record(nil, "unknown", err.Error())
			continue
		}
		targets, err := matching(candidates(d.Owner, pattern["kind"]), pattern)
		if err != nil {
			record(nil, "unknown", err.Error())
			continue
		}
		if len(targets) == 0 {
			if d.AllowEmpty {
				record(nil, "pass", "no targets permitted")
			} else {
				record(nil, "empty", "no target matches "+string(model.Encode(pattern)))
			}
		}
		for _, target := range targets {
			err := d.resolve(pattern, expected(d.Assertion), target)
			if err != nil {
				record(target, "unknown", err.Error())
				continue
			}
			hits, err := matching(candidates(d.Owner, pattern["kind"]), pattern)
			switch {
			case err != nil:
				record(target, "unknown", err.Error())
			case len(d.Require) > 0 && len(hits) == 0:
				record(target, "reject", "missing "+string(model.Encode(pattern)))
			case len(d.Forbid) > 0 && len(hits) > 0:
				record(target, "reject", "forbidden "+string(model.Encode(pattern)))
			default:
				record(target, "pass", "")
			}
		}
	}
	return findings
}

func Failure(findings []Finding) error {
	for _, item := range findings {
		if item.Status != "pass" {
			return fmt.Errorf("architecture %s/%s %s at %s %s: %s", item.Owner, item.Rule, item.Status, item.At, item.Port, item.Reason)
		}
	}
	return nil
}

// A supervisor is protected at its original occurrence. Reusing its name,
// changing its selector or moving an identical subtree is still a withdrawal.
func Withdrawals(old, next Plan) []string {
	targets := func(p Plan, owner, id string) []string {
		var deps []string
		for _, d := range p.Duties {
			if d.Owner == owner && d.Binding.ID == id {
				deps = append(deps, d.Dependencies...)
			}
		}
		return deps
	}
	var lost []string
	_ = old.Root.Walk(func(owner *graph.Position) error {
		current, _ := next.Root.Find(owner.Path)
		for _, b := range owner.Bindings {
			if b.Timing != "architecture" {
				continue
			}
			if current != nil && owner.ID == current.ID && slices.ContainsFunc(current.Bindings, b.Equal) &&
				slices.Equal(targets(old, owner.Path, b.ID), targets(next, owner.Path, b.ID)) {
				continue
			}
			lost = append(lost, owner.Path+"/"+b.ID+" "+b.Check)
		}
		return nil
	})
	return lost
}
