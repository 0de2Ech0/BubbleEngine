package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

type options struct {
	owner, under, port, effect, group, mode, template, check, probe, input, want string
	from, state, output                                                          string
	upgrade, separate                                                            bool
}
type item struct {
	Target string `json:"target"`
	Action string `json:"action"`
	Reason string `json:"reason,omitempty"`
	delta
}
type report struct {
	Version  int    `json:"version"`
	Base     string `json:"base"`
	Owner    string `json:"owner"`
	Group    string `json:"group"`
	Items    []item `json:"items"`
	Changes  int    `json:"changes"`
	Proposal string `json:"proposal,omitempty"`
	State    string `json:"state,omitempty"`
	Blocked  bool   `json:"blocked"`
}

func entryID(group, target string) string {
	suffix := sha256.Sum256([]byte(target))
	return fmt.Sprintf("%s_%x", group, suffix[:6])
}
func sameTest(a, b binding) bool {
	a.ID, a.Group = b.ID, b.Group
	return reflect.DeepEqual(a, b)
}

func (o *options) desired(v view) (binding, error) {
	var b binding
	if o.mode == "remove" {
		if o.state == "" || o.template+o.check+o.input+o.want+o.probe != "" || o.separate || o.upgrade {
			return b, fmt.Errorf("remove needs --state and explicit filters only")
		}
		return b, nil
	}
	if o.mode != "ensure" {
		return b, fmt.Errorf("use ensure or remove")
	}
	if o.template != "" {
		at, key, ok := strings.Cut(o.template, ":")
		if !ok {
			at, key = o.owner, o.template
		}
		for _, h := range v.Assets[v.ref(at)].Bindings {
			if h.ID == key && h.Timing == "test" {
				b = h
				break
			}
		}
		if b.ID == "" {
			return b, fmt.Errorf("missing test template %s", o.template)
		}
		if o.port == "" {
			_, o.port, _ = strings.Cut(b.Target, ".")
		}
	} else if o.check == "" || o.input == "" || o.want == "" {
		return b, fmt.Errorf("choose --template or --check with --input and --want")
	}
	if o.check != "" {
		b.Check = o.check
	}
	if o.probe != "" {
		b.Probe = o.probe
	}
	if b.Check != "equal/1" && !strings.Contains(b.Check, "@") {
		return b, fmt.Errorf("select a fixed verifier version")
	}
	for _, field := range []struct {
		s    string
		dest *int
	}{{o.input, &b.Input}, {o.want, &b.Want}} {
		if field.s != "" {
			n, err := strconv.Atoi(field.s)
			if err != nil {
				return b, err
			}
			*field.dest = n
		}
	}
	b.Timing, b.Group = "test", o.group
	return b, nil
}

// A stable entry is managed only when its exact previous value was saved.
// Other matching tests can satisfy an intent without becoming removable.
func compare(o options, all []binding, desired, expected binding) item {
	i := item{Target: desired.Target}
	var own, equal *binding
	for k := range all {
		h := &all[k]
		if h.ID == desired.ID || h.Target == desired.Target && h.Group == o.group {
			if own != nil || h.ID != desired.ID || h.Group != o.group || h.Target != desired.Target {
				i.Action, i.Reason = "conflict", "ambiguous group or id collision"
				return i
			}
			own = h
		} else if h.Target == desired.Target && sameTest(*h, desired) {
			equal = h
		}
	}
	switch {
	case expected.ID != "" && (own == nil || !reflect.DeepEqual(expected, *own)):
		i.Action, i.Reason = "conflict", "previously managed test was edited or removed"
	case o.mode == "remove":
		switch {
		case own == nil:
			i.Action, i.Reason = "keep", "no test managed here"
		case expected.ID == "":
			i.Action, i.Reason = "conflict", "no recorded prior value"
		default:
			i.Action, i.Before = "remove", own
		}
	case own != nil && reflect.DeepEqual(*own, desired):
		i.Action, i.Reason = "satisfied", own.ID
	case own != nil && expected.ID != "" && o.upgrade:
		i.Action, i.Before, i.After = "upgrade", own, &desired
	case own != nil:
		i.Action, i.Reason = "conflict", "version or parameters differ; verify state before --upgrade"
	case equal != nil && !o.separate:
		i.Action, i.Reason = "satisfied", "kept "+equal.ID
	default:
		i.Action, i.After = "add", &desired
	}
	return i
}

// Scope is on the holder being edited. Target occurrence and impact are
// separate. The engine performs the authoritative check after composition.
func (v view) permits(limit, at string) bool {
	if limit == "" || limit == "unknown" {
		return true
	}
	e, ok := v.Graph.Effects[at]
	if !ok {
		return false
	}
	for _, n := range e.Needs {
		if n.Kind != "pure" && !(limit == "read" && n.Kind == "read") {
			return false
		}
	}
	return true
}

func suggest(v view, p proposal, o options) (report, proposal, ledger, error) {
	r := report{Version: 1, Base: p.Base, Owner: o.owner, Group: o.group, Items: []item{}}
	ref := v.ref(o.owner)
	holder := v.Assets[ref]
	if o.under == "" {
		o.under = o.owner
	}
	if ref == "" || !within(o.owner, o.under) || v.ref(o.under) == "" || !groupPattern.MatchString(o.group) {
		return r, p, ledger{}, fmt.Errorf("expected --group and a subtree of an existing owner")
	}
	if !slices.Contains([]string{"", "pure", "read", "unknown", "undeclared"}, o.effect) {
		return r, p, ledger{}, fmt.Errorf("invalid declared effect")
	}
	from := ref
	if v.ProposalSHA256 != "" {
		from = v.Previous.ref(o.owner)
		if from == "" || v.Previous.Assets[from].ID != holder.ID {
			return r, p, ledger{}, fmt.Errorf("choose an existing holder across both selections")
		}
	}
	test, err := o.desired(v)
	if err != nil {
		return r, p, ledger{}, err
	}
	if o.port == "" {
		return r, p, ledger{}, fmt.Errorf("select a port")
	}
	l, err := readLedger(o.state, o.group, o.owner, holder.ID)
	if err != nil {
		return r, p, l, err
	}
	base := p
	for _, pos := range v.Positions {
		if pos.Role != "component" || !within(o.under, pos.Slot) {
			continue
		}
		a := v.Assets[pos.Ref]
		effect := a.Effect
		if effect == "" {
			effect = "undeclared"
		}
		if o.effect != "" && effect != o.effect {
			continue
		}
		for _, port := range a.Ports {
			if port.Dir != "give" || port.ID != o.port {
				continue
			}
			target := strings.TrimPrefix(pos.Slot, o.owner+"/")
			if pos.Slot == o.owner {
				target = "self"
			}
			b := test
			b.Target = target + "." + port.ID
			b.ID = entryID(o.group, b.Target)
			i := compare(o, holder.Bindings, b, l.Items[b.Target])
			if i.After != nil || i.Before != nil {
				if !within(p.Scope, o.owner) || !v.permits(v.Limit, o.owner) || !v.permits(v.Limit, pos.Slot) ||
					i.After != nil && (i.After.Read != "" && v.Limit == "pure" || strings.Contains(i.After.Check, "@") && !v.permits(v.Limit, "@"+i.After.Check) || i.After.Probe != "" && !v.permits(v.Limit, "@"+i.After.Probe)) {
					i.Action, i.Reason = "denied", "outside holder scope or insufficient capability"
				}
			}
			r.Items = append(r.Items, i)
			switch i.Action {
			case "denied", "conflict":
				r.Blocked = true
			case "add", "remove", "upgrade":
				edit, err := json.Marshal(map[string]any{"at": o.owner, "from": from, "binding": i.delta})
				if err != nil {
					return r, p, l, err
				}
				p.Edits = append(p.Edits, edit)
				if i.After == nil {
					delete(l.Items, i.Target)
				} else {
					l.Items[i.Target] = *i.After
				}
				r.Changes++
			}
		}
	}
	if r.Blocked {
		return r, base, ledger{}, nil
	}
	return r, p, l, nil
}
