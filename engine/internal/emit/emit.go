package emit

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/token"
	"path"
	"strconv"
	"strings"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/gosyntax"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/model"
	"example.org/bubbleengine/internal/policy"
)

type File struct {
	Data      []byte
	Owner     string
	Name      string
	Generated bool
}

type View struct {
	Target Target
	Claims []Claim
	policy.Plan
	Module string
	Files  map[string]File
}

// Render constructs the entire candidate without touching the user's tree.
func Render(db model.Catalog, root string) (View, error) {
	return RenderFor(db, root, Host)
}

// RenderFor keeps all language decisions within one target's view.
func RenderFor(db model.Catalog, root string, target Target) (View, error) {
	if _, _, err := target.Pair(); err != nil {
		return View{}, err
	}
	tree, err := graph.Expand(db, root)
	if err != nil {
		return View{}, err
	}
	plan, err := policy.Attach(db, tree)
	if err != nil {
		return View{}, err
	}
	return render(plan, target)
}

func Verifier(db model.Catalog, ref string) (View, error) {
	plan, err := policy.Examples(db, ref)
	if err != nil {
		return View{}, err
	}
	return render(plan, Host)
}

func render(plan policy.Plan, target Target) (View, error) {
	tree := plan.Root
	v := View{Target: target, Plan: plan, Files: map[string]File{}}
	err := v.Walk(func(p *graph.Position) error {
		for _, name := range model.Keys(p.Files) {
			data := p.Files[name]
			if name == "go.mod" && p != tree {
				_, deps, err := Module(data)
				if err != nil || deps || p.Go == "" || p.Go == "main" || p.Dir == "." {
					return fmt.Errorf("%s: only standalone library packages without module dependencies can be mounted", p.Path)
				}
				// Keep the original module header in the immutable asset.
				// Its occurrence is built within the consuming Go module.
				continue
			}
			if !model.SafeName(name) || (strings.HasSuffix(name, ".go") && (p.Go == "" || path.Dir(name) != ".")) {
				return fmt.Errorf("%s: invalid asset file %q", p.Path, name)
			}
			if err := v.add(p, name, data, false); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return View{}, err
	}
	err = validateFiles(&v)
	if err != nil {
		return View{}, err
	}
	// Resolve declarations in this candidate before generating conditionals.
	semantics := universe{view: v}
	if err := v.Walk(semantics.policies); err != nil {
		return View{}, err
	}
	if err = v.Walk(v.emit); err != nil {
		return View{}, err
	}
	if err := model.CheckPaths(model.Keys(v.Files)); err != nil {
		return View{}, err
	}
	return v, v.checkLinks()
}

func (v *View) add(p *graph.Position, name string, data []byte, generated bool) error {
	file := path.Join(p.Dir, name)
	if old, ok := v.Files[file]; ok {
		return fmt.Errorf("%s: ownership collision between %s and %s", file, p.Path, old.Owner)
	}
	v.Files[file] = File{data, p.Path, name, generated}
	return nil
}

// Native functions declare all argument types. Strip only parameter and
// result names before comparing with the public signature.
func Signature(fn *ast.FuncType) string {
	typ := *fn
	unnamed := func(fields *ast.FieldList) *ast.FieldList {
		if fields == nil {
			return nil
		}
		out := &ast.FieldList{}
		for _, f := range fields.List {
			for i := 0; i < max(1, len(f.Names)); i++ {
				out.List = append(out.List, &ast.Field{Type: f.Type})
			}
		}
		return out
	}
	typ.Params = unnamed(fn.Params)
	typ.Results = unnamed(fn.Results)
	var buf bytes.Buffer
	if err := format.Node(&buf, token.NewFileSet(), &typ); err != nil {
		return ""
	}
	return buf.String()
}

func (v *View) functions(p *graph.Position) (map[string]string, error) {
	found := map[string]string{}
	set := token.NewFileSet()
	var activeFiles []*ast.File
	for _, name := range model.Keys(p.Files) {
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		full := path.Join(p.Dir, name)
		f, err := parseSource(set, full, p.Files[name])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.Path, err)
		}
		active, err := v.Target.ActiveSource(full, p.Files[name])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.Path, err)
		}
		if !active || strings.HasSuffix(name, "_test.go") {
			continue
		}
		activeFiles = append(activeFiles, f)
		if f.Name.Name != p.Go {
			return nil, fmt.Errorf("%s: package %q, expected %q", name, f.Name.Name, p.Go)
		}
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
				found[fn.Name.Name] = Signature(fn.Type)
			}
		}
	}
	return found, preventBypass(p, set, activeFiles)
}

type goFile struct {
	pkg     string
	imports map[string]string
	module  string
	body    strings.Builder
}

func (f *goFile) use(pkg string) string {
	if name := f.imports[pkg]; name != "" {
		return name
	}
	if f.imports == nil {
		f.imports = map[string]string{}
	}
	name := "dep" + strconv.Itoa(len(f.imports)+1)
	f.imports[pkg] = name
	return name
}

func (f *goFile) bytes() ([]byte, error) {
	var data strings.Builder
	fmt.Fprintf(&data, "// Code generated by BubbleEngine. DO NOT EDIT.\npackage %s\n", f.pkg)
	for _, pkg := range model.Keys(f.imports) {
		fmt.Fprintf(&data, "import %s %q\n", f.imports[pkg], pkg)
	}
	data.WriteString(f.body.String())
	return format.Source([]byte(data.String()))
}

// A need on a composite may be forwarded through several boundaries.
// Resolve it before emitting code, so a child never imports its parent.
func route(to graph.Endpoint) (graph.Endpoint, error) {
	seen := map[string]bool{}
	for to.At != nil && to.Port.Dir == "need" {
		key := to.At.Path + "." + to.Port.ID
		if seen[key] {
			return graph.Endpoint{}, fmt.Errorf("%s.%s: forwarding cycle", to.At.Path, to.Port.ID)
		}
		seen[key] = true
		to = to.At.Routes[to.Port.ID]
	}
	if to.At == nil {
		return graph.Endpoint{}, fmt.Errorf("unresolved provider")
	}
	return to, nil
}

func (v *View) emit(p *graph.Position) error {
	if p.Effect == "report" {
		return v.report(p)
	}
	if p.Read != "" && p.Go != "" {
		if err := v.grantCode(p); err != nil {
			return err
		}
	}
	native, err := v.functions(p)
	if err != nil || len(p.Ports) == 0 {
		return err
	}
	f := goFile{pkg: p.Go, module: v.Module}
	if f.pkg == "" {
		f.pkg = p.ID
	}
	for _, port := range p.Ports {
		port.Sig = gosyntax.Canonical(port.Sig)
		here := p.Path + "." + port.ID
		if p.Go == "" && port.Dir == "need" {
			if _, err := (&goFile{}).signature(port); err != nil {
				return fmt.Errorf("%s: %w", here, err)
			}
			continue
		}
		target := port.Impl
		if p.Go != "" && port.Dir != "need" {
			if target == "" {
				target = port.ID
			}
			// A native declaration may itself name a local or imported Go
			// alias even when the port contains only predeclared types.
			actual := boundary.Port{Sig: native[target]}
			_, syntaxErr := (&goFile{}).signature(actual)
			if actual.Sig != "" && (len(port.Imports) > 0 || actual.Sig != port.Sig && (syntaxErr != nil || gosyntax.Fits(actual, port))) {
				sig, err := f.signature(port)
				if err != nil {
					return fmt.Errorf("%s: %w", here, err)
				}
				fmt.Fprintf(&f.body, "var _ func(%s)%s = %s\n", strings.Join(sig.in, ","), sig.returns(), target)
			} else if native[target] != port.Sig {
				return fmt.Errorf("%s: %s signature %q, declared %q", here, target, native[target], port.Sig)
			}
			if target == port.ID {
				continue
			}
			if token.IsExported(target) {
				return fmt.Errorf("%s: wrapped implementation must be private", here)
			}
		} else {
			if target != "" {
				return fmt.Errorf("%s: wired ports cannot also have a Go implementation", here)
			}
			end, err := route(p.Routes[port.ID])
			if err != nil {
				return fmt.Errorf("%s: %w", here, err)
			}
			target = end.Port.ID
			if end.At != p {
				target = f.use(path.Join(v.Module, end.At.Dir)) + "." + target
			}
		}
		if native[port.ID] != "" {
			return fmt.Errorf("%s: source shadows generated entry", here)
		}
		if err := f.forward(p, port, target); err != nil {
			return fmt.Errorf("%s: %w", here, err)
		}
	}
	if err := v.testHooks(p, f.pkg); err != nil {
		return err
	}
	if f.body.Len() == 0 {
		return nil
	}
	data, err := f.bytes()
	if err != nil {
		return fmt.Errorf("%s: generate: %w", p.Path, err)
	}
	return v.add(p, "zz_bubble.go", data, true)
}
