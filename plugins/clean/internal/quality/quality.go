// Package quality reports Go source and coverage hints from supplied bytes and facts.
package quality

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"strings"
)

// Expectation is a consumer-designated negative case from "be bind .".
// Keep the v1 wire type name in diagnostics. The reader never interprets a verifier.
type Expectation = expectation

type expectation struct {
	ID, Target, Timing, Check string
	With                      map[string]string
}

// DecodeExpectation checks the consumer's negative-case binding.
func DecodeExpectation(data []byte) (*Expectation, error) {
	var e expectation
	if err := json.Unmarshal(data, &e); err != nil {
		return nil, err
	}
	w := e.With
	if e.ID == "" || e.Target != "self" || e.Timing != "architecture" || e.Check == "" ||
		len(w) != 5 || w["offer"] == "" || w["check"] == "" || w["probe"] == "" || w["case"] == "" || w["want"] == "" {
		return nil, fmt.Errorf("expected a root coverage binding with offer, check, probe, case and want")
	}
	return &e, nil
}

// Matches checks one concrete, root-owned test attachment, including both
// versions. A match says nothing about the outcome of a test run.
func (e *expectation) Matches(f map[string]string) bool {
	w := e.With
	return f["kind"] == "binding" && f["owner"] == "." && f["timing"] == "test" && f["port"] == w["offer"] &&
		f["input"] == w["case"] && f["want"] == w["want"] && f["probe"] == w["probe"] && f["check"] == w["check"] && f["id"] != ""
}

// BoundBy compares the complete arguments as well as the architecture rule ID.
func (e *expectation) BoundBy(raw json.RawMessage) bool {
	var a expectation
	return json.Unmarshal(raw, &a) == nil && a.ID == e.ID && a.Target == e.Target && a.Timing == e.Timing && a.Check == e.Check && maps.Equal(a.With, e.With)
}

// Function measures a named declaration at its physical, unremapped location.
type Function struct {
	At, Name             string
	Score, Lines         int
	Exported, Documented bool
}

// Survey collects optional hints from verified source bytes.
type Survey struct {
	Parsed, Public, Docs int
	Functions            []Function
	Invalid              []string
}

// Observe parses the very bytes the walker hashed. Never reopen paths from a
// view or parse modified files. Include all build targets in the tree.
func (q *Survey) Observe(name string, body []byte) {
	set := token.NewFileSet()
	f, err := parser.ParseFile(set, name, body, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		q.Invalid = append(q.Invalid, name)
		return
	}
	q.Parsed++
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		documented := fn.Doc != nil && strings.TrimSpace(fn.Doc.Text()) != ""
		if fn.Name.IsExported() {
			q.Public++
			if documented {
				q.Docs++
			}
		}
		score := 1
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch a := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
				score++
			case *ast.CaseClause:
				if a.List != nil {
					score++
				}
			case *ast.CommClause:
				if a.Comm != nil {
					score++
				}
			case *ast.BinaryExpr:
				if a.Op == token.LAND || a.Op == token.LOR {
					score++
				}
			}
			return true
		})
		start := set.PositionFor(fn.Pos(), false).Line
		at := fmt.Sprintf("%s:%d", name, start)
		q.Functions = append(q.Functions, Function{at, fn.Name.Name, score, set.PositionFor(fn.End(), false).Line - start + 1, fn.Name.IsExported(), documented})
	}
}
