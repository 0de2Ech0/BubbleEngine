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

// One generator frame per relay. The ordinary and diagnostic projections
// share the same rule order, return values and failure matching.
type guardedCall struct {
	*goFile
	at                 *graph.Position
	port               boundary.Port
	sig                signature
	args, values, zero []string
	trace              *DebugShell
	attempt            string
	checkReplacement   bool
}

func (g *guardedCall) line(pattern string, params ...any) {
	fmt.Fprintf(&g.body, pattern+"\n", params...)
}

func returned(out []string, err string) string {
	return "return " + strings.Join(append(slices.Clone(out), err), ",")
}

func zeroValues(types []string) []string {
	zero := make([]string, len(types))
	for i, t := range types {
		switch t {
		case "int":
			zero[i] = "0"
		case "bool":
			zero[i] = "false"
		default:
			zero[i] = "*new(" + t + ")"
		}
	}
	return zero
}

// Every retry runs before checks again. Check a replacement against the
// skipped inner postconditions before returning to the caller's own rules.
func (f *goFile) guarded(p *graph.Position, port boundary.Port, sig signature, args []string, call string, before, after, failed []graph.Hook, trace *DebugShell) error {
	last := len(sig.out) - 1
	if last < 0 || sig.out[last] != "error" {
		return fmt.Errorf("runtime check requires a final error result")
	}
	inner := replacementChecks(p, port.ID, failed)
	g := guardedCall{
		goFile: f, at: p, port: port, sig: sig, args: args,
		values: names("r", last), zero: zeroValues(sig.out[:last]),
		trace: trace, attempt: "1", checkReplacement: len(inner) > 0,
	}
	if last == 1 {
		g.values[0] = "value"
	}
	loop := slices.ContainsFunc(failed, func(h graph.Hook) bool { return h.Attempts > 0 })
	if loop {
		g.attempt = "attempt"
		g.line("for attempt:=1; ;attempt++ {")
	}
	if g.checkReplacement {
		g.line("replaced:=false")
	}
	if err := g.checkAll(before); err != nil {
		return err
	}
	g.invoke(call)
	if err := g.failures(failed); err != nil {
		return err
	}
	g.line("if err!=nil{%s}", returned(g.values, "err"))
	if g.checkReplacement {
		g.line("if replaced{")
		if err := g.checkAll(inner); err != nil {
			return err
		}
		g.line("}")
	}
	if err := g.checkAll(after); err != nil {
		return err
	}
	g.line("%s", returned(g.values, "nil"))
	if loop {
		g.line("}")
	}
	g.line("}")
	return nil
}

func (g *guardedCall) invoke(call string) {
	trace := g.trace.tracing() && g.port.Dir == "give"
	if trace {
		g.debugStart(g.port, g.args, g.attempt)
	}
	g.line("%s:=%s", strings.Join(append(slices.Clone(g.values), "err"), ","), call)
	if trace {
		g.debugResult(g.at, g.port, g.values, "err", g.attempt)
	}
}

func ruleLabel(h graph.Hook) string {
	end, _ := h.Owner.Offer(h.Target) // resolved when attached
	return h.Label(end.At, end.Port.ID)
}

func (g *guardedCall) event(h graph.Hook, reason string) {
	if g.trace.tracing() {
		g.line("beDebugRule(%s,%q)", debugRule(h, g.attempt), reason)
	} else if h.ProbeAt != nil {
		pkg := path.Join(g.module, h.ProbeAt.Dir)
		if g.trace != nil {
			g.trace.projection(pkg, "Observe")
		}
		probe := g.use(pkg)
		g.line("%s.Observe(%s,%q,%q)", probe, g.attempt, ruleLabel(h), reason)
	}
}

func (g *guardedCall) checkAll(rules []graph.Hook) error {
	for _, h := range rules {
		if h.Check == "observe/1" {
			g.event(h, h.Phase)
			continue
		}
		if err := g.minimum(h); err != nil {
			return err
		}
	}
	return nil
}

func (g *guardedCall) minimum(h graph.Hook) error {
	method, input, types, rejected := "Before", g.args, g.sig.in, g.zero
	if h.Phase == "after" {
		method, input, types, rejected = "After", g.values, g.sig.out[:len(g.values)], g.values
	}
	expr := ""
	if h.ProbeAt != nil {
		pkg := path.Join(g.module, h.ProbeAt.Dir)
		observed := g.args
		if g.trace != nil {
			g.trace.projection(pkg, method)
		}
		if method == "After" {
			observed = append(slices.Clone(g.args), g.values...)
		}
		g.line("{observed:=%s.%s(%s)", g.use(pkg), method, strings.Join(observed, ","))
		expr = "observed"
	} else if len(types) > 0 && types[0] == "int" {
		expr = input[0]
	} else {
		return fmt.Errorf("%s: minimum requires int or a fixed observation", ruleLabel(h))
	}
	msg := ruleLabel(h) + " minimum %d, got %d"
	why := fmt.Sprintf("%s.Errorf(%q,%d,%s)", g.use("fmt"), msg, h.Want, expr)
	if !g.trace.tracing() {
		g.line("if %s < %d {%s}", expr, h.Want, returned(rejected, why))
	} else {
		g.line("if beDebugRejected(%s,%s,%d,%s < %d) {%s}", debugRule(h, g.attempt), expr, h.Want, expr, h.Want, returned(rejected, why))
	}
	if h.ProbeAt != nil {
		g.line("}")
	}
	return nil
}

// Match only a direct public failure. Never search an error chain for
// a previous layer's permission to act. Keep both causes on a miss.
func (g *guardedCall) failures(failed []graph.Hook) error {
	for len(failed) > 0 {
		n := 1
		for n < len(failed) && failed[n].Owner == failed[0].Owner {
			n++
		}
		g.line("if err!=nil{")
		if slices.ContainsFunc(failed[:n], func(h graph.Hook) bool { return h.With["when"] != "" }) {
			g.line("original:=err")
		}
		for _, h := range failed[:n] {
			if err := g.respond(h, n == len(failed)); err != nil {
				return err
			}
		}
		g.line("}")
		failed = failed[n:]
	}
	return nil
}

func (g *guardedCall) code(q boundary.Port, kind string) string {
	failure, _ := q.Failure(kind)
	return g.failureCode(g.at, failure.Code)
}

func (g *guardedCall) markReplacement() {
	if g.checkReplacement {
		g.line("replaced=true")
	}
}

func (g *guardedCall) respond(h graph.Hook, outermost bool) error {
	switch h.Check {
	case "observe/1":
		g.event(h, "on_failure")
		return nil
	case "cause/1":
		if g.trace.tracing() {
			g.event(h, "wrap")
		}
		g.line("err=%s.Errorf(%q,err)", g.use("fmt"), ruleLabel(h)+": %w")
		return nil
	}
	g.line("if err!=nil && original==%s{", g.code(g.port, h.With["when"]))
	switch h.Check {
	case "retry/1":
		g.line("if attempt<%d{", h.Attempts)
		g.event(h, "retry")
		g.line("continue\n}")
	case "default/1":
		if len(g.values) != 1 || g.sig.out[0] != "int" {
			return fmt.Errorf("%s: default requires one int result", ruleLabel(h))
		}
		g.event(h, "default")
		g.line("value,err=%d,nil", h.Want)
		g.markReplacement()
	case "propagate/1":
		g.event(h, "propagate")
		if outermost {
			g.line("%s", returned(g.values, "err"))
		}
	case "recover/1":
		g.recoverFrom(h)
	}
	g.line("}")
	return nil
}

func (g *guardedCall) recoverFrom(h graph.Hook) {
	g.event(h, "recover")
	endpoint := h.Recovery
	var provider string
	if g.trace == nil {
		provider = g.use(path.Join(g.module, endpoint.At.Dir)) + "." + endpoint.Port.ID
	} else {
		provider = g.trace.stub(endpoint.At.Path+"."+endpoint.Port.ID, endpoint, endpoint.Port)
	}
	result := names("cached", len(g.values))
	g.line("%s:=%s(%s)", strings.Join(append(slices.Clone(result), "problem"), ","), provider, strings.Join(g.args, ","))
	g.line("if problem==nil{")
	if g.trace.tracing() {
		g.event(h, "recovered")
	}
	g.markReplacement()
	g.line("%s=%s", strings.Join(append(slices.Clone(g.values), "err"), ","), strings.Join(append(result, "nil"), ","))
	g.line("}else{")
	if g.trace.tracing() {
		g.event(h, "recovery-failed")
	}
	g.line("err=%s.Join(err,%s.Errorf(%q,problem))", g.use("errors"), g.use("fmt"), ruleLabel(h)+": %w")
	// Only an explicitly approved outcome can keep matching this
	// holder's original condition after a failed recovery.
	if next := h.With["continueOn"]; next != "" {
		g.line("if problem!=%s{original=nil}", g.code(endpoint.Port, next))
	}
	g.line("}")
}

func (f *goFile) failureCode(p *graph.Position, code string) string {
	i := strings.LastIndexByte(code, '.')
	if code[:i] == path.Join(f.module, p.Dir) {
		return code[i+1:]
	}
	return f.use(code[:i]) + code[i:]
}
