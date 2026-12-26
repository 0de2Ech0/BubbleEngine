package gosyntax

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
)

// RewriteImports changes only import path literals. Token offsets refer to
// the original bytes even after //line directives. Never reformat a user's
// source or interpret an import-looking string in a test or comment.
func RewriteImports(name string, src []byte, resolve func(string) (string, error)) ([]byte, error) {
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, name, src, parser.ImportsOnly|parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	return ProjectImports(set, src, file.Imports, resolve)
}

// ProjectImports uses the adapter's private syntax tree. Keep that tree's
// literals consistent with the result while retaining the input positions
// for diagnostics. Neither the original bytes nor any other tokens change.
func ProjectImports(set *token.FileSet, src []byte, specs []*ast.ImportSpec, resolve func(string) (string, error)) ([]byte, error) {
	var out bytes.Buffer
	last := 0
	for _, spec := range specs {
		literal := spec.Path.Value
		value, err := strconv.Unquote(literal)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", set.PositionFor(spec.Path.Pos(), false), err)
		}
		next, err := resolve(value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", set.PositionFor(spec.Path.Pos(), false), err)
		}
		if next == value {
			continue
		}
		off := set.File(spec.Path.Pos()).Offset(spec.Path.Pos())
		// Escaped local spellings and raw carriage returns have no unique
		// inverse. Reject them instead of silently changing the stored bytes.
		if value != literal[1:len(literal)-1] || !bytes.HasPrefix(src[off:], []byte(literal)) ||
			bytes.ContainsAny([]byte(next), "\"`\\\r\n") {
			return nil, fmt.Errorf("%s: use an unescaped import path for %q", set.PositionFor(spec.Path.Pos(), false), value)
		}
		out.Write(src[last : off+1])
		out.WriteString(next)
		spec.Path.Value = literal[:1] + next + literal[len(literal)-1:]
		last = off + len(literal) - 1
	}
	if last == 0 {
		return src, nil
	}
	out.Write(src[last:])
	return out.Bytes(), nil
}
