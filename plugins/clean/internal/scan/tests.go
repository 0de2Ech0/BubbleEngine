package scan

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"strings"
	"unicode"
	"unicode/utf8"

	"example.org/be-clean/internal/review"
)

type syntax struct {
	file        string
	set         *token.FileSet
	testing, os string
}

func (s syntax) location(n ast.Node) string {
	return fmt.Sprintf("%s:%d", s.file, s.set.PositionFor(n.Pos(), false).Line)
}

// Retain lexical object links so a local named like the test parameter or
// imported os package does not look like that receiver. This is a syntactic
// hint, not whole-program type checking or a control-flow proof.
func testCases(name string, body []byte) ([]review.Test, error) {
	s := syntax{file: name, set: token.NewFileSet()}
	f, err := parser.ParseFile(s.set, name, body, 0)
	if err != nil {
		return nil, err
	}
	s.imports(f)
	var tests []review.Test
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Body == nil || fn.Type.Results != nil {
			continue
		}
		suffix, ok := strings.CutPrefix(fn.Name.Name, "Test")
		first, _ := utf8.DecodeRuneInString(suffix)
		if !ok || unicode.IsLower(first) {
			continue
		}
		param, ok := s.parameter(fn.Type)
		if !ok {
			continue
		}
		t := review.Test{Name: fn.Name.Name, At: s.location(fn), Empty: empty(fn.Body, param)}
		var b bytes.Buffer
		if err := format.Node(&b, s.set, fn.Body); err == nil {
			t.Fingerprint = fmt.Sprintf("%x", sha256.Sum256(b.Bytes()))
		}
		s.block(fn.Body, param, false, &t)
		tests = append(tests, t)
	}
	return tests, nil
}

func (s syntax) parameter(fn *ast.FuncType) (*ast.Ident, bool) {
	if fn.Params.NumFields() != 1 {
		return nil, false
	}
	field := fn.Params.List[0]
	p, ok := field.Type.(*ast.StarExpr)
	if !ok {
		return nil, false
	}
	var id *ast.Ident
	if len(field.Names) == 1 {
		id = field.Names[0]
	}
	switch x := p.X.(type) {
	case *ast.SelectorExpr:
		pkg, ok := x.X.(*ast.Ident)
		return id, ok && pkg.Name == s.testing && x.Sel.Name == "T"
	case *ast.Ident:
		return id, s.testing == "." && x.Name == "T"
	}
	return nil, false
}

func method(c *ast.CallExpr, param *ast.Ident) string {
	x, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || param == nil || param.Obj == nil {
		return ""
	}
	id, ok := x.X.(*ast.Ident)
	if ok && id.Obj == param.Obj {
		return x.Sel.Name
	}
	return ""
}

func empty(b *ast.BlockStmt, param *ast.Ident) bool {
	for _, stmt := range b.List {
		ex, ok := stmt.(*ast.ExprStmt)
		if !ok {
			return false
		}
		call, ok := ex.X.(*ast.CallExpr)
		if !ok {
			return false
		}
		switch method(call, param) {
		case "Log", "Logf", "Parallel", "Helper":
			for _, arg := range call.Args {
				if _, ok := arg.(*ast.BasicLit); !ok {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

func (s syntax) global(c *ast.CallExpr) bool {
	x, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := x.X.(*ast.Ident)
	if !ok || pkg.Name != s.os || pkg.Obj != nil {
		return false
	}
	switch x.Sel.Name {
	case "Setenv", "Unsetenv", "Clearenv", "Chdir":
		return true
	}
	return false
}

// A literal registered with Cleanup or called by defer belongs to the
// same test, even when it is registered before Parallel. Visit only those
// bodies here. Run callbacks have their own test parameter and scope.
func testCalls(body *ast.BlockStmt, param *ast.Ident, visit func(*ast.CallExpr, string)) {
	follow := func(expr ast.Expr) {
		if fn, ok := ast.Unparen(expr).(*ast.FuncLit); ok {
			testCalls(fn.Body, param, visit)
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch c := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.DeferStmt:
			follow(c.Call.Fun)
		case *ast.CallExpr:
			name := method(c, param)
			if name == "Cleanup" && len(c.Args) == 1 {
				follow(c.Args[0])
			}
			visit(c, name)
		}
		return true
	})
}

// A parallel parent constrains its descendants; a parallel child does not
// contaminate its parent or a sequential sibling. Check both call orders.
func (s syntax) block(body *ast.BlockStmt, param *ast.Ident, parallel bool, t *review.Test) {
	var writes []string
	var children []*ast.FuncLit
	testCalls(body, param, func(c *ast.CallExpr, name string) {
		switch name {
		case "Parallel":
			parallel = true
		case "Setenv", "Chdir":
			writes = append(writes, s.location(c))
		case "Run":
			if len(c.Args) == 2 {
				if fn, ok := ast.Unparen(c.Args[1]).(*ast.FuncLit); ok {
					children = append(children, fn)
				}
			}
		default:
			if s.global(c) {
				writes = append(writes, s.location(c))
			}
		}
	})
	if parallel {
		t.Conflicts = append(t.Conflicts, writes...)
	}
	for _, fn := range children {
		if id, ok := s.parameter(fn.Type); ok {
			s.block(fn.Body, id, parallel, t)
		}
	}
}

func (s *syntax) imports(f *ast.File) {
	for _, i := range f.Imports {
		p := strings.Trim(i.Path.Value, "\"`")
		alias := p
		if i.Name != nil {
			alias = i.Name.Name
		}
		switch p {
		case "testing":
			s.testing = alias
		case "os":
			s.os = alias
		}
	}
}
