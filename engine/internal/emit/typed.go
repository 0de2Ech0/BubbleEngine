package emit

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path"
	"strconv"
	"strings"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

// Only rebuild syntax we understand. The Go compiler checks the actual
// declaration (including aliases) against this function type in the pinned
// module. No SDK export data or source is taken from the editing directory.
type signature struct{ in, out []string }

func (f *goFile) signature(port boundary.Port) (signature, error) {
	var sig signature
	expr, err := parser.ParseExpr(port.Sig)
	fn, ok := expr.(*ast.FuncType)
	if err != nil || !ok || fn.TypeParams != nil {
		return sig, fmt.Errorf("unsupported wired signature %q", port.Sig)
	}
	used := map[string]bool{}
	var name func(ast.Expr) string
	name = func(e ast.Expr) string {
		switch t := e.(type) {
		case *ast.Ident:
			if _, ok := types.Universe.Lookup(t.Name).(*types.TypeName); ok && t.Name != "any" && t.Name != "comparable" {
				return t.Name
			}
		case *ast.SelectorExpr:
			if id, ok := t.X.(*ast.Ident); ok && token.IsExported(t.Sel.Name) && model.SafeName(port.Imports[id.Name]) {
				used[id.Name] = true
				return f.use(port.Imports[id.Name]) + "." + t.Sel.Name
			}
		case *ast.ArrayType:
			if n := name(t.Elt); n != "" && t.Len == nil {
				return "[]" + n
			}
		case *ast.StarExpr:
			if n := name(t.X); n != "" {
				return "*" + n
			}
		case *ast.MapType:
			if k, v := name(t.Key), name(t.Value); k == "string" && (v == "int" || v == "string") {
				return "map[" + k + "]" + v
			}
		}
		return ""
	}
	fields := func(list *ast.FieldList, dest *[]string) error {
		if list == nil {
			return nil
		}
		for _, field := range list.List {
			n := name(field.Type)
			if len(field.Names) > 0 || n == "" {
				return fmt.Errorf("unsupported wired signature %q: use unnamed arguments, exported types and explicit imports", port.Sig)
			}
			*dest = append(*dest, n)
		}
		return nil
	}
	if err := fields(fn.Params, &sig.in); err != nil {
		return sig, err
	}
	if err := fields(fn.Results, &sig.out); err != nil {
		return sig, err
	}
	if len(used) != len(port.Imports) {
		return sig, fmt.Errorf("unused type imports for %s", port.ID)
	}
	return sig, nil
}

func names(prefix string, n int) []string {
	args := make([]string, n)
	for i := range args {
		args[i] = prefix + strconv.Itoa(i)
	}
	return args
}

func (s signature) returns() string {
	if len(s.out) == 0 {
		return ""
	}
	return " (" + strings.Join(s.out, ",") + ")"
}

func (f *goFile) forward(p *graph.Position, port boundary.Port, target string) error {
	return f.relay(p, port, target, nil)
}

func (f *goFile) relay(p *graph.Position, port boundary.Port, target string, trace *DebugShell) error {
	sig, err := f.signature(port)
	if err != nil {
		return err
	}
	args := names("a", len(sig.in))
	if len(args) == 1 && sig.in[0] == "int" {
		args[0] = "input"
	}
	params := make([]string, len(args))
	for i, n := range args {
		params[i] = n + " " + sig.in[i]
	}
	fmt.Fprintf(&f.body, "func %s(%s)%s {\n", port.ID, strings.Join(params, ","), sig.returns())
	call := target + "(" + strings.Join(args, ",") + ")"
	before, after, failed := p.Rules(port.ID, "before"), p.Rules(port.ID, "after"), p.Rules(port.ID, "on_failure")
	if len(before)+len(after)+len(failed) > 0 && (trace == nil || !trace.raw) {
		return f.guarded(p, port, sig, args, call, before, after, failed, trace)
	}
	if trace.tracing() && port.Dir == "give" {
		f.directCall(p, port, sig, args, call)
		return nil
	}
	if len(sig.out) > 0 {
		f.body.WriteString("return ")
	}
	fmt.Fprintln(&f.body, call+"\n}")
	return nil
}

// Call the actual offer exactly once. Application code constructs typed
// values and classifies domain errors. The judge never receives callbacks.
func (v *View) observationTest(f *goFile, p *graph.Position, h graph.Hook, port boundary.Port, label string) error {
	sig, err := (&goFile{}).signature(port)
	if err != nil {
		return err
	}
	if len(sig.in) == 0 || len(sig.out) == 0 {
		return fmt.Errorf("%s: an observation needs at least one input and result", label)
	}
	if err := v.grant(p, h.Checker); err != nil {
		return err
	}
	probe := f.use(path.Join(v.Module, h.ProbeAt.Dir))
	judge := f.use(path.Join(v.Module, h.Checker.Dir))
	args, results := names("a", len(sig.in)), names("r", len(sig.out))
	fmt.Fprintf(&f.body, "%s:=%s.Input(%d)\n", strings.Join(args, ","), probe, h.Input)
	fmt.Fprintf(&f.body, "%s:=%s(%s)\n", strings.Join(results, ","), port.ID, strings.Join(args, ","))
	fmt.Fprintf(&f.body, "facts,problem:=%s.Observe(%s)\n", probe, strings.Join(append(args, results...), ","))
	fmt.Fprintf(&f.body, "if problem!=nil{t.Fatalf(%q,problem)}\n", label+" observation failed: %v")
	fmt.Fprintf(&f.body, "accepted,err:=%s.Verify(%d,facts,%d)\n", judge, h.Input, h.Want)
	fmt.Fprintf(&f.body, "if err!=nil{t.Fatalf(%q,err)}\n", label+" checker error: %v")
	fmt.Fprintf(&f.body, "if !accepted{t.Fatalf(%q,%d,facts)}\n}\n", label+" rejected: expected %d, observed %v", h.Want)
	return nil
}
