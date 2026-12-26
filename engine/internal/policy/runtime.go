package policy

import (
	"fmt"
	"strconv"

	"example.org/bubbleengine/internal/gosyntax"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

// One binding describes one action. Only its owner chooses the order.
// The Go adapter checks the real input types and public failure values.
func runtimeRule(end graph.Endpoint, h *graph.Hook) error {
	if h.Phase != "before" && h.Phase != "after" && h.Phase != "on_failure" {
		return fmt.Errorf("unsupported phase %q", h.Phase)
	}
	if h.Input != 0 || h.Want != 0 && h.Check != "minimum/1" && h.Check != "default/1" {
		return fmt.Errorf("unused runtime parameter for %s", h.Check)
	}
	for _, key := range model.Keys(h.With) {
		value := h.With[key]
		switch {
		case key == "order":
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 {
				return fmt.Errorf("order must be positive")
			}
			h.Order = n
		case key == "when" && disposition(h.Check):
		case key == "maxAttempts" && h.Check == "retry/1":
		case (key == "use" || key == "continueOn") && h.Check == "recover/1":
		default:
			return fmt.Errorf("unexpected binding parameter %q", key)
		}
		if value == "" {
			return fmt.Errorf("missing %s", key)
		}
	}
	switch h.Check {
	case "minimum/1":
		if h.Phase == "on_failure" {
			return fmt.Errorf("unsupported minimum phase %q", h.Phase)
		}
		return nil
	case "observe/1":
		if h.Probe == "" {
			return fmt.Errorf("observation requires a fixed probe")
		}
		return nil
	case "cause/1":
		if h.Phase != "on_failure" || h.Probe != "" {
			return fmt.Errorf("cause requires on_failure without a probe")
		}
		return nil
	}
	if !disposition(h.Check) {
		return fmt.Errorf("unsupported runtime rule %q", h.Check)
	}
	if h.Phase != "on_failure" {
		return fmt.Errorf("%s requires on_failure", h.Check)
	}
	kind, ok := end.Port.Failure(h.With["when"])
	if !ok {
		return fmt.Errorf("undeclared failure %q", h.With["when"])
	}
	switch h.Check {
	case "retry/1":
		n, err := strconv.Atoi(h.With["maxAttempts"])
		if !kind.RepeatSafe || err != nil || n < 1 || n > kind.MaxAttempts {
			return fmt.Errorf("retry requires repeatSafe and positive maxAttempts within author limit %d", kind.MaxAttempts)
		}
		h.Attempts = n
	case "recover/1", "default/1":
		if !kind.MayRecover {
			return fmt.Errorf("recovery not allowed for %s", kind.ID)
		}
		if h.Check == "recover/1" {
			alt, err := h.Owner.Offer(h.With["use"])
			if err != nil {
				return err
			}
			if alt.Port.Dir != "give" || !gosyntax.Fits(alt.Port, end.Port) {
				return fmt.Errorf("incompatible recovery port %s", h.With["use"])
			}
			if alt.At == end.At {
				return fmt.Errorf("recursive recovery at %s", end.At.Path)
			}
			if follow := h.With["continueOn"]; follow != "" {
				allowed, ok := alt.Port.Failure(follow)
				if !ok || !allowed.MayRecover {
					return fmt.Errorf("unapproved recovery failure %s", follow)
				}
			}
			h.Recovery = alt
		}
	}
	return nil
}

func disposition(name string) bool {
	switch name {
	case "retry/1", "default/1", "recover/1", "propagate/1":
		return true
	}
	return false
}

func ordered(p *graph.Position, id, phase string) error {
	rules := p.Rules(id, phase)
	var owner *graph.Position
	var actions bool
	var ended, started map[string]string
	for i, h := range rules {
		if owner != h.Owner {
			owner = h.Owner
			actions = false
			ended = map[string]string{}
			started = map[string]string{}
		} else if rules[i-1].Order == 0 || rules[i-1].Order == h.Order {
			return fmt.Errorf("ambiguous order: %s and %s", rules[i-1].Label(p, id), h.Label(p, id))
		}
		if !disposition(h.Check) {
			if actions {
				return fmt.Errorf("%s: observation must precede actions", h.Label(p, id))
			}
			continue
		}
		actions = true
		kind := h.With["when"]
		if prior := ended[kind]; prior != "" {
			return fmt.Errorf("%s: unreachable after %s", h.Label(p, id), prior)
		}
		if h.Attempts > 0 && started[kind] != "" && started[kind] != "retry/1" {
			return fmt.Errorf("%s: retry cannot follow recovery", h.Label(p, id))
		}
		started[kind] = h.Check
		if h.Attempts == 0 && h.With["continueOn"] == "" {
			ended[kind] = h.ID
		}
	}
	return nil
}

// Walk an actual forward chain, not every occurrence of the same version.
// A retry on either side of a forwarding boundary counts for this call.
func checkRoute(end graph.Endpoint, action graph.Hook) error {
	mayReplace := action.Check == "recover/1" || action.Check == "default/1"
	kind := action.With["when"]
	public, _ := end.Port.Failure(kind)
	where := action.Label(end.At, end.Port.ID)
	seen := map[string]bool{}
	var retry graph.Hook
	var from string
	for end.At != nil {
		p, id := end.At, end.Port.ID
		label := p.Path + "." + id
		if seen[label] {
			return fmt.Errorf("%s: forwarding cycle", label)
		}
		seen[label] = true
		if mayReplace && end.Port.Dir == "give" {
			f, ok := end.Port.Failure(kind)
			if !ok || !f.MayRecover || public.Code != f.Code {
				return fmt.Errorf("%s: no matching recovery permission at %s", where, label)
			}
		}
		for _, h := range p.Rules(id, "on_failure") {
			if h.Attempts == 0 {
				continue
			}
			if from != "" {
				return fmt.Errorf("conflicting automatic retries: %s and %s", from, h.Label(p, id))
			}
			retry, from = h, h.Label(p, id)
		}
		if from != "" && end.Port.Dir == "give" {
			f, ok := end.Port.Failure(retry.With["when"])
			if !ok || !f.RepeatSafe || f.MaxAttempts < retry.Attempts {
				return fmt.Errorf("%s: no repeat permission at %s", from, label)
			}
		}
		if p.Go != "" && end.Port.Dir == "give" {
			return nil
		}
		end = p.Routes[id]
	}
	return fmt.Errorf("unresolved policy path %s", where)
}

func checkRuntime(p *graph.Position) error {
	for _, port := range p.Interface() {
		if port.Dir != "give" {
			continue
		}
		for _, phase := range []string{"before", "after", "on_failure"} {
			if err := ordered(p, port.ID, phase); err != nil {
				return err
			}
		}
		for _, h := range p.Rules(port.ID, "on_failure") {
			if h.Recovery.At != nil {
				if err := recoveryCycle(p, port.ID, map[string]bool{}); err != nil {
					return err
				}
			}
			if h.Attempts > 0 || h.Check == "recover/1" || h.Check == "default/1" {
				if err := checkRoute(graph.Endpoint{At: p, Port: port}, h); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Recovery adds an ordinary directed dependency. Detect cycles before
// importing a recovery package or generating a recursive call.
func recoveryCycle(p *graph.Position, id string, active map[string]bool) error {
	key := p.Path + "." + id
	if active[key] {
		return fmt.Errorf("recursive recovery through %s", key)
	}
	active[key] = true
	defer delete(active, key)
	if to := p.Routes[id]; to.At != nil {
		if err := recoveryCycle(to.At, to.Port.ID, active); err != nil {
			return err
		}
	}
	for _, h := range p.Rules(id, "on_failure") {
		if to := h.Recovery; to.At != nil {
			if err := recoveryCycle(to.At, to.Port.ID, active); err != nil {
				return fmt.Errorf("%s: %w", h.Label(p, id), err)
			}
		}
	}
	return nil
}
