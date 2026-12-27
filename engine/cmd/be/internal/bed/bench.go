package bed

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/types"
	"strconv"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

// Only predeclared scalar values can be shared between calls. Reject
// package declarations that change the meaning of a generated literal.
func benchNames(u *unit) error {
	for _, d := range u.ast.Decls {
		var ids []*ast.Ident
		switch x := d.(type) {
		case *ast.FuncDecl:
			if x.Recv == nil {
				ids = append(ids, x.Name)
			}
		case *ast.GenDecl:
			for _, spec := range x.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					ids = append(ids, s.Name)
				case *ast.ValueSpec:
					ids = append(ids, s.Names...)
				}
			}
		}
		for _, id := range ids {
			if types.Universe.Lookup(id.Name) != nil || id.Name == "BenchmarkBubble" {
				return fmt.Errorf("%s: benchmark cannot isolate shadowed name %s", u.name, id.Name)
			}
		}
	}
	return nil
}

// The target and every stub share the same value boundary. Only a final
// error may be an interface, and it is never a shared input from JSON.
func scalarTypes(list *ast.FieldList, results bool) ([]string, error) {
	var names []string
	if list == nil {
		return nil, nil
	}
	for _, f := range list.List {
		id, ok := f.Type.(*ast.Ident)
		if !ok {
			return nil, fmt.Errorf("benchmark needs immutable scalar values")
		}
		for range max(1, len(f.Names)) {
			obj := types.Universe.Lookup(id.Name)
			if results && len(names) == list.NumFields()-1 && id.Name == "error" {
				names = append(names, id.Name)
				continue
			}
			if obj == nil {
				return nil, fmt.Errorf("benchmark cannot share %s", id.Name)
			}
			t, ok := obj.Type().(*types.Basic)
			if !ok || t.Info()&(types.IsBoolean|types.IsInteger|types.IsString) == 0 || t.Kind() == types.Uintptr {
				return nil, fmt.Errorf("unsupported benchmark type %s", id.Name)
			}
			names = append(names, id.Name)
		}
	}
	return names, nil
}

// Turn validated data into typed Go literals outside the generated code.
// Neither a decoder nor untrusted fragments of syntax enter the loop.
func literal(typ string, raw json.RawMessage) (string, error) {
	s := strings.TrimSpace(string(raw))
	switch typ {
	case "bool":
		if s == "true" || s == "false" {
			return s, nil
		}
	case "string":
		var value string
		if strings.HasPrefix(s, "\"") && json.Unmarshal(raw, &value) == nil {
			return strconv.Quote(value), nil
		}
	default:
		t := types.Universe.Lookup(typ).Type().(*types.Basic)
		bits := int(types.SizesFor("gc", "amd64").Sizeof(t)) * 8
		var err error
		if t.Info()&types.IsUnsigned != 0 {
			_, err = strconv.ParseUint(s, 10, bits)
		} else {
			_, err = strconv.ParseInt(s, 10, bits)
		}
		if err == nil {
			return typ + "(" + s + ")", nil
		}
	}
	return "", fmt.Errorf("expected a %s literal", typ)
}

func literals(names []string, values []json.RawMessage) ([]string, error) {
	if len(names) != len(values) {
		return nil, fmt.Errorf("expected %d values", len(names))
	}
	var out []string
	for i, raw := range values {
		s, err := literal(names[i], raw)
		if err != nil {
			return nil, fmt.Errorf("value %d: %w", i, err)
		}
		out = append(out, s)
	}
	return out, nil
}

func outputs(sig *ast.FuncType) ([]string, bool, error) {
	out, err := scalarTypes(sig.Results, true)
	if len(out) > 0 && out[len(out)-1] == "error" {
		return out[:len(out)-1], true, err
	}
	return out, false, err
}

func setupStub(src *strings.Builder, s emit.Stub, plan beDebugPlan) error {
	r, ok := plan.Stubs[s.Name]
	if !ok {
		return fmt.Errorf("missing fixed reply")
	}
	// Debug creates a distinct text error per call. Sharing its identity
	// can change a branch, while constructing it would time the stub.
	if r.Error != "" {
		return fmt.Errorf("benchmark requires nil or a declared failure, text errors have per-call identity")
	}
	expr, err := parser.ParseExpr(s.Signature)
	sig, ok := expr.(*ast.FuncType)
	if err != nil || !ok {
		return fmt.Errorf("unsupported stub signature")
	}
	if _, err = scalarTypes(sig.Params, false); err != nil {
		return err
	}
	names, _, err := outputs(sig)
	if err != nil {
		return err
	}
	fixed, err := literals(names, r.Values)
	if err != nil {
		return err
	}
	if s.Error {
		code := "nil"
		if r.Failure != "" {
			code = s.Codes[r.Failure]
		}
		fixed = append(fixed, code)
	}
	for i, value := range fixed {
		fmt.Fprintf(src, "%s = %s\n", s.Fixed[i], value)
	}
	return nil
}

func benchmark(pkg string, sig *ast.FuncType, plan beDebugPlan, shell emit.DebugShell, expect string) ([]byte, error) {
	in, err := scalarTypes(sig.Params, false)
	if err != nil {
		return nil, err
	}
	args, err := literals(in, plan.Args)
	if err != nil {
		return nil, fmt.Errorf("arguments: %w", err)
	}
	out, hasErr, err := outputs(sig)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 && !hasErr {
		return nil, fmt.Errorf("benchmark requires a result to check")
	}
	want, err := reply(emit.Stub{Values: len(out), Error: hasErr, Failures: model.Keys(shell.Codes)}, expect)
	if err != nil {
		return nil, fmt.Errorf("expected output: %w", err)
	}
	if want.Error != "" {
		return nil, fmt.Errorf("expect a direct public failure, never error text")
	}
	expected, err := literals(out, want.Values)
	if err != nil {
		return nil, fmt.Errorf("expected output: %w", err)
	}
	if hasErr {
		code := "nil"
		if want.Failure != "" {
			code = shell.Codes[want.Failure]
		}
		expected = append(expected, code)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "package %s\nimport beDebugTesting \"testing\"\n", pkg)
	b.WriteString("func BenchmarkBubble(beDebugB *beDebugTesting.B){\n")
	for _, s := range shell.Stubs {
		if err := setupStub(&b, s, plan); err != nil {
			return nil, fmt.Errorf("stub %s: %w", s.Name, err)
		}
	}
	for i, value := range args {
		args[i] = fmt.Sprintf("beDebugArg%d", i)
		fmt.Fprintf(&b, "%s:=%s\n", args[i], value)
	}
	var got, checks []string
	for i, value := range expected {
		n := fmt.Sprintf("beDebugGot%d", i)
		got = append(got, n)
		checks = append(checks, n+" != "+value)
	}
	call := plan.Entry + "(" + strings.Join(args, ",") + ")"
	results := strings.Join(got, ",")
	check := "if " + strings.Join(checks, " || ") + " {beDebugB.Fatal(\"unexpected benchmark result: \"," + results + ")}\n"
	fmt.Fprintf(&b, "%s:=%s\n%sbeDebugB.ReportAllocs()\nfor beDebugB.Loop(){%s = %s}\n%s}\n", results, call, check, results, call, check)
	return format.Source([]byte(b.String()))
}
