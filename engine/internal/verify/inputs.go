package verify

import (
	"fmt"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

func caseName(name, prefix string) bool {
	suffix, ok := strings.CutPrefix(name, prefix)
	r, _ := utf8.DecodeRuneInString(suffix)
	return ok && !unicode.IsLower(r)
}

// Go also accepts TestMain(*testing.T) as an ordinary test. The runner
// takes *testing.M, possibly via a named or dot import.
func packageRunner(fn *ast.FuncDecl) bool {
	if fn.Name.Name != "TestMain" || fn.Type.Params.NumFields() != 1 {
		return false
	}
	ptr, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	switch x := ptr.X.(type) {
	case *ast.Ident:
		return x.Name == "M"
	case *ast.SelectorExpr:
		return x.Sel.Name == "M"
	}
	return false
}

func inMode(name, mode string) bool {
	if mode == "all" || strings.HasPrefix(name, "TestBEShared_") {
		return true
	}
	external := strings.HasPrefix(name, "TestBEExternal_")
	return mode == "external" && external || mode == "internal" && !external
}

// Enumerating declarations catches a successful TestMain that silently
// bypassed the runner. Native helper functions and benchmarks are not tests.
func requirements(v emit.View, idx Index, id, mode string) ([]string, error) {
	var ids []string
	add := func(name string) {
		if inMode(name, mode) {
			ids = append(ids, id+"::"+name)
		}
	}
	for _, name := range idx.Units[id].TestFiles {
		item := v.Files[name]
		file, err := parser.ParseFile(token.NewFileSet(), name, item.Data, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			n := fn.Name.Name
			if packageRunner(fn) {
				continue
			}
			if strings.HasPrefix(n, "TestBE") && !item.Generated {
				return nil, fmt.Errorf("%s: test prefix TestBE is reserved for generated checks", name)
			}
			if caseName(n, "Test") || caseName(n, "Fuzz") {
				add(n)
			}
		}
		for _, ex := range doc.Examples(file) {
			if ex.Output != "" || ex.EmptyOutput {
				add("Example" + ex.Name)
			}
		}
	}
	slices.Sort(ids)
	return ids, nil
}

// Reuse only known input-bounded tests in trusted projects. In particular
// arbitrary file reads, network calls, time and unclassified dependencies
// require a fresh run, even if a previous invocation was successful.
// Keep go/parser out: ParseFile with a nil source reads from disk directly.
func unstable(idx Index, id string) string {
	if pkg, name := untracked(idx, id); pkg != "" {
		return "untracked effects via " + pkg + " -> " + name
	}
	return ""
}

func untracked(idx Index, id string) (string, string) {
	for _, pkg := range idx.Units[id].Closure {
		u := idx.Units[pkg]
		imports := u.Imports
		if pkg == id {
			imports = slices.Concat(imports, u.TestImports)
		}
		for _, name := range imports {
			if idx.Units[name] != nil {
				continue
			}
			switch name {
			case "testing", "bytes", "cmp", "embed", "encoding", "encoding/json", "encoding/hex", "encoding/base64", "crypto/sha256",
				"errors", "fmt", "go/ast", "go/doc", "go/token", "go/format", "go/printer",
				"io", "io/fs", "maps", "math", "math/big", "path", "reflect", "regexp", "slices", "sort", "strconv",
				"strings", "unicode", "unicode/utf8":
				continue
			}
			return pkg, name
		}
	}
	return "", ""
}

func testKey(unit *Unit, environment, mode string) string {
	return model.Digest(model.Encode([]string{unit.Key, environment, mode}))
}

type proof struct {
	Key string `json:"key"`
	Raw []byte `json:"events"`
}

func pack(key string, raw []byte) []byte { return model.Encode(proof{key, raw}) }

func replay(data []byte, key, pkg string, required []string) (Verification, bool) {
	var p proof
	if model.Decode(data, &p) != nil || p.Key != key {
		return Verification{}, false
	}
	v, err := TestResults(p.Raw, true)
	return v, err == nil && len(v.streams) == 1 && confirm(v, pkg, required) == nil
}
