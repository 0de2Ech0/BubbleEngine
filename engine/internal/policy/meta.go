package policy

import (
	"fmt"
	"path"

	"example.org/bubbleengine/internal/gosyntax"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

func (v *Plan) Walk(fn func(*graph.Position) error) error {
	if err := v.Root.Walk(fn); err != nil {
		return err
	}
	for _, ref := range model.Keys(v.Probes) {
		if err := fn(v.Probes[ref]); err != nil {
			return err
		}
	}
	for _, ref := range model.Keys(v.Checkers) {
		if err := v.Checkers[ref].Walk(fn); err != nil {
			return err
		}
	}
	return nil
}

func (v *Plan) checker(db model.Catalog, ref string) (*graph.Position, error) {
	if hit := v.Checkers[ref]; hit != nil {
		return hit, nil
	}
	root, err := graph.Expand(db, ref)
	if err != nil {
		return nil, err
	}
	end, err := root.Endpoint("self.Verify")
	if err != nil || end.Port.Dir != "verify" || end.Port.Sig != gosyntax.VerificationSignature && end.Port.Sig != gosyntax.FactsSignature {
		return nil, fmt.Errorf("%s.Verify: invalid verifier signature", ref)
	}
	kinds := map[string]bool{"pass": false, "reject": false, "error": false}
	for _, sample := range root.Examples {
		if end.Port.Sig == gosyntax.VerificationSignature && len(sample.Facts) > 0 || end.Port.Sig == gosyntax.FactsSignature && sample.Seen != 0 {
			return nil, fmt.Errorf("%s: mismatched example observation", ref)
		}
		if _, ok := kinds[sample.Verdict]; !ok {
			return nil, fmt.Errorf("invalid example verdict %q", sample.Verdict)
		}
		kinds[sample.Verdict] = true
	}
	for _, kind := range model.Keys(kinds) {
		if !kinds[kind] {
			return nil, fmt.Errorf("%s.Verify: missing %s example", ref, kind)
		}
	}
	if err := capabilities(root); err != nil {
		return nil, fmt.Errorf("%s: %w", ref, err)
	}
	// A checker belongs to the fixed validation closure. Multiple owners of
	// the same version may share its code without losing their test cases.
	dir := "internal/checks/" + root.ID + "_" + model.Digest([]byte(ref))[:16]
	err = root.Walk(func(p *graph.Position) error {
		p.Path = path.Join("@"+ref, p.Path)
		p.Dir = path.Join(dir, p.Dir)
		for _, port := range p.Ports {
			if len(port.Imports) > 0 {
				return fmt.Errorf("%s: no external type imports in verification closure", p.Path)
			}
		}
		if len(p.Bindings)+len(p.Assertions)+len(p.Targets) > 0 {
			return fmt.Errorf("%s: recursive verification duties are forbidden", p.Path)
		}
		calls, err := gosyntax.CheckerCalls(p.Files, p.Read)
		if err == nil {
			err = noReentry(calls)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", p.Path, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	v.Checkers[ref] = root
	return root, nil
}

// Examples creates a private, disposable Go driver. Publication persists
// only the verifier's closure, with no consumer and no synthetic project.
func Examples(db model.Catalog, ref string) (Plan, error) {
	local := model.Catalog{}
	trial := local.Put(model.Bubble{ID: "examples", Files: map[string][]byte{
		"go.mod": []byte("module example.org/checks\n\ngo 1.27.5\n"),
	}})
	root, err := graph.Expand(local, trial)
	if err != nil {
		return Plan{}, err
	}
	v := Plan{Root: root, Checkers: map[string]*graph.Position{}}
	_, err = v.checker(db, ref)
	return v, err
}
