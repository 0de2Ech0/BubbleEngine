package bed

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path"
	"strconv"
	"strings"

	"example.org/bubbleengine/internal/selection/model"
)

// Function mode uses lexical bindings from go/types, not string matches.
// Only local declarations and imports are needed here. The native compiler
// checks the sliced program. Never consult module caches for export data.
type importNames map[string]string

// Import supplies package names for lexical resolution only.
func (m importNames) Import(pkg string) (*types.Package, error) {
	name := m[pkg]
	if name == "" {
		name = path.Base(pkg)
	}
	t := types.NewPackage(pkg, name)
	t.MarkComplete()
	return t, nil
}

type focus struct {
	types.Info
	owners  map[types.Object]ast.Decl
	methods map[types.Object][]ast.Decl
	used    map[ast.Decl]bool
	imports map[*types.PkgName]bool
}

func (j *Project) focus(c *closure, entry string, marks []Watch, keep map[string]bool) error {
	set := token.NewFileSet()
	// Use native wrappers only to connect references to local needs and
	// private implementations. Discard them before generating the stubs.
	wrapper := path.Join(j.Dir, "zz_bubble.go")
	if f, ok := c.view.Files[wrapper]; ok && f.Generated && f.Owner == j.Slot {
		j.Files[wrapper] = f
	}
	files, err := j.syntax(set)
	if err != nil {
		return err
	}
	s := focus{
		Info:   types.Info{Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}},
		owners: map[types.Object]ast.Decl{}, methods: map[types.Object][]ast.Decl{}, used: map[ast.Decl]bool{}, imports: map[*types.PkgName]bool{},
	}
	cfg := types.Config{Importer: importNames(c.names), Error: func(error) {}}
	pkg, _ := cfg.Check(path.Join(c.view.Module, j.Dir), set, files, &s.Info)
	if pkg == nil {
		return fmt.Errorf("cannot index %s", j.Slot)
	}
	decl, ok := pkg.Scope().Lookup(entry).(*types.Func)
	if !ok {
		return fmt.Errorf("%s.%s: no active function", j.Slot, entry)
	}
	s.selectLocal(files, decl, keep)
	if j.Files[wrapper].Generated {
		delete(j.Files, wrapper)
	}
	return s.project(j, set, files, marks)
}

func (j *Project) syntax(set *token.FileSet) ([]*ast.File, error) {
	var files []*ast.File
	for _, name := range model.Keys(j.Files) {
		if !production(name) {
			continue
		}
		f, err := parser.ParseFile(set, name, j.Files[name].Data, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, nil
}

func (s *focus) selectLocal(files []*ast.File, decl *types.Func, keep map[string]bool) {
	for _, f := range files {
		for _, d := range f.Decls {
			s.index(d)
		}
	}
	s.keep(s.owners[decl])
	for d := range s.used {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil {
			keep[fn.Name.Name] = true
		}
	}
}

func (s *focus) project(j *Project, set *token.FileSet, files []*ast.File, marks []Watch) error {
	for _, f := range files {
		name := set.PositionFor(f.Pos(), false).Filename
		src, ok := j.Files[name]
		if !ok {
			continue
		}
		data, err := s.extract(set, f, src.Data)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if data == nil {
			delete(j.Files, name)
			continue
		}
		for _, m := range marks {
			if m.File == src.Name && !s.inside(set, f, m.Line) {
				return fmt.Errorf("%s:%d: BED watch is outside the selected function closure", name, m.Line)
			}
		}
		src.Data = data
		j.Files[name] = src
	}
	return nil
}

// Include the method set of a referenced local type. An interface use
// need not contain an explicit call to a method such as Error.
func (s *focus) index(d ast.Decl) {
	switch x := d.(type) {
	case *ast.FuncDecl:
		s.owners[s.Defs[x.Name]] = d
		if x.Recv != nil {
			typ := x.Recv.List[0].Type
			if ptr, ok := typ.(*ast.StarExpr); ok {
				typ = ptr.X
			}
			if base, ok := typ.(*ast.Ident); ok {
				t := s.Uses[base]
				s.methods[t] = append(s.methods[t], d)
			}
		}
	case *ast.GenDecl:
		for _, spec := range x.Specs {
			switch g := spec.(type) {
			case *ast.ValueSpec:
				for _, id := range g.Names {
					s.owners[s.Defs[id]] = d
				}
			case *ast.TypeSpec:
				s.owners[s.Defs[g.Name]] = d
			}
		}
	}
}

func (s *focus) keep(d ast.Decl) {
	if d == nil || s.used[d] {
		return
	}
	s.used[d] = true
	ast.Inspect(d, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if obj := s.Uses[id]; obj != nil {
				if pkg, ok := obj.(*types.PkgName); ok {
					s.imports[pkg] = true
				}
				s.keep(s.owners[obj])
				for _, m := range s.methods[obj] {
					s.keep(m)
				}
			}
		}
		return true
	})
}

func (s *focus) inside(set *token.FileSet, f *ast.File, line int) bool {
	for _, d := range f.Decls {
		if s.used[d] && set.PositionFor(d.Pos(), false).Line <= line && line <= set.PositionFor(d.End(), false).Line {
			return true
		}
	}
	return false
}

// The view has already passed emit's directive checks. Inspect individual
// comments because CommentGroup.Text strips directives and literals may
// contain identical text.
func hasEmbed(f *ast.File) bool {
	for _, group := range f.Comments {
		for _, c := range group.List {
			if strings.HasPrefix(c.Text, "//go:embed ") {
				return true
			}
		}
	}
	return false
}

// Blank discarded code, preserving physical lines even in files with
// multiple declarations per line. Package initialization belongs to whole
// Bubble mode. An embed directive cannot be detached from its binding.
func (s *focus) extract(set *token.FileSet, f *ast.File, src []byte) ([]byte, error) {
	loc := func(pos token.Pos) int { return set.PositionFor(pos, false).Offset }
	var out bytes.Buffer
	out.Write(bytes.Repeat([]byte("\n"), bytes.Count(src[:loc(f.Package)], []byte("\n"))))
	fmt.Fprintf(&out, "package %s", f.Name)
	for _, i := range f.Imports {
		obj := s.Implicits[i]
		if i.Name != nil {
			obj = s.Defs[i.Name]
		}
		if pkg, ok := obj.(*types.PkgName); ok && s.imports[pkg] {
			name, _ := strconv.Unquote(i.Path.Value)
			fmt.Fprintf(&out, ";import %s %q", pkg.Name(), name)
		}
	}
	end := loc(f.Name.End())
	anyDecl := false
	for _, d := range f.Decls {
		if !s.used[d] {
			continue
		}
		if !anyDecl && hasEmbed(f) {
			return nil, fmt.Errorf("use whole Bubble mode for embedded assets")
		}
		line := loc(d.Pos())
		sep := bytes.Count(src[end:line], []byte("\n"))
		if sep == 0 {
			out.WriteByte(';')
		} else {
			out.Write(bytes.Repeat([]byte("\n"), sep))
		}
		end = loc(d.End())
		out.Write(src[line:end])
		anyDecl = true
	}
	if !anyDecl {
		return nil, nil
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}
