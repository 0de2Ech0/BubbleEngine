package bed

import (
	"bytes"
	_ "embed"
	"fmt"
	"go/ast"
	"go/token"
	"path"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

// Embed the same Go code exercised in the engine tests. There is no
// second runtime maintained in a string template or installed by the CLI.
//
//go:embed trace.go
var traceSource []byte

//go:embed invoke.go
var invokeSource []byte

// Project is a disposable module for one target, with no repository.
type Project struct {
	Dir, Slot, Ref, Signature string
	Stubs                     []emit.Stub
	Files                     map[string]emit.File
}

func production(name string) bool {
	return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
}

func add(files map[string]emit.File, name string, data []byte) error {
	if _, ok := files[name]; ok {
		return fmt.Errorf("debug file collides with %s", name)
	}
	files[name] = emit.File{Data: data, Generated: true, Name: name}
	return nil
}

// Build constructs only the target's package, the stubbed shell, the
// native test driver and the declarations needed to type-check them.
func Build(v emit.View, q Request, marks []Watch) (Project, error) {
	if q.Bench && len(marks) != 0 {
		return Project{}, fmt.Errorf("benchmark excludes BED watches")
	}
	p, err := v.Root.Find(q.At)
	if err != nil {
		return Project{}, err
	}
	j := Project{Dir: p.Dir, Slot: p.Path, Ref: p.Ref, Files: map[string]emit.File{"go.mod": v.Files["go.mod"]}}
	if err = validate(v, p, q); err != nil {
		return j, err
	}
	c := newClosure(v)
	shell, err := j.assemble(c, p, q, marks)
	if err != nil {
		return j, err
	}
	sig, err := j.inspect(c, q)
	if err != nil {
		return j, err
	}
	if err = j.instrument(marks); err != nil {
		return j, err
	}
	if err = c.materialize(j.Files); err != nil {
		return j, err
	}
	j.Signature = emit.Signature(sig)
	plan, err := q.plan(shell, sig.Params.NumFields())
	if err != nil {
		return j, err
	}
	if q.Bench {
		var src []byte
		src, err = benchmark(p.Go, sig, plan, shell, q.Expect)
		if err == nil {
			err = add(j.Files, path.Join(j.Dir, "zz_bed_test.go"), src)
		}
	} else {
		err = j.runtime(p.Go, plan)
	}
	if err != nil {
		return j, err
	}
	if v.Dependencies != nil {
		for name, f := range v.Files {
			if name == "go.sum" || strings.HasPrefix(name, "vendor/") {
				j.Files[name] = f
			}
		}
	}
	return j, model.CheckPaths(model.Keys(j.Files))
}

func newClosure(v emit.View) *closure {
	c := &closure{view: v, packages: map[string]*support{}, names: map[string]string{}}
	_ = v.Walk(func(x *graph.Position) error {
		if x.Go != "" {
			c.names[path.Join(v.Module, x.Dir)] = x.Go
		}
		return nil
	})
	for id, dep := range v.Dependencies {
		c.names[id] = dep.Name
	}
	return c
}

func (j *Project) assemble(c *closure, p *graph.Position, q Request, marks []Watch) (emit.DebugShell, error) {
	if err := j.target(c, p); err != nil {
		return emit.DebugShell{}, err
	}
	var keep map[string]bool
	if q.Function {
		keep = map[string]bool{}
		if err := j.focus(c, q.Name, marks, keep); err != nil {
			return emit.DebugShell{}, err
		}
	}
	isolate := emit.Debug
	if q.Bench {
		isolate = emit.Benchmark
	}
	shell, err := isolate(c.view, p, q.Name, q.Raw || q.Function, keep)
	if err != nil {
		return shell, err
	}
	j.Stubs, c.methods = shell.Stubs, shell.Projections
	return shell, add(j.Files, path.Join(p.Dir, "zz_bed.go"), shell.Source)
}

func validate(v emit.View, p *graph.Position, q Request) error {
	if p.Go == "" || p.Effect == "report" {
		return fmt.Errorf("%s: debug needs a concrete Go package", p.Path)
	}
	if !token.IsIdentifier(q.Name) || q.Name == "_" || q.Name == "init" || strings.HasPrefix(q.Name, "beDebug") {
		return fmt.Errorf("invalid debug function %q", q.Name)
	}
	if !q.Function {
		end, err := p.Endpoint("self." + q.Name)
		if err != nil || end.Port.Dir != "give" {
			return fmt.Errorf("%s.%s: expected a give port", p.Path, q.Name)
		}
	}
	if _, deps, err := emit.Module(v.Files["go.mod"].Data); err != nil || deps && v.Dependencies == nil {
		return fmt.Errorf("debug requires fixed vendor inputs for external dependencies")
	}
	return nil
}

func (j *Project) target(c *closure, p *graph.Position) error {
	for _, name := range model.Keys(c.view.Files) {
		file := c.view.Files[name]
		if file.Owner != p.Path || strings.HasPrefix(name, "vendor/") || file.Generated && file.Name != "zz_bubble_read.go" || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if emit.NativeInput(name) {
			return fmt.Errorf("%s: debug needs pure Go sources", name)
		}
		if production(name) {
			active, err := c.view.Target.ActiveSource(name, file.Data)
			if err != nil {
				return err
			}
			if !active {
				continue
			}
		}
		j.Files[name] = file
	}
	if p.Read != "" {
		name := path.Join(p.Dir, "zz_input_"+model.Digest([]byte(p.Ref))+".txt")
		return add(j.Files, name, p.Files[p.Read])
	}
	return nil
}

func (j *Project) instrument(marks []Watch) error {
	watch := map[string][]Watch{}
	for _, m := range marks {
		watch[m.File] = append(watch[m.File], m)
	}
	for _, file := range model.Keys(watch) {
		name := path.Join(j.Dir, file)
		f, ok := j.Files[name]
		if !ok || f.Generated || f.Name != file || !production(name) {
			return fmt.Errorf("inactive BED marker in %s", file)
		}
		lines := bytes.Split(f.Data, []byte{'\n'})
		for _, point := range watch[file] {
			if point.Line < 1 || point.Line > len(lines) || len(bytes.TrimSpace(lines[point.Line-1])) > 0 {
				return fmt.Errorf("%s:%d: stale BED marker", file, point.Line)
			}
			if _, err := variables("watch " + strings.Join(point.Names, ",")); err != nil {
				return err
			}
		}
		f.Data = project(f.Data, watch[file], true)
		j.Files[name] = f
	}
	return nil
}

func (j *Project) inspect(c *closure, q Request) (*ast.FuncType, error) {
	var sig *ast.FuncType
	for _, name := range model.Keys(j.Files) {
		if !production(name) {
			continue
		}
		file := j.Files[name]
		u, err := c.parse(name, file.Data)
		if err != nil {
			return nil, err
		}
		if !file.Generated {
			if q.Bench {
				if err := benchNames(u); err != nil {
					return nil, err
				}
			}
			if err := reserved(u); err != nil {
				return nil, err
			}
		}
		if err := c.follow(u, u.ast, nil); err != nil {
			return nil, err
		}
		if q.Function && file.Generated {
			continue
		}
		sig, err = entrySignature(u.ast, q.Name, sig)
		if err != nil {
			return nil, err
		}
	}
	if sig == nil {
		return nil, fmt.Errorf("%s.%s: no active function", q.At, q.Name)
	}
	return sig, nil
}

func entrySignature(file *ast.File, name string, sig *ast.FuncType) (*ast.FuncType, error) {
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != name {
			continue
		}
		if sig != nil || fn.Type.TypeParams != nil || fn.Body == nil {
			return nil, fmt.Errorf("%s: expected one non-generic function body", name)
		}
		for _, f := range fn.Type.Params.List {
			if _, ok := f.Type.(*ast.Ellipsis); ok {
				return nil, fmt.Errorf("unsupported variadic debug target %s", name)
			}
		}
		sig = fn.Type
	}
	return sig, nil
}

func reserved(u *unit) error {
	var err error
	ast.Inspect(u.ast, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && (strings.HasPrefix(id.Name, "beDebug") || id.Name == "TestBubbleDebug") {
			err = fmt.Errorf("%s: reserved debug name %s", u.name, id.Name)
		}
		return err == nil
	})
	return err
}

func (j *Project) runtime(pkg string, plan beDebugPlan) error {
	for _, src := range []struct {
		name string
		data []byte
	}{{"trace", traceSource}, {"invoke", invokeSource}} {
		data := bytes.Replace(src.data, []byte("package bed"), []byte("package "+pkg), 1)
		if err := add(j.Files, path.Join(j.Dir, "zz_bed_"+src.name+".go"), data); err != nil {
			return err
		}
	}
	code, err := driver(pkg, plan)
	if err != nil {
		return err
	}
	return add(j.Files, path.Join(j.Dir, "zz_bed_test.go"), code)
}
