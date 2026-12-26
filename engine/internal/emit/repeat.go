package emit

import (
	"fmt"
	"go/ast"
	"go/constant"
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

// A code denotes an exported, immutable local constant. A wrapped or
// joined error never has that concrete value. The generated program
// therefore needs neither text matching nor a traversal of private causes.
func (u *universe) failureCodes(q boundary.Port) error {
	seen := map[string]string{}
	for _, f := range q.Failures {
		i := strings.LastIndexByte(f.Code, '.')
		if i < 1 || !token.IsIdentifier(f.Code[i+1:]) || !token.IsExported(f.Code[i+1:]) ||
			!model.SafeName(f.Code[:i]) || !strings.HasPrefix(f.Code[:i], u.view.Module+"/") {
			return fmt.Errorf("invalid failure code %q", f.Code)
		}
		pkg, err := u.Import(f.Code[:i])
		if err != nil {
			return err
		}
		c, ok := pkg.Scope().Lookup(f.Code[i+1:]).(*types.Const)
		if !ok || !c.Exported() || c.Val().Kind() != constant.Int && c.Val().Kind() != constant.String ||
			!types.AssignableTo(c.Type(), types.Universe.Lookup("error").Type()) {
			return fmt.Errorf("%s must be a typed public error constant", f.Code)
		}
		typ, ok := types.Unalias(c.Type()).(*types.Named)
		if !ok {
			return fmt.Errorf("%s: unresolved error type", f.Code)
		}
		if methods := types.NewMethodSet(typ); methods.Len() != 1 || methods.At(0).Obj().Name() != "Error" {
			return fmt.Errorf("%s: failure code must only implement Error", f.Code)
		}
		key := typ.String() + "=" + c.Val().ExactString()
		if prior := seen[key]; prior != "" {
			return fmt.Errorf("ambiguous failure codes %s and %s", prior, f.Code)
		}
		seen[key] = f.Code
	}
	return nil
}

// Follow type aliases through actual declarations, including private fields.
// A type parameter or an unresolved import cannot serve as a value proof.
func valueType(t types.Type, at string, active map[types.Type]bool) error {
	t = types.Unalias(t)
	if active[t] {
		return fmt.Errorf("%s: recursive type", at)
	}
	active[t] = true
	defer delete(active, t)
	switch x := t.(type) {
	case *types.Named:
		if x.TypeArgs().Len() != 0 {
			break
		}
		return valueType(x.Underlying(), at, active)
	case *types.Basic:
		if x.Kind() != types.Invalid && x.Kind() != types.UnsafePointer {
			return nil
		}
	case *types.Array:
		return valueType(x.Elem(), at+"[]", active)
	case *types.Struct:
		for i := 0; i < x.NumFields(); i++ {
			f := x.Field(i)
			if err := valueType(f.Type(), at+"."+f.Name(), active); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("%s: mutable or unknown value %s", at, t)
}

func (u *universe) repeatable(end graph.Endpoint, when string) error {
	public, _ := end.Port.Failure(when)
	for end.At.Go == "" || end.Port.Dir == "need" {
		end = end.At.Routes[end.Port.ID] // already checked by policy
		if end.At == nil {
			return fmt.Errorf("unknown retry path")
		}
		if end.Port.Dir == "give" {
			other, _ := end.Port.Failure(when)
			if other.Code != public.Code {
				return fmt.Errorf("different retry category at %s.%s", end.At.Path, end.Port.ID)
			}
		}
	}
	p := end.At
	pkg, err := u.Import(path.Join(u.view.Module, p.Dir))
	if err != nil {
		return err
	}
	name := end.Port.Impl
	if name == "" {
		name = end.Port.ID
	}
	fn, ok := pkg.Scope().Lookup(name).(*types.Func)
	if !ok {
		return fmt.Errorf("cannot identify %s", name)
	}
	args := fn.Type().(*types.Signature).Params()
	for i := 0; i < args.Len(); i++ {
		typ := args.At(i).Type()
		if err := valueType(typ, types.TypeString(typ, func(*types.Package) string { return "" }), map[types.Type]bool{}); err != nil {
			return err
		}
	}
	// The permission to repeat does not itself establish what the
	// implementation does.
	if kind, why := u.localEffect(p); kind == "unknown" {
		return fmt.Errorf("%s.%s: cannot repeat: %s", p.Path, end.Port.ID, why)
	}
	return nil
}

// A statement call in Go can discard a return value. Refuse an observer
// which would get a vote or report a failure that nobody handles.
func (u *universe) diagnostic(probe *graph.Position) bool {
	pkg, err := u.Import(path.Join(u.view.Module, probe.Dir))
	if err != nil {
		return false
	}
	fn, ok := pkg.Scope().Lookup("Observe").(*types.Func)
	if !ok {
		return false
	}
	sig := fn.Type().(*types.Signature)
	if sig.TypeParams().Len() != 0 || sig.Variadic() || sig.Results().Len() != 0 || sig.Params().Len() != 3 {
		return false
	}
	for i, t := range []types.BasicKind{types.Int, types.String, types.String} {
		if !types.Identical(sig.Params().At(i).Type(), types.Typ[t]) {
			return false
		}
	}
	return true
}

func (u *universe) policies(p *graph.Position) error {
	for _, h := range p.Hooks {
		if h.Timing == "run" && h.ProbeAt != nil && h.Check != "minimum/1" && !u.diagnostic(h.ProbeAt) {
			return fmt.Errorf("%s/%s on %s: expected Observe(int, string, string) with no results at %s", h.Owner.Path, h.ID, h.Target, h.ProbeAt.Ref)
		}
	}
	for _, port := range p.Interface() {
		if len(port.Failures) > 0 {
			sig, err := (&goFile{}).signature(port)
			if err != nil || len(sig.out) == 0 || sig.out[len(sig.out)-1] != "error" {
				return fmt.Errorf("%s.%s: failure declarations require final error", p.Path, port.ID)
			}
			if err := u.failureCodes(port); err != nil {
				return fmt.Errorf("%s.%s: %w", p.Path, port.ID, err)
			}
		}
		for _, h := range p.Rules(port.ID, "on_failure") {
			if h.Attempts > 0 {
				if err := u.repeatable(graph.Endpoint{At: p, Port: port}, h.With["when"]); err != nil {
					return fmt.Errorf("%s: %w", h.Label(p, port.ID), err)
				}
			}
			if h.Recovery.At != nil {
				if err := u.same(h.Label(p, port.ID), port, h.Recovery.Port, h.Recovery.At); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// LocalEffect describes hand-written production code. It is not a grant,
// a verifier sandbox or a reason to reuse a test result.
func LocalEffect(v View, p *graph.Position) (string, string) {
	u := universe{view: v}
	return u.localEffect(p)
}

func (u *universe) localEffect(p *graph.Position) (string, string) {
	if p.Go == "" || (p.Effect != "read" && p.Effect != "pure") {
		return "unknown", "no pure or read declaration"
	}
	pkg, err := u.Import(path.Join(u.view.Module, p.Dir))
	if err != nil {
		return "unknown", err.Error()
	}
	for name := range u.view.Files {
		if path.Dir(name) == p.Dir && NativeInput(name) {
			return "unknown", "native input in " + p.Dir
		}
	}
	read := ""
	seen := false
	for _, name := range model.Keys(p.Files) {
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, "vendor/") {
			continue
		}
		src := u.view.Files[path.Join(p.Dir, name)].Data
		active, err := u.view.Target.ActiveSource(name, src)
		if err != nil {
			return "unknown", err.Error()
		}
		if !active {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
		if err != nil {
			return "unknown", err.Error()
		}
		imports := map[string]string{}
		for _, spec := range f.Imports {
			dep, _ := strconv.Unquote(spec.Path.Value)
			id := path.Base(dep)
			if strings.HasPrefix(dep, u.view.Module+"/") {
				foreign, err := u.Import(dep)
				if err != nil {
					return "unknown", "unresolved import " + dep
				}
				id = foreign.Name()
			}
			if spec.Name != nil {
				id = spec.Name.Name
			}
			if id == "_" || id == "." {
				return "unknown", "implicit import"
			}
			if dep != "context" && dep != "os" && dep != "io/fs" && dep != "errors" && !strings.HasPrefix(dep, u.view.Module+"/") {
				return "unknown", "unmodeled import " + dep
			}
			imports[id] = dep
		}
		for _, decl := range f.Decls {
			if g, ok := decl.(*ast.GenDecl); ok && (g.Tok == token.IMPORT || g.Tok == token.TYPE || g.Tok == token.CONST) {
				continue
			}
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name == "init" || fn.Body == nil || fn.Type.TypeParams != nil {
				return "unknown", "state or unmodeled declaration in " + name
			}
			var obj *types.Func
			if fn.Recv == nil {
				obj, _ = pkg.Scope().Lookup(fn.Name.Name).(*types.Func)
			} else if fn.Recv.NumFields() == 1 {
				// A domain error normally has an Error method. Its receiver
				// must satisfy the same value proof as an explicit argument.
				if id, ok := fn.Recv.List[0].Type.(*ast.Ident); ok {
					if name, ok := pkg.Scope().Lookup(id.Name).(*types.TypeName); ok && valueType(name.Type(), id.Name, map[types.Type]bool{}) == nil {
						method, _, _ := types.LookupFieldOrMethod(name.Type(), false, pkg, fn.Name.Name)
						obj, _ = method.(*types.Func)
					}
				}
			}
			if obj == nil {
				return "unknown", "unresolved or mutable receiver in " + fn.Name.Name
			}
			params := obj.Type().(*types.Signature).Params()
			for i := 0; i < params.Len(); i++ {
				if err := valueType(params.At(i).Type(), params.At(i).Name(), map[types.Type]bool{}); err != nil {
					return "unknown", err.Error()
				}
			}
			if why := u.simpleBody(fn.Body, imports, pkg.Path(), &read, nil); why != "" {
				return "unknown", name + ": " + why
			}
			seen = true
		}
	}
	if !seen {
		return "unknown", "no active function"
	}
	if read != "" {
		if p.Effect != "read" {
			return "unknown", "undeclared read"
		}
		return "read", read
	}
	return "pure", "local value computation"
}

// TestEffect concerns the test driver itself. The package under test,
// test-only imports and the verification closure carry their own needs.
// Unknown covers helpers, external drivers and unmodeled harness calls.
func TestEffect(v View, p *graph.Position, file File) (string, string) {
	if file.Generated {
		return "pure", "generated assertions"
	}
	if p.Go == "" {
		return "unknown", "test without native package"
	}
	// Most test suites already exceed the modeled imports. Their full
	// bodies are checked by Render and by obligation enumeration. Only
	// resolve local objects here when they could establish a positive proof.
	f, err := parser.ParseFile(token.NewFileSet(), file.Name, file.Data, parser.ImportsOnly|parser.SkipObjectResolution)
	if err != nil || f.Name.Name != p.Go {
		return "unknown", "external or invalid test package"
	}
	imports := map[string]string{}
	for _, spec := range f.Imports {
		dep, _ := strconv.Unquote(spec.Path.Value)
		if spec.Name != nil || (dep != "testing" && dep != "os") {
			return "unknown", "unmodeled test import " + dep
		}
		imports[dep] = dep
	}
	f, err = parser.ParseFile(token.NewFileSet(), file.Name, file.Data, 0)
	if err != nil {
		return "unknown", "external or invalid test package"
	}
	u := universe{view: v}
	// Check package presence first. A test that already exceeds the
	// model need not load its entire dependency graph.
	pkg := path.Join(v.Module, p.Dir)
	if _, err := u.activeSources(pkg); err != nil {
		return "unknown", err.Error()
	}
	read := ""
	for _, decl := range f.Decls {
		if imp, ok := decl.(*ast.GenDecl); ok && imp.Tok == token.IMPORT {
			continue
		}
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Type.TypeParams != nil || fn.Body == nil || !strings.HasPrefix(fn.Name.Name, "Test") ||
			imports["testing"] == "" || Signature(fn.Type) != "func(*testing.T)" || len(fn.Type.Params.List[0].Names) != 1 {
			return "unknown", "unmodeled test declaration"
		}
		t := fn.Type.Params.List[0].Names[0].Obj
		if t == nil {
			return "unknown", "unresolved test parameter"
		}
		if why := u.simpleBody(fn.Body, imports, pkg, &read, t); why != "" {
			return "unknown", why
		}
	}
	// Even an empty test requires a resolved package before a positive
	// classification. Direct calls may already have loaded it.
	if _, err := u.Import(pkg); err != nil {
		return "unknown", err.Error()
	}
	if read != "" {
		return "read", read
	}
	return "pure", "simple package assertions"
}

func (u *universe) simpleBody(body *ast.BlockStmt, imports map[string]string, pkgPath string, read *string, test *ast.Object) string {
	reason := ""
	local := func(expr ast.Expr) bool {
		id, ok := expr.(*ast.Ident)
		return ok && (id.Name == "_" || id.Obj != nil && id.Obj.Kind == ast.Var)
	}
	ast.Inspect(body, func(node ast.Node) bool {
		if reason != "" {
			return false
		}
		switch n := node.(type) {
		case nil, *ast.BlockStmt, *ast.ReturnStmt, *ast.BasicLit, *ast.Ident, *ast.BinaryExpr,
			*ast.ParenExpr, *ast.IfStmt, *ast.SwitchStmt, *ast.CaseClause, *ast.EmptyStmt:
		case *ast.ExprStmt:
			if test == nil {
				reason = "unverified expression"
			}
		case *ast.SelectorExpr:
			if id, ok := n.X.(*ast.Ident); ok && id.Obj == nil && imports[id.Name] != "" {
				dep := imports[id.Name]
				switch dep + "." + n.Sel.Name {
				case "os.IsNotExist", "os.ReadFile", "errors.Join", "context.Canceled", "context.DeadlineExceeded", "io/fs.ErrPermission":
				default:
					foreign, err := u.Import(dep)
					if err != nil {
						reason = "unverified foreign state"
						break
					}
					if _, constant := foreign.Scope().Lookup(n.Sel.Name).(*types.Const); !constant {
						reason = "unverified foreign state"
					}
				}
			}
		case *ast.UnaryExpr:
			if n.Op == token.AND || n.Op == token.ARROW {
				reason = "reference or channel"
			}
		case *ast.AssignStmt:
			for _, lhs := range n.Lhs {
				if !local(lhs) {
					reason = "non-local assignment"
				}
			}
		case *ast.IncDecStmt:
			if !local(n.X) {
				reason = "non-local update"
			}
		case *ast.ForStmt:
			if !finiteLoop(n) {
				reason = "loop bound not established"
			}
		case *ast.CallExpr:
			if id, ok := n.Fun.(*ast.Ident); ok && id.Obj == nil {
				pkg, err := u.Import(pkgPath)
				if err != nil {
					reason = err.Error()
					return false
				}
				decl := pkg.Scope().Lookup(id.Name)
				_, direct := decl.(*types.Func)
				if id.Name == "string" && decl == nil || direct && test != nil {
					return true
				}
			}
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if !ok {
				reason = "unverified call"
				break
			}
			id, ok := sel.X.(*ast.Ident)
			if ok && test != nil && id.Obj == test && (sel.Sel.Name == "Fatal" || sel.Sel.Name == "Error") {
				for _, arg := range n.Args {
					if _, ok := arg.(*ast.BasicLit); !ok {
						reason = "unverified diagnostic argument"
					}
				}
				return reason == ""
			}
			if !ok || id.Obj != nil {
				reason = "dynamic call"
				break
			}
			switch imports[id.Name] + "." + sel.Sel.Name {
			case "errors.Join", "os.IsNotExist":
			case "os.ReadFile":
				if len(n.Args) != 1 {
					reason = "nonliteral read"
					break
				}
				lit, ok := n.Args[0].(*ast.BasicLit)
				if !ok {
					reason = "nonliteral read"
					break
				}
				file, err := strconv.Unquote(lit.Value)
				if err != nil || !model.SafeName(file) || path.Base(file) != file || *read != "" && *read != file {
					reason = "unbounded read"
					break
				}
				*read = file
			default:
				reason = "unverified call " + sel.Sel.Name
			}
		default:
			reason = fmt.Sprintf("unverified operation %T", node)
		}
		return reason == ""
	})
	return reason
}

// Accept the common counted loop only when no statement in its body
// can change the counter. Calls and address-taking are checked separately.
func finiteLoop(f *ast.ForStmt) bool {
	init, ok := f.Init.(*ast.AssignStmt)
	if !ok || init.Tok != token.DEFINE || len(init.Lhs) != 1 || len(init.Rhs) != 1 {
		return false
	}
	id, ok := init.Lhs[0].(*ast.Ident)
	if !ok || id.Obj == nil {
		return false
	}
	start, ok := init.Rhs[0].(*ast.BasicLit)
	if !ok || start.Value != "0" {
		return false
	}
	matches := func(e ast.Expr) bool { x, ok := e.(*ast.Ident); return ok && x.Obj == id.Obj }
	cond, ok := f.Cond.(*ast.BinaryExpr)
	if !ok || cond.Op != token.LSS || !matches(cond.X) {
		return false
	}
	bound, ok := cond.Y.(*ast.BasicLit)
	if !ok || bound.Kind != token.INT {
		return false
	}
	post, ok := f.Post.(*ast.IncDecStmt)
	if !ok || post.Tok != token.INC || !matches(post.X) {
		return false
	}
	safe := true
	ast.Inspect(f.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, v := range x.Lhs {
				if matches(v) {
					safe = false
				}
			}
		case *ast.IncDecStmt:
			if matches(x.X) {
				safe = false
			}
		}
		return safe
	})
	return safe
}
