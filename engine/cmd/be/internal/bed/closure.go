package bed

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path"
	"strconv"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

// Support packages are declaration slices. They are never copied as
// runnable packages. No variable initializer, init or provider function can
// enter the slice. Keep a const group intact so iota retains its meaning.
type closure struct {
	view     emit.View
	methods  map[string][]string
	packages map[string]*support
	names    map[string]string
}

type support struct {
	decl  map[string]*part
	files []*unit
}

type part struct {
	file   *unit
	node   ast.Decl
	chosen bool
}

type unit struct {
	pkg, name     string
	set           *token.FileSet
	ast           *ast.File
	imports, used map[string]string
	parts         []ast.Decl
}

func (c *closure) local(pkg string) bool {
	return pkg == c.view.Module || strings.HasPrefix(pkg, c.view.Module+"/")
}

func (c *closure) parse(name string, data []byte) (*unit, error) {
	set := token.NewFileSet()
	f, err := parser.ParseFile(set, name, data, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	u := &unit{pkg: path.Join(c.view.Module, path.Dir(name)), name: name, set: set, ast: f, imports: map[string]string{}, used: map[string]string{}}
	for _, spec := range f.Imports {
		pkg, _ := strconv.Unquote(spec.Path.Value)
		alias := path.Base(pkg)
		if declared := c.names[pkg]; declared != "" {
			alias = declared
		}
		if spec.Name != nil {
			alias = spec.Name.Name
		}
		if alias == "." || alias == "_" && c.local(pkg) {
			return nil, fmt.Errorf("%s: cannot isolate import %s %q", name, alias, pkg)
		}
		u.imports[alias] = pkg
	}
	return u, nil
}

func (c *closure) load(pkg string) (*support, error) {
	if p := c.packages[pkg]; p != nil {
		return p, nil
	}
	p := &support{decl: map[string]*part{}}
	c.packages[pkg] = p
	for _, name := range model.Keys(c.view.Files) {
		file := c.view.Files[name]
		if file.Generated || path.Join(c.view.Module, path.Dir(name)) != pkg || !production(name) {
			continue
		}
		active, err := c.view.Target.ActiveSource(name, file.Data)
		if err != nil {
			return nil, err
		}
		if !active {
			continue
		}
		u, err := c.parse(name, file.Data)
		if err != nil {
			return nil, err
		}
		p.files = append(p.files, u)
		for _, node := range u.ast.Decls {
			p.index(u, node)
		}
	}
	return p, nil
}

func (p *support) index(u *unit, d ast.Decl) {
	switch x := d.(type) {
	case *ast.GenDecl:
		item := &part{file: u, node: x}
		for _, s := range x.Specs {
			switch spec := s.(type) {
			case *ast.TypeSpec:
				p.decl[spec.Name.Name] = &part{file: u, node: &ast.GenDecl{Tok: token.TYPE, Specs: []ast.Spec{s}}}
			case *ast.ValueSpec:
				if x.Tok == token.CONST {
					for _, id := range spec.Names {
						p.decl[id.Name] = item
					}
				}
			}
		}
	case *ast.FuncDecl:
		if x.Recv == nil {
			p.decl[x.Name.Name] = &part{file: u, node: x}
		} else if x.Name.Name == "Error" {
			if t, ok := x.Recv.List[0].Type.(*ast.Ident); ok {
				p.decl[t.Name+".Error"] = &part{file: u, node: x}
			}
		}
	}
}

func (c *closure) need(pkg, name string) error {
	p, err := c.load(pkg)
	if err != nil {
		return err
	}
	part := p.decl[name]
	if part == nil {
		return fmt.Errorf("%s.%s: expected a local type or constant, expose external calls through a need", pkg, name)
	}
	if part.chosen {
		return nil
	}
	if f, ok := part.node.(*ast.FuncDecl); ok {
		allowed := c.predicate(pkg, name)
		safe := simpleBody(f.Body)
		if allowed && name == "Observe" {
			safe = p.standaloneObserver()
		}
		if !allowed && f.Recv == nil || !safe {
			return fmt.Errorf("%s.%s: cannot isolate executable dependency", pkg, name)
		}
	}
	part.chosen = true
	u := part.file
	u.parts = append(u.parts, part.node)
	if err := c.follow(u, part.node, p); err != nil {
		return err
	}
	if p.decl[name+".Error"] != nil {
		return c.need(pkg, name+".Error")
	}
	return nil
}

// Only the benchmark's declared runtime observer can execute here.
// Its actual body (including logging) is a cost of the contract. Never
// discard initialization or include a second application executable.
func (p *support) standaloneObserver() bool {
	for _, u := range p.files {
		if u.imports["_"] != "" {
			return false
		}
		for _, d := range u.ast.Decls {
			switch x := d.(type) {
			case *ast.GenDecl:
				if x.Tok == token.VAR {
					return false
				}
			case *ast.FuncDecl:
				if x.Recv == nil && x.Name.Name == "init" {
					return false
				}
			}
		}
	}
	return true
}

func (c *closure) predicate(pkg, name string) bool {
	for _, id := range c.methods[pkg] {
		if id == name {
			return true
		}
	}
	return false
}

// A fixed Before/After projection and the Error method on a public
// category may only branch, inspect values and return. Reject calls,
// assignments, reads from channels and any unsupported control flow.
func simpleBody(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	ok := true
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case nil, *ast.BlockStmt, *ast.ReturnStmt, *ast.IfStmt, *ast.SwitchStmt, *ast.CaseClause,
			*ast.Ident, *ast.BasicLit, *ast.ParenExpr, *ast.BinaryExpr, *ast.SelectorExpr, *ast.IndexExpr:
		case *ast.UnaryExpr:
			ok = ok && x.Op != token.ARROW
		default:
			ok = false
		}
		return ok
	})
	return ok
}

// A selector is a demand on an imported package. Unqualified references
// inside retained declarations may reach other types or constants in the
// same package. The compiler checks names and types in the resulting slice.
func (c *closure) follow(u *unit, node ast.Node, p *support) error {
	var problem error
	skip := map[*ast.Ident]bool{}
	ast.Inspect(node, func(n ast.Node) bool {
		if problem != nil {
			return false
		}
		switch x := n.(type) {
		case *ast.SelectorExpr:
			skip[x.Sel] = true
			if id, ok := x.X.(*ast.Ident); ok && u.imports[id.Name] != "" {
				pkg := u.imports[id.Name]
				u.used[id.Name] = pkg
				if c.local(pkg) {
					problem = c.need(pkg, x.Sel.Name)
				}
				return false
			}
		case *ast.Field:
			for _, id := range x.Names {
				skip[id] = true
			}
		case *ast.Ident:
			if p != nil && !skip[x] && p.decl[x.Name] != nil && x.Name != "_" {
				problem = c.need(u.pkg, x.Name)
			}
		}
		return true
	})
	return problem
}

func (c *closure) materialize(files map[string]emit.File) error {
	for _, pkg := range model.Keys(c.packages) {
		for i, u := range c.packages[pkg].files {
			if len(u.parts) == 0 {
				continue
			}
			var buf bytes.Buffer
			fmt.Fprintf(&buf, "package %s\n", u.ast.Name)
			for _, id := range model.Keys(u.used) {
				fmt.Fprintf(&buf, "import %s %q\n", id, u.used[id])
			}
			for _, d := range u.parts {
				if err := format.Node(&buf, u.set, d); err != nil {
					return err
				}
				buf.WriteByte('\n')
			}
			name := path.Join(path.Dir(u.name), fmt.Sprintf("zz_bed_types_%d.go", i))
			data, err := format.Source(buf.Bytes())
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			if err = add(files, name, data); err != nil {
				return err
			}
		}
	}
	return nil
}
