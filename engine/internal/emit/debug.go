package emit

import (
	"fmt"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/gosyntax"
	"example.org/bubbleengine/internal/graph"
)

// DebugShell is a disposable set of wrappers. It is never added to View.
// Stubs sever outgoing calls, including recovery. Projection functions used
// in predicates still have to be supplied by the isolated project's builder.
type DebugShell struct {
	Source      []byte
	Stubs       []Stub
	Projections map[string][]string
	Direct      bool
	raw, bench  bool
	Codes       map[string]string
}

// Stub describes the concrete endpoint, not just the local function name.
type Stub struct {
	Name      string            `json:"name"`
	Provider  string            `json:"provider"`
	Signature string            `json:"signature"`
	Values    int               `json:"values"`
	Error     bool              `json:"error"`
	Failures  []string          `json:"failures,omitempty"`
	Fixed     []string          `json:"-"`
	Codes     map[string]string `json:"-"`
	port      boundary.Port
	endpoint  graph.Endpoint
	inputs    string
}

func (s *DebugShell) projection(pkg, method string) {
	if !slices.Contains(s.Projections[pkg], method) {
		s.Projections[pkg] = append(s.Projections[pkg], method)
	}
}

func (s *DebugShell) stub(name string, end graph.Endpoint, port boundary.Port) string {
	for i, stub := range s.Stubs {
		if stub.Name == name {
			return fmt.Sprintf("beDebugStub%d", i)
		}
	}
	id := len(s.Stubs)
	s.Stubs = append(s.Stubs, Stub{Name: name, Provider: end.At.Path + "." + end.Port.ID, Signature: port.Sig, port: port, endpoint: end})
	return fmt.Sprintf("beDebugStub%d", id)
}

// Debug uses the ordinary relay and contract generator with an opt-in trace
// sink. The normal generator never references a helper or a debug import.
func Debug(v View, p *graph.Position, entry string, raw bool, keep map[string]bool) (DebugShell, error) {
	return isolate(v, p, entry, raw, keep, false)
}

// Benchmark keeps the same isolation boundary and contract generator.
// Only the stub destinations and trace sink differ.
func Benchmark(v View, p *graph.Position, entry string, raw bool, keep map[string]bool) (DebugShell, error) {
	return isolate(v, p, entry, raw, keep, true)
}

func (s *DebugShell) tracing() bool { return s != nil && !s.bench }

func isolate(v View, p *graph.Position, entry string, raw bool, keep map[string]bool, bench bool) (DebugShell, error) {
	s := DebugShell{raw: raw, bench: bench, Projections: map[string][]string{}, Direct: true}
	f := goFile{pkg: p.Go, module: v.Module}
	var offer boundary.Port
	for _, q := range p.Interface() {
		if keep != nil && !keep[q.ID] {
			continue
		}
		q.Sig = gosyntax.Canonical(q.Sig)
		if q.ID == entry {
			offer = q
			s.Direct = q.Impl == "" || q.Impl == q.ID
		}
		if err := s.connect(&f, p, q); err != nil {
			return s, fmt.Errorf("%s.%s: %w", p.Path, q.ID, err)
		}
	}
	for i := range s.Stubs {
		if err := f.debugStub(p, i, &s.Stubs[i], bench); err != nil {
			return s, err
		}
	}
	if bench {
		s.Codes = f.benchCodes(p, offer, "beDebugEntry")
	} else {
		f.body.WriteString("func beDebugDestinations()map[string][]any{return map[string][]any{\n")
		for _, stub := range s.Stubs {
			fmt.Fprintf(&f.body, "%q:{%s},\n", stub.Name, stub.inputs)
		}
		f.body.WriteString("}}\n")
		fmt.Fprintf(&f.body, "func beDebugKinds() []beDebugFailure{return %s}\n", f.debugFailures(p, offer))
	}
	var err error
	s.Source, err = f.bytes()
	return s, err
}

// A need terminates at a typed stub. A give either names native code
// directly or uses exactly the same relay as a regular Go export.
func (s *DebugShell) connect(f *goFile, p *graph.Position, q boundary.Port) error {
	target := q.Impl
	if q.Dir == "need" {
		endpoint, err := route(p.Routes[q.ID])
		if err != nil {
			return err
		}
		target = s.stub(q.ID, endpoint, q)
	} else if target == "" || target == q.ID {
		return nil
	}
	return f.relay(p, q, target, s)
}

func debugRule(h graph.Hook, attempt string) string {
	end, _ := h.Owner.Offer(h.Target)
	return fmt.Sprintf("%q,%q,%q,%q,%q,%s", end.At.Path+"."+end.Port.ID, h.Owner.Path, h.ID, h.Check, h.Phase, attempt)
}

// Public categories are validated constants. Never match error strings or
// traverse a joined error looking for authority to take an action.
func (f *goFile) debugFailures(p *graph.Position, q boundary.Port) string {
	if len(q.Failures) == 0 {
		return "nil"
	}
	var b strings.Builder
	b.WriteString("[]beDebugFailure{")
	for _, failure := range q.Failures {
		fmt.Fprintf(&b, "{%q,%s},", failure.ID, f.failureCode(p, failure.Code))
	}
	b.WriteString("}")
	return b.String()
}

// Keep failure values typed. No generated code compares error text.
func (f *goFile) benchCodes(p *graph.Position, q boundary.Port, prefix string) map[string]string {
	codes := map[string]string{}
	for i, k := range q.Failures {
		name := fmt.Sprintf("%sCode%d", prefix, i)
		fmt.Fprintf(&f.body, "var %s error = %s\n", name, f.failureCode(p, k.Code))
		codes[k.ID] = name
	}
	return codes
}

func (f *goFile) debugStub(p *graph.Position, i int, s *Stub, bench bool) error {
	sig, err := f.signature(s.port)
	if err != nil {
		return err
	}
	args := names("a", len(sig.in))
	params := make([]string, len(args))
	for n, id := range args {
		params[n] = id + " " + sig.in[n]
	}
	s.Values = len(sig.out)
	if s.Values > 0 && sig.out[s.Values-1] == "error" {
		s.Values--
		s.Error = true
	}
	for _, failure := range s.endpoint.Port.Failures {
		s.Failures = append(s.Failures, failure.ID)
	}
	if bench {
		prefix := fmt.Sprintf("beDebugFixed%d_", i)
		s.Codes = f.benchCodes(p, s.endpoint.Port, prefix)
		s.Fixed = names(prefix, len(sig.out))
		for n, id := range s.Fixed {
			fmt.Fprintf(&f.body, "var %s %s\n", id, sig.out[n])
		}
	}
	fmt.Fprintf(&f.body, "func beDebugStub%d(%s)%s{\n", i, strings.Join(params, ","), sig.returns())
	if bench {
		fmt.Fprintln(&f.body, "return "+strings.Join(s.Fixed, ",")+"\n}")
		s.endpoint = graph.Endpoint{}
		s.port = boundary.Port{}
		return nil
	}
	values := names("v", s.Values)
	ptrs := make([]string, s.Values)
	dest := make([]string, s.Values)
	for n, id := range values {
		if sig.out[n] == "error" {
			return fmt.Errorf("%s: a stub error must be the final result", s.Name)
		}
		fmt.Fprintf(&f.body, "var %s %s\n", id, sig.out[n])
		ptrs[n] = "&" + id
		dest[n] = "new(" + sig.out[n] + ")"
	}
	s.inputs = strings.Join(dest, ",")
	if s.Error {
		f.body.WriteString("err:=")
		values = append(values, "err")
	}
	fmt.Fprintf(&f.body, "beDebugStub(%q,[]any{%s},[]any{%s},%s)\n", s.Name, strings.Join(args, ","), strings.Join(ptrs, ","), f.debugFailures(p, s.endpoint.Port))
	fmt.Fprintln(&f.body, "return "+strings.Join(values, ",")+"\n}")
	// No live graph pointers are needed by the runner.
	s.endpoint = graph.Endpoint{}
	s.port = boundary.Port{}
	return nil
}

func (f *goFile) debugStart(q boundary.Port, args []string, attempt string) {
	fmt.Fprintf(&f.body, "beDebugStart(%q,%s,[]any{%s})\n", q.ID, attempt, strings.Join(args, ","))
}

func (f *goFile) debugResult(p *graph.Position, q boundary.Port, values []string, problem, attempt string) {
	fmt.Fprintf(&f.body, "beDebugResult(%q,%s,[]any{%s},%s,%s)\n", q.ID, attempt, strings.Join(values, ","), problem, f.debugFailures(p, q))
}

func (f *goFile) directCall(p *graph.Position, q boundary.Port, sig signature, args []string, call string) {
	out := names("v", len(sig.out))
	f.debugStart(q, args, "1")
	if len(out) > 0 {
		f.body.WriteString(strings.Join(out, ",") + ":=")
	}
	fmt.Fprintln(&f.body, call)
	values, problem := out, "nil"
	if n := len(out); n > 0 && sig.out[n-1] == "error" {
		values, problem = out[:n-1], out[n-1]
	}
	f.debugResult(p, q, values, problem, "1")
	fmt.Fprintln(&f.body, "return "+strings.Join(out, ",")+"\n}")
}
