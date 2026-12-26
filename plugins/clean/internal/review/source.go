package review

import (
	"fmt"
	"maps"
	"strings"
)

// Checkout covers the complete disk walk, even when findings are scoped.
type Checkout struct {
	Total       int      `json:"total"`
	Matched     int      `json:"matched"`
	Extra       int      `json:"extra"`
	Special     int      `json:"special"`
	Drift       []Drift  `json:"drift"`
	Sources     int      `json:"sources"`
	Parsed      int      `json:"parsed"`
	Public      int      `json:"public"`
	Documented  int      `json:"documented"`
	TestFiles   int      `json:"testFiles"`
	ParsedTests int      `json:"parsedTests"`
	Tests       int      `json:"tests"`
	Samples     []Source `json:"-"`
}

// Drift explains why the projected file cannot contribute source evidence.
type Drift struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

// Source carries facts for one matched, parsed file. It contains no source
// bytes or parser objects. Test body fingerprints are local hints only.
type Source struct {
	Path        string
	Identifiers map[string]bool
	Functions   []Function
	Tests       []Test
}

// Function contains physical source metrics for an ordinary declaration.
type Function struct {
	At, Name             string
	Score, Lines         int
	Exported, Documented bool
}

// Test identifies a top-level test and its direct syntax signals.
type Test struct {
	At, Name, Fingerprint string
	Empty                 bool
	Conflicts             []string
}

func (r *Report) sources(v View, c *Checkout, opt Options) {
	r.wireUsage(v, c)
	for _, d := range c.Drift {
		r.add("code", "excluded-file", v.Files[d.Path].Owner, d.Path, "Excluded from source statistics: "+d.Kind+".")
	}
	type identity struct{ owner, hash string }
	seen := map[identity]string{}
	for _, s := range c.Samples {
		at := v.Files[s.Path].Owner
		r.functions(s, at, opt)
		for _, t := range s.Tests {
			if t.Empty {
				r.add("test", "empty-test", at, t.At, t.Name+" has no statements beyond logging or test setup markers.")
			}
			for _, where := range t.Conflicts {
				r.add("test", "parallel-global", at, where, t.Name+" changes process state in a parallel test or its descendant. Check control flow.")
			}
			// Compare within one use only. Repeated materializations of the same
			// source in two slots are independent obligations.
			key := identity{at, t.Fingerprint}
			if !t.Empty && key.hash != "" {
				if prior := seen[key]; prior != "" {
					r.add("test", "same-body", at, t.At, t.Name+" has the same body as "+prior+". Check build constraints and case names before deduplicating.")
				} else {
					seen[key] = strings.Join([]string{t.At, t.Name}, " ")
				}
			}
		}
	}
}

// Consider a local need unused only if every projected handwritten Go
// file at that exact position (including tests) was available for review.
func (r *Report) wireUsage(v View, c *Checkout) {
	want := map[string]int{}
	names := map[string]map[string]bool{}
	for file, f := range v.Files {
		if f.Source(file) {
			want[f.Owner]++
		}
	}
	for _, s := range c.Samples {
		at := v.Files[s.Path].Owner
		if s.Identifiers == nil {
			continue
		}
		if names[at] == nil {
			names[at] = map[string]bool{}
		}
		maps.Copy(names[at], s.Identifiers)
		want[at]--
	}
	for _, p := range v.Facts {
		at, port := p["at"], p["port"]
		if p["kind"] == "port" && p["direction"] == "need" && names[at] != nil && want[at] == 0 && !names[at][port] {
			r.add("architecture", "unused-need", at, at+"."+port, "No reference in matched handwritten Go or tests. Check generated consumers before removing the wire.")
		}
	}
}

func (r *Report) functions(s Source, at string, opt Options) {
	for _, f := range s.Functions {
		if f.Score > opt.Complexity {
			r.add("code", "complex", at, f.At, fmt.Sprintf("%s has complexity %d. Separate decisions with independent reasons to change.", f.Name, f.Score))
		}
		if f.Lines > opt.Lines {
			r.add("code", "long", at, f.At, fmt.Sprintf("%s spans %d physical lines.", f.Name, f.Lines))
		}
		if f.Exported && !f.Documented {
			r.add("code", "undocumented", at, f.At, f.Name+" has no nonempty doc comment.")
		}
	}
}
