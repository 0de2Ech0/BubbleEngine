package boundary

import (
	"regexp"
	"strconv"
	"strings"
)

// Port identifies a public promise independently of the implementation.
type Port struct {
	Failures []Failure         `json:"failures,omitempty"`
	ID       string            `json:"id"`
	Dir      string            `json:"dir"`
	Sig      string            `json:"sig"`
	Impl     string            `json:"impl,omitempty"`
	Imports  map[string]string `json:"imports,omitempty"`
}

// Failure is an explicitly named public result, never inferred from an
// error message. MaxAttempts includes the first call. Permission is inert
// until an owner chooses a matching policy at a concrete position.
type Failure struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	RepeatSafe  bool   `json:"repeatSafe,omitempty"`
	MaxAttempts int    `json:"maxAttempts,omitempty"`
	MayRecover  bool   `json:"mayRecover,omitempty"`
}

func (p Port) Failure(id string) (Failure, bool) {
	for _, f := range p.Failures {
		if f.ID == id {
			return f, true
		}
	}
	return Failure{}, false
}

var qualifier = regexp.MustCompile(`[\pL_][\pL\p{Nd}_]*\.`)

// TypeID qualifies symbolic names in a supplied key. It neither parses
// function declarations nor decides language-level type equivalence.
func (p Port) TypeID() string {
	if len(p.Imports) == 0 || !strings.Contains(p.Sig, ".") {
		return p.Sig
	}
	// Adjacent qualified types often name the same package. Keep the
	// quoted name local to this signature and its import map.
	var last, quoted string
	return qualifier.ReplaceAllStringFunc(p.Sig, func(prefix string) string {
		if prefix != last {
			last = prefix
			quoted = strconv.Quote(p.Imports[strings.TrimSuffix(prefix, ".")]) + "."
		}
		return quoted
	})
}

// Structural supplies only the facts available in an unexpanded catalog.
// A raw declaration is not a resolved type. Semantic checks on both
// rendered modules are required before a draft can pass or be adopted.
func Structural(ports []Port) []Port {
	out := make([]Port, len(ports))
	for i, p := range ports {
		out[i] = Port{ID: p.ID, Dir: p.Dir}
	}
	return out
}
