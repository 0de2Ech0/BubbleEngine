package emit

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"example.org/bubbleengine/internal/gosyntax"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

func (v *View) testHooks(p *graph.Position, pkg string) error {
	f := goFile{pkg: pkg}
	if v.Checkers[p.Ref] == p {
		if err := v.grant(p, p); err != nil {
			return err
		}
		f.examples(p)
	}
	for _, group := range groupTests(p) {
		h := group[0]
		end, err := h.Owner.Offer(h.Target)
		if err != nil {
			return err
		}
		name, label := v.attribute(group, p, path.Join(v.Module, p.Dir), end.Port.ID)
		fmt.Fprintf(&f.body, "func %s(t *%s.T){\n", name, f.use("testing"))
		if h.ProbeAt != nil {
			if err := v.observationTest(&f, p, h, end.Port, label); err != nil {
				return err
			}
			continue
		}
		fmt.Fprintf(&f.body, "got,err:=%s(%d)\n", end.Port.ID, h.Input)
		fmt.Fprintf(&f.body, "if err!=nil{ t.Fatalf(%q,err) }\n", label+" call failed: %v")
		value := "got"
		if strings.Contains(end.Port.Sig, "bool") {
			f.body.WriteString("value:=0\nif got {value=1}\n")
			value = "value"
		}
		cond := fmt.Sprintf("%s!=%d", value, h.Want)
		if h.Checker != nil {
			if err := v.grant(p, h.Checker); err != nil {
				return err
			}
			check := f.use(path.Join(v.Module, h.Checker.Dir))
			fmt.Fprintf(&f.body, "accepted,err:=%s.Verify(%d,%s,%d)\n", check, h.Input, value, h.Want)
			fmt.Fprintf(&f.body, "if err!=nil {t.Fatalf(%q,err)}\n", label+" checker error: %v")
			cond = "!accepted"
		}
		fmt.Fprintf(&f.body, "if %s {t.Fatalf(%q,%d,%s)}\n}\n", cond, label+" expected %d, got %d", h.Want, value)
	}
	if f.body.Len() == 0 {
		return nil
	}
	data, err := f.bytes()
	if err != nil {
		return fmt.Errorf("%s: test generation: %w", p.Path, err)
	}
	return v.add(p, "zz_bubble_test.go", data, true)
}

// Example verdicts must be observed, including exceptions and refusals.
func (f *goFile) examples(p *graph.Position) {
	fmt.Fprintf(&f.body, "func TestVerifierExamples(t *%s.T){\n", f.use("testing"))
	for i, c := range p.Examples {
		check := map[string]string{"pass": "ok&&err==nil", "reject": "!ok&&err==nil", "error": "!ok&&err!=nil"}[c.Verdict]
		msg := fmt.Sprintf("%s example %d expected %s: ok=%%v err=%%v", p.Ref, i+1, c.Verdict)
		observed := strconv.Itoa(c.Seen)
		if end, _ := p.Endpoint("self.Verify"); end.Port.Sig == gosyntax.FactsSignature {
			observed = "map[string]int{"
			for _, k := range model.Keys(c.Facts) {
				observed += fmt.Sprintf("%q:%d,", k, c.Facts[k])
			}
			observed += "}"
		}
		fmt.Fprintf(&f.body, "{ok,err:=Verify(%d,%s,%d)\nif !(%s){t.Fatalf(%q,ok,err)}}\n", c.Input, observed, c.Want, check, msg)
	}
	f.body.WriteString("}\n")
}
