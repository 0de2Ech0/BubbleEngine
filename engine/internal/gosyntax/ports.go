// Package gosyntax reads Go spellings and restricted verifier source.
// It does not select versions or grant capabilities.
package gosyntax

import (
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/boundary"
)

func Package(name string) bool { return token.IsIdentifier(name) && name != "_" }
func Public(name string) bool  { return token.IsIdentifier(name) && token.IsExported(name) }
func Private(name string) bool { return Package(name) && !token.IsExported(name) }

const FactsSignature = "func(int, map[string]int, int) (bool, error)"
const VerificationSignature = "func(int, int, int) (bool, error)"

// Scalar describes the observations that need no application probe.
func Scalar(signature string) (supported, boolean bool) {
	boolean = signature == "func(int) (bool, error)"
	return boolean || signature == "func(int) (int, error)", boolean
}

// Canonical erases layout, not the identity of a named type.
func Canonical(sig string) string {
	if src, err := format.Source([]byte("type Signature " + sig)); err == nil {
		return strings.TrimSpace(strings.TrimPrefix(string(src), "type Signature "))
	}
	return sig
}

// Signatures is for restricted verifiers, where external type imports
// are forbidden. Business types are resolved in their respective modules.
func Signatures(ports []boundary.Port) []boundary.Port {
	result := slices.Clone(ports)
	for i, p := range ports {
		result[i].Sig = Canonical(p.Sig)
	}
	return result
}

var builtinAlias = regexp.MustCompile(`\b(byte|rune)\b`)

// Fits only rules out definite mismatches. A type alias can denote an
// entire slice, map or pointer. Go type checking follows in the fixed module.
func Fits(p, q boundary.Port) bool {
	// Identical unqualified spellings stay equal after formatting.
	// Imported names still need their respective package identities.
	if p.Sig == q.Sig && len(p.Imports) == 0 && len(q.Imports) == 0 {
		return true
	}
	p.Sig, q.Sig = Canonical(p.Sig), Canonical(q.Sig)
	if p.TypeID() == q.TypeID() {
		return true
	}
	if len(p.Imports)+len(q.Imports) == 0 && !builtinAlias.MatchString(p.Sig+" "+q.Sig) {
		return false
	}
	// Count fields in the signature itself, never commas in nested types.
	a, err := parser.ParseExpr(p.Sig)
	if err != nil {
		return false
	}
	b, err := parser.ParseExpr(q.Sig)
	if err != nil {
		return false
	}
	x, ok := a.(*ast.FuncType)
	y, valid := b.(*ast.FuncType)
	return ok && valid && x.Params.NumFields() == y.Params.NumFields() && x.Results.NumFields() == y.Results.NumFields()
}

// Key normalizes spelling for display and comparisons within a module.
// CheckTransition resolves named types independently on both sides.
func Key(p boundary.Port) string {
	p.Sig = Canonical(p.Sig)
	return p.TypeID()
}
