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
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/selection/model"
)

type File struct {
	Data      []byte
	Owner     string
	Name      string
	Generated bool
}

// Projection identifies the source export, independently of the repository
// format or the tool's release string. Only archive checks use old layouts.
type Projection string

const (
	NativeOnly   Projection = "go-v1"
	AdjacentDocs Projection = "go-docs-v1"
	NestedSums   Projection = "go-docs-v2"
	Current      Projection = "go-docs-v3"
)

// Both layouts support logical imports and protect embedded assets.
// The older one also exported a mounted library's go.sum.
func (p Projection) portable() bool {
	return p == NestedSums || p == Current
}

type View struct {
	Target Target
	Claims []Claim
	policy.Plan
	Module       string
	Dependencies map[string]Dependency
	Language     string
	Files        map[string]File
	owners       map[string]string
}

// Render constructs the entire candidate without touching the user's tree.
func Render(db model.Catalog, root string) (View, error) {
	return RenderFor(db, root, Host)
}

// RenderFor keeps all language decisions within one target's view.
func RenderFor(db model.Catalog, root string, target Target) (View, error) {
	return Current.RenderFor(db, root, target)
}

func (layout Projection) RenderFor(db model.Catalog, root string, target Target) (View, error) {
	if !layout.portable() && layout != NativeOnly && layout != AdjacentDocs {
		return View{}, fmt.Errorf("unsupported export projection %q", layout)
	}
	if _, _, err := target.Pair(); err != nil {
		return View{}, err
	}
	tree, err := Connected(db, root)
	if err != nil {
		return View{}, err
	}
	plan, err := policy.Attach(db, tree)
	if err != nil {
		return View{}, err
	}
	return render(db, plan, target, layout)
}

func Verifier(db model.Catalog, ref string) (View, error) {
	plan, err := policy.Examples(db, ref)
	if err != nil {
		return View{}, err
	}
	return render(db, plan, Host, Current)
}

func render(db model.Catalog, plan policy.Plan, target Target, layout Projection) (View, error) {
	tree := plan.Root
	v := View{Target: target, Plan: plan, Files: map[string]File{}, owners: map[string]string{}}
	err := v.Walk(func(p *graph.Position) error {
		_, hasModule := p.Files["go.mod"]
		mounted := p != tree && hasModule
		if mounted {
			if err := mountInputs(tree.Files, p.Files); err != nil {
				return fmt.Errorf("%s: %w", p.Path, err)
			}
			if p.Go == "" && len(p.Targets) == 0 || p.Go == "main" || p.Dir == "." {
				return fmt.Errorf("%s: only standalone library packages can be mounted", p.Path)
			}
		}
		for _, name := range model.Keys(p.Files) {
			data := p.Files[name]
			// Only the host module participates in a build. Keep both inputs
			// in the library version, including empty or stale checksums.
			if mounted && (name == "go.mod" || layout == Current && (name == "go.sum" || strings.HasPrefix(name, "vendor/"))) {
				continue
			}
			_, fixed := p.Files["vendor/modules.txt"]
			dependency := p == tree && fixed && strings.HasPrefix(name, "vendor/")
			if !model.SafeName(name) || (!dependency && strings.HasSuffix(name, ".go") && (p.Go == "" || path.Dir(name) != ".")) {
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
	if err := v.projectSelectors(); err != nil {
		return View{}, err
	}
	// Resolve each source's imports in the same parse that checks its
	// directives and declarations. All packages must be available before
	// comparing types or resolving failure constants across them.
	docs := docLayout{projection: layout}
	native := make(map[*graph.Position]map[string]string)
	if err = v.Walk(func(p *graph.Position) error {
		if p.Packages != nil && !layout.portable() {
			return fmt.Errorf("%s: logical targets require the current projection", p.Path)
		}
		if p.Effect == "report" {
			return nil // report checks that it has no native input
		}
		found, err := v.functions(p, &docs)
		native[p] = found
		return err
	}); err != nil {
		return View{}, err
	}
	// Resolve declarations in this candidate before generating conditionals.
	semantics := universe{view: v}
	if err := v.Walk(semantics.policies); err != nil {
		return View{}, err
	}
	if err = v.Walk(func(p *graph.Position) error { return v.emit(p, native[p]) }); err != nil {
		return View{}, err
	}
	if layout != NativeOnly {
		if err := v.emitDocs(db, docs); err != nil {
			return View{}, err
		}
	}
	files := model.Keys(v.Files)
	if err := model.CheckPaths(files); err != nil {
		return View{}, err
	}
	if err := docs.checkAssets(v, files); err != nil {
		return View{}, err
	}
	if err := v.checkTargets(); err != nil {
		return View{}, err
	}
	return v, v.checkLinks()
}

func (v *View) add(p *graph.Position, name string, data []byte, generated bool) error {
	return v.addAt(p, name, path.Join(p.Dir, name), data, generated)
}

func (v *View) addAt(p *graph.Position, name, file string, data []byte, generated bool) error {
	if old, ok := v.Files[file]; ok {
		return fmt.Errorf("%s: ownership collision between %s and %s", file, p.Path, old.Owner)
	}
	if generated && strings.HasSuffix(file, ".go") {
		if err := v.claimPackage(p); err != nil {
			return err
		}
	}
	v.Files[file] = File{data, p.Path, name, generated}
	return nil
}

// One package is one verification boundary. Assemblies without Go output
// and inactive platform files do not reserve their directory.
func (v *View) claimPackage(p *graph.Position) error {
	if previous := v.owners[p.Dir]; previous != "" && previous != p.Path {
		return fmt.Errorf("package %s has mixed position owners %s and %s", path.Join(v.Module, p.Dir), min(previous, p.Path), max(previous, p.Path))
	}
	v.owners[p.Dir] = p.Path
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

func (v *View) functions(p *graph.Position, docs *docLayout) (map[string]string, error) {
	// Only declared offers and generated names participate in wiring.
	// Still parse every file and inspect every active reference for bypasses.
	found := map[string]string{}
	for _, port := range p.Ports {
		found[port.ID] = ""
		if port.Impl != "" {
			found[port.Impl] = ""
		}
	}
	set := token.NewFileSet()
	var activeFiles []*ast.File
	for _, name := range model.Keys(p.Files) {
		if !strings.HasSuffix(name, ".go") || strings.HasPrefix(name, "vendor/") {
			continue
		}
		full := path.Join(p.Dir, name)
		src := v.Files[full].Data
		f, err := parseSource(set, full, src, docs, p.Packages != nil)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.Path, err)
		}
		if p.Packages != nil && len(f.Imports) > 0 {
			file := v.Files[full]
			file.Data, err = gosyntax.ProjectImports(set, src, f.Imports, imports{v.Module, p, p.Packages}.native)
			if err != nil {
				return nil, err
			}
			src, v.Files[full] = file.Data, file
		}
		active, err := v.Target.ActiveSource(full, src)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.Path, err)
		}
		if !active {
			continue
		}
		if err := v.claimPackage(p); err != nil {
			return nil, err
		}
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		activeFiles = append(activeFiles, f)
		if f.Name.Name != p.Go {
			return nil, fmt.Errorf("%s: package %q, expected %q", name, f.Name.Name, p.Go)
		}
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
				if _, needed := found[fn.Name.Name]; needed {
					found[fn.Name.Name] = Signature(fn.Type)
				}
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

func (v *View) emit(p *graph.Position, native map[string]string) error {
	if p.Effect == "report" {
		return v.report(p)
	}
	if p.Read != "" && p.Go != "" {
		if err := v.grantCode(p); err != nil {
			return err
		}
	}
	if len(p.Ports) == 0 {
		return nil
	}
	f := goFile{pkg: p.Go, module: v.Module}
	if f.pkg == "" {
		f.pkg = p.ID
	}
	for _, port := range p.Interface() {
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
