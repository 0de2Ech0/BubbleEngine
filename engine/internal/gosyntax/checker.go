package gosyntax

import (
	"example.org/bubbleengine/internal/selection/model"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
)

func readLiteral(call *ast.CallExpr, read string) error {
	if len(call.Args) != 1 {
		return fmt.Errorf("ReadRule expects one string literal")
	}
	arg, ok := call.Args[0].(*ast.BasicLit)
	if !ok || arg.Kind != token.STRING {
		return fmt.Errorf("ReadRule needs a string literal")
	}
	name, err := strconv.Unquote(arg.Value)
	if err != nil || name != read || read == "" {
		return fmt.Errorf("read %s not granted", arg.Value)
	}
	return nil
}

// A restricted, trusted Go package. No callbacks, dynamic imports, aliased
// checker functions, foreign calls or arbitrary filesystem access.
func CheckerCalls(files map[string][]byte, read string) (map[string][]string, error) {
	calls := map[string][]string{}
	funcs := map[string]*ast.FuncDecl{}
	for _, name := range model.Keys(files) {
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		if strings.HasSuffix(name, "_test.go") {
			return nil, fmt.Errorf("%s: use verifier examples instead of custom test drivers", name)
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, files[name], parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, im := range file.Imports {
			pkg, err := strconv.Unquote(im.Path.Value)
			if err != nil || pkg != "errors" {
				return nil, fmt.Errorf("%s: unsupported checker capability via import %s", name, im.Path.Value)
			}
		}
		for _, group := range file.Comments {
			for _, c := range group.List {
				if strings.HasPrefix(c.Text, "//go:") {
					return nil, fmt.Errorf("%s: unsupported checker directive", name)
				}
			}
		}
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				n := d.Name.Name
				if n == "init" || n == "ReadRule" || d.Recv != nil || d.Body == nil || d.Type.TypeParams != nil {
					return nil, fmt.Errorf("%s: unsupported checker function %s", name, n)
				}
				if funcs[n] != nil {
					return nil, fmt.Errorf("%s: duplicate checker function %s", name, n)
				}
				funcs[n] = d
			case *ast.GenDecl:
				if d.Tok != token.IMPORT && d.Tok != token.CONST {
					return nil, fmt.Errorf("%s: only checker functions and constants are supported", name)
				}
			}
		}
	}
	for _, name := range model.Keys(funcs) {
		var err error
		direct := map[*ast.Ident]bool{}
		ast.Inspect(funcs[name].Body, func(n ast.Node) bool {
			if err != nil {
				return false
			}
			switch x := n.(type) {
			case *ast.GoStmt, *ast.ChanType, *ast.SendStmt, *ast.SelectStmt:
				err = fmt.Errorf("unsupported concurrency capability")
			case *ast.DeferStmt, *ast.FuncLit, *ast.FuncType:
				err = fmt.Errorf("unsupported deferred or dynamic checker call")
			case *ast.CallExpr:
				if id, ok := x.Fun.(*ast.Ident); ok {
					direct[id] = true
					calls[name] = append(calls[name], id.Name)
					switch id.Name {
					case "print", "println", "panic", "recover":
						err = fmt.Errorf("unsupported operation %s", id.Name)
					case "ReadRule":
						err = readLiteral(x, read)
					}
				}
			case *ast.Ident:
				if !direct[x] && (funcs[x.Name] != nil || x.Name == "ReadRule") {
					err = fmt.Errorf("indirect use of %s is not supported", x.Name)
				}
			}
			return err == nil
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	return calls, nil
}
