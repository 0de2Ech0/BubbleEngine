// Package bed builds disposable Go debugging inputs in memory. It cannot
// select a root, run a process or read or publish verification evidence.
package bed

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/gosyntax"
	"example.org/bubbleengine/internal/selection/model"
)

// Watch is a single diagnostic point in a handwritten production file.
type Watch struct {
	File  string   `json:"file"`
	Line  int      `json:"line"`
	Names []string `json:"names"`
}

// Strip returns an independent change only if a draft contains markers.
// Keep all newline bytes. Neither source hashes nor a view's original buffers
// may be changed through a shared backing array.
func Strip(b model.Bubble) (model.Bubble, []Watch, error) {
	var points []Watch
	for _, name := range model.Keys(b.Files) {
		data := b.Files[name]
		if !strings.HasSuffix(name, ".go") || !bytes.Contains(data, []byte("bed:")) {
			continue
		}
		marks, err := markers(name, data)
		if err != nil {
			return b, nil, err
		}
		if len(marks) == 0 {
			continue
		}
		if len(points) == 0 {
			b.Files = maps.Clone(b.Files)
		}
		b.Files[name] = project(data, marks, false)
		points = append(points, marks...)
	}
	return b, points, nil
}

// StripTree follows edited child pins only, including explicit additions.
// A snapshot or recipe is already a fixed input and must pass normal checks.
func StripTree(db model.Catalog, b model.Bubble, original model.Bubble) (model.Bubble, error) {
	b, _, err := Strip(b)
	if err != nil {
		return b, err
	}
	for i, s := range b.Slots {
		if i >= len(original.Slots) || original.Slots[i].ID != s.ID {
			return b, fmt.Errorf("unexpected draft topology")
		}
		old := original.Slots[i].Ref
		if old == s.Ref {
			continue
		}
		next, err := StripTree(db, db[s.Ref], db[old])
		if err != nil {
			return b, fmt.Errorf("%s: %w", s.ID, err)
		}
		if ref := db.Put(next); ref != s.Ref {
			b.Slots = slices.Clone(b.Slots)
			b.Slots[i].Ref = ref
		}
	}
	return b, nil
}

func markers(name string, src []byte) ([]Watch, error) {
	set := token.NewFileSet()
	f, err := parser.ParseFile(set, name, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var marks []Watch
	for _, g := range f.Comments {
		for _, c := range g.List {
			text, ok := gosyntax.BED(c.Text)
			if !ok {
				continue
			}
			pos := set.PositionFor(c.Pos(), false)
			start := pos.Offset - pos.Column + 1
			if len(bytes.TrimSpace(src[start:pos.Offset])) != 0 {
				return nil, fmt.Errorf("%s:%d: BED watch needs its own statement line", name, pos.Line)
			}
			names, err := variables(text)
			if err != nil {
				return nil, fmt.Errorf("%s:%d: %w", name, pos.Line, err)
			}
			marks = append(marks, Watch{name, pos.Line, names})
		}
	}
	if len(marks) > 0 {
		if strings.HasSuffix(name, "_test.go") {
			return nil, fmt.Errorf("%s: BED markers belong in production drafts", name)
		}
		if err := statementLines(name, project(src, marks, true), marks); err != nil {
			return nil, err
		}
	}
	return marks, nil
}

func variables(text string) ([]string, error) {
	kind, rest, ok := strings.Cut(strings.ReplaceAll(text, "\t", " "), " ")
	if !ok || kind != "watch" {
		return nil, fmt.Errorf("expected //bed:watch variable[, variable ...]")
	}
	var names []string
	for _, field := range strings.Split(rest, ",") {
		name := strings.TrimSpace(field)
		if !token.IsIdentifier(name) || name == "_" || slices.Contains(names, name) || slices.Contains([]string{"nil", "iota", "true", "false"}, name) {
			return nil, fmt.Errorf("BED permits distinct variable names only, got %q", name)
		}
		names = append(names, name)
	}
	return names, nil
}

// Reparse the actual insertion. Bounds on a block alone would also allow
// expressions, the space before the first case, or a label's statement.
func statementLines(name string, src []byte, marks []Watch) error {
	set := token.NewFileSet()
	f, err := parser.ParseFile(set, name, src, parser.SkipObjectResolution)
	if err != nil {
		return fmt.Errorf("BED watch needs its own statement line: %w", err)
	}
	calls := map[int]int{}
	ast.Inspect(f, func(node ast.Node) bool {
		var list []ast.Stmt
		switch x := node.(type) {
		case *ast.BlockStmt:
			list = x.List
		case *ast.CaseClause:
			list = x.Body
		case *ast.CommClause:
			list = x.Body
		}
		for _, stmt := range list {
			if e, ok := stmt.(*ast.ExprStmt); ok {
				if c, ok := e.X.(*ast.CallExpr); ok {
					if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "beDebugWatch" {
						calls[set.PositionFor(id.Pos(), false).Line]++
					}
				}
			}
		}
		return true
	})
	for _, m := range marks {
		if calls[m.Line] != len(m.Names) {
			return fmt.Errorf("%s:%d: BED watch needs its own statement line", name, m.Line)
		}
	}
	return nil
}

// Project by physical line, not byte offset. Packing may have rewritten
// import paths above the marker. Never emit a //line directive.
func project(src []byte, marks []Watch, trace bool) []byte {
	lines := bytes.Split(src, []byte{'\n'})
	for _, m := range marks {
		var b bytes.Buffer
		if trace {
			for _, id := range m.Names {
				fmt.Fprintf(&b, "beDebugWatch(%q,%d,%q,%s);", path.Clean(m.File), m.Line, id, id)
			}
		}
		if bytes.HasSuffix(lines[m.Line-1], []byte{'\r'}) {
			b.WriteByte('\r')
		}
		lines[m.Line-1] = b.Bytes()
	}
	return bytes.Join(lines, []byte{'\n'})
}
