package emit

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/graph"
)

// The inner wrappers already check ordinary successes. A replacement
// made outside them must satisfy the same terms, from provider out.
func replacementChecks(p *graph.Position, id string, failures []graph.Hook) []graph.Hook {
	if !slices.ContainsFunc(failures, func(h graph.Hook) bool {
		return h.Check == "default/1" || h.Check == "recover/1"
	}) {
		return nil
	}
	var inner []graph.Hook
	for to := p.Routes[id]; to.At != nil; to = to.At.Routes[to.Port.ID] {
		inner = append(to.At.Rules(to.Port.ID, "after"), inner...)
	}
	return inner
}

// Generate an ordinary function. Everything needed by a repeated call,
// including the counter, lives in its own frame.
func (f *goFile) guarded(p *graph.Position, port boundary.Port, sig signature, args []string, call string, before, after, failed []graph.Hook) error {
	last := len(sig.out) - 1
	if last < 0 || sig.out[last] != "error" {
		return fmt.Errorf("runtime check requires a final error result")
	}
	values := names("r", last)
	if last == 1 {
		values[0] = "value"
	}
	zero := make([]string, last)
	for i, t := range sig.out[:last] {
		switch t {
		case "int":
			zero[i] = "0"
		case "bool":
			zero[i] = "false"
		default:
			zero[i] = "*new(" + t + ")"
		}
	}
	ret := func(out []string, err string) string {
		return "return " + strings.Join(append(slices.Clone(out), err), ",")
	}
	line := func(pattern string, params ...any) { fmt.Fprintf(&f.body, pattern+"\n", params...) }
	loop := slices.ContainsFunc(failed, func(h graph.Hook) bool { return h.Attempts > 0 })
	attempt := "1"
	if loop {
		attempt = "attempt"
		line("for attempt:=1; ;attempt++ {")
	}
	inner := replacementChecks(p, port.ID, failed)
	if len(inner) != 0 {
		line("replaced:=false")
	}
	markReplacement := func() {
		if len(inner) != 0 {
			line("replaced=true")
		}
	}
	labelOf := func(h graph.Hook) string {
		end, _ := h.Owner.Offer(h.Target) // resolved when attached
		return h.Label(end.At, end.Port.ID)
	}
	probe := func(h graph.Hook) string { return f.use(path.Join(f.module, h.ProbeAt.Dir)) }
	event := func(h graph.Hook, reason string) {
		if h.ProbeAt != nil {
			line("%s.Observe(%s,%q,%q)", probe(h), attempt, labelOf(h), reason)
		}
	}
	check := func(h graph.Hook) error {
		if h.Check == "observe/1" {
			event(h, h.Phase)
			return nil
		}
		method, input, types, rejected := "Before", args, sig.in, zero
		if h.Phase == "after" {
			method, input, types, rejected = "After", values, sig.out[:last], values
		}
		expr := ""
		if h.ProbeAt != nil {
			observed := args
			if method == "After" {
				observed = append(slices.Clone(args), values...)
			}
			line("{observed:=%s.%s(%s)", probe(h), method, strings.Join(observed, ","))
			expr = "observed"
		} else if len(types) > 0 && types[0] == "int" {
			expr = input[0]
		} else {
			return fmt.Errorf("%s: minimum requires int or a fixed observation", labelOf(h))
		}
		msg := labelOf(h) + " minimum %d, got %d"
		why := fmt.Sprintf("%s.Errorf(%q,%d,%s)", f.use("fmt"), msg, h.Want, expr)
		line("if %s < %d {%s}", expr, h.Want, ret(rejected, why))
		if h.ProbeAt != nil {
			line("}")
		}
		return nil
	}
	for _, h := range before {
		if err := check(h); err != nil {
			return err
		}
	}
	line("%s:=%s", strings.Join(append(slices.Clone(values), "err"), ","), call)

	// Match only a direct public failure. Never search an error chain for
	// a previous layer's permission to act. Keep both causes on a miss.
	code := func(q boundary.Port, kind string) string {
		failure, _ := q.Failure(kind)
		i := strings.LastIndexByte(failure.Code, '.')
		if failure.Code[:i] == path.Join(f.module, p.Dir) {
			return failure.Code[i+1:]
		}
		return f.use(failure.Code[:i]) + failure.Code[i:]
	}
	for len(failed) > 0 {
		n := 1
		for n < len(failed) && failed[n].Owner == failed[0].Owner {
			n++
		}
		line("if err!=nil{")
		if slices.ContainsFunc(failed[:n], func(h graph.Hook) bool { return h.With["when"] != "" }) {
			line("original:=err")
		}
		for _, h := range failed[:n] {
			label := labelOf(h)
			switch h.Check {
			case "observe/1":
				event(h, "on_failure")
				continue
			case "cause/1":
				line("err=%s.Errorf(%q,err)", f.use("fmt"), label+": %w")
				continue
			}
			line("if err!=nil && original==%s{", code(port, h.With["when"]))
			switch h.Check {
			case "retry/1":
				line("if attempt<%d{", h.Attempts)
				event(h, "retry")
				line("continue\n}")
			case "default/1":
				if last != 1 || sig.out[0] != "int" {
					return fmt.Errorf("%s: default requires one int result", label)
				}
				event(h, "default")
				line("value,err=%d,nil", h.Want)
				markReplacement()
			case "propagate/1":
				event(h, "propagate")
				if n == len(failed) {
					line("%s", ret(values, "err"))
				}
			case "recover/1":
				event(h, "recover")
				endpoint := h.Recovery
				pkg := f.use(path.Join(f.module, endpoint.At.Dir))
				result := names("cached", last)
				line("%s:=%s.%s(%s)", strings.Join(append(slices.Clone(result), "problem"), ","), pkg, endpoint.Port.ID, strings.Join(args, ","))
				line("if problem==nil{")
				markReplacement()
				line("%s=%s", strings.Join(append(slices.Clone(values), "err"), ","), strings.Join(append(result, "nil"), ","))
				line("}else{")
				line("err=%s.Join(err,%s.Errorf(%q,problem))", f.use("errors"), f.use("fmt"), label+": %w")
				// Propagate the joined failure to the next holder's observers.
				// Only an explicitly approved outcome can keep matching this
				// holder's original condition after a failed recovery.
				if next := h.With["continueOn"]; next != "" {
					line("if problem!=%s{original=nil}", code(endpoint.Port, next))
				}
				line("}")
			}
			line("}")
		}
		line("}")
		failed = failed[n:]
	}
	line("if err!=nil{%s}", ret(values, "err"))
	if len(inner) != 0 {
		line("if replaced{")
		for _, h := range inner {
			if err := check(h); err != nil {
				return err
			}
		}
		line("}")
	}
	for _, h := range after {
		if err := check(h); err != nil {
			return err
		}
	}
	line("%s", ret(values, "nil"))
	if loop {
		line("}")
	}
	line("}")
	return nil
}
