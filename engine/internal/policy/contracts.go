package policy

import (
	"fmt"
	"path"
	"strings"

	"example.org/bubbleengine/internal/gosyntax"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

type Plan struct {
	Duties   []Duty
	Root     *graph.Position
	Checkers map[string]*graph.Position
	Probes   map[string]*graph.Position
}

func Attach(db model.Catalog, root *graph.Position) (Plan, error) {
	p := Plan{Root: root}
	err := p.bindAll(db)
	if err == nil {
		err = root.Walk(checkRuntime)
	}
	return p, err
}

// Attach leaves each guarantee on the declaring asset. The hooks on an
// occurrence are a projection, not a second source of version choices.
func (v *Plan) bindAll(db model.Catalog) error {
	v.Checkers = map[string]*graph.Position{}
	v.Probes = map[string]*graph.Position{}
	return v.Root.Walk(func(owner *graph.Position) error {
		if len(owner.Assertions) != 0 {
			return fmt.Errorf("%s: use architecture assertions through an explicit binding", owner.Path)
		}
		if owner.Read != "" {
			return fmt.Errorf("%s: read permission is only valid inside a checker", owner.Path)
		}
		ids := map[string]bool{}
		for _, b := range owner.Bindings {
			if ids[b.ID] || !model.ValidID(b.ID) {
				return fmt.Errorf("%s: invalid binding %q", owner.Path, b.ID)
			}
			ids[b.ID] = true
			if err := v.attachOne(db, owner, b); err != nil {
				return fmt.Errorf("%s binding %s on %s: %w", owner.Path, b.ID, b.Target, err)
			}
		}
		return nil
	})
}

func (v *Plan) attachOne(db model.Catalog, owner *graph.Position, b model.Binding) error {
	if b.Group != "" && !model.ValidID(b.Group) {
		return fmt.Errorf("invalid management group %q", b.Group)
	}
	if b.Timing == "architecture" {
		duties, err := Architecture(db, owner, b)
		if err != nil {
			return err
		}
		v.Duties = append(v.Duties, duties...)
		return nil
	}
	if len(b.With) > 0 && b.Timing != "run" {
		return fmt.Errorf("unexpected binding parameters")
	}
	if b.Read != "" && (b.Timing != "test" || !strings.Contains(b.Check, "@")) {
		return fmt.Errorf("file grant requires a custom test")
	}
	if b.Share && b.Timing != "test" {
		return fmt.Errorf("only tests can share an observation")
	}
	if b.Timing == "adopt" {
		if b.Probe != "" {
			return fmt.Errorf("unexpected operation observation")
		}
		return actionRule(owner, b)
	}
	end, err := owner.Offer(b.Target)
	if err != nil {
		return err
	}
	if end.Port.Dir != "give" {
		return fmt.Errorf("target must be a business offer")
	}
	h := graph.Hook{Binding: b, Owner: owner}
	scalar, boolean := gosyntax.Scalar(end.Port.Sig)
	if b.Probe != "" {
		h.ProbeAt, err = v.observe(db, owner, b.Probe)
		if err != nil {
			return err
		}
	}
	if b.Timing == "test" && !scalar && h.ProbeAt == nil {
		return fmt.Errorf("unsupported target signature %s without a fixed observation", end.Port.Sig)
	}
	switch b.Timing {
	case "run":
		if end.At.Go != "" && !gosyntax.Private(end.Port.Impl) {
			return fmt.Errorf("runtime checks require a private implementation")
		}
		if err := runtimeRule(end, &h); err != nil {
			return err
		}
	case "test":
		if b.Phase != "" {
			return fmt.Errorf("test binding does not use a phase")
		}
		if b.Check == "equal/1" && b.Probe != "" {
			return fmt.Errorf("observations require a fact verifier")
		}
		if b.Check != "equal/1" {
			if !strings.Contains(b.Check, "@") {
				return fmt.Errorf("unsupported test rule %q", b.Check)
			}
			if db[b.Check].Read != b.Read {
				return fmt.Errorf("permission mismatch, grants %q but checker requires %q", b.Read, db[b.Check].Read)
			}
			h.Checker, err = v.checker(db, b.Check)
			if err != nil {
				return err
			}
		}
		if h.Checker != nil {
			verify, _ := h.Checker.Endpoint("self.Verify")
			if (verify.Port.Sig == gosyntax.FactsSignature) != (h.ProbeAt != nil) {
				return fmt.Errorf("verifier observation mismatch")
			}
		}
		if b.Probe == "" && boolean && b.Want != 0 && b.Want != 1 {
			return fmt.Errorf("bool expectation must be 0 or 1")
		}
	default:
		return fmt.Errorf("unsupported timing %q", b.Timing)
	}
	end.At.Hooks = append(end.At.Hooks, h)
	return nil
}

// The consumer supplies an ordinary application-side mapping. Its fixed
// version is separate from the replaceable service and the restricted judge.
func (v *Plan) observe(db model.Catalog, owner *graph.Position, ref string) (*graph.Position, error) {
	// One projection per enclosing package namespace. A probe may import
	// its assembly's internal types. Place it under that assembly, even
	// when a second mount pins the exact same observer version.
	key, dir := ref, "."
	if scope := owner.Packages; scope != nil && scope.Owner != "." {
		key += "/" + scope.Owner
		dir = scope.Dir
	}
	if hit := v.Probes[key]; hit != nil {
		return hit, nil
	}
	root, err := graph.Expand(db, ref)
	if err != nil {
		return nil, err
	}
	if root.Go == "" || root.Go == "main" || root.Read != "" || len(root.Bindings)+len(root.Assertions)+len(root.Ports)+len(root.Targets) > 0 {
		return nil, fmt.Errorf("%s: expected an ordinary observation library without grants or hooks", ref)
	}
	root.Path = "@" + key
	root.Packages = owner.Packages
	root.Dir = path.Join(dir, "internal", "observations", root.ID+"_"+model.Digest([]byte(key))[:16])
	v.Probes[key] = root
	return root, nil
}
