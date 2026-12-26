package graph

import (
	"fmt"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/selection/model"
)

// A declaration opens a closed namespace. A nested assembly can therefore
// be mounted twice without importing names from either host accidentally.
type Namespace struct {
	Owner  string
	Dir    string
	ByName map[string]*Position
	ByDir  map[string]string
}

func BindTargets(owner *Position, targets []model.Target) (*Namespace, error) {
	names := &Namespace{Owner: owner.Path, Dir: owner.Dir, ByName: map[string]*Position{}, ByDir: map[string]string{}}
	for _, t := range targets {
		if !model.ValidID(t.Name) || t.Name == "self" || names.ByName[t.Name] != nil {
			return nil, fmt.Errorf("%s: invalid or duplicate logical target %q", owner.Path, t.Name)
		}
		to, err := owner.Find(t.Slot)
		if err != nil {
			return nil, fmt.Errorf("%s target %s: %w", owner.Path, t.Name, err)
		}
		if previous := names.ByDir[to.Dir]; previous != "" {
			return nil, fmt.Errorf("%s: ambiguous logical targets %s and %s for %s", owner.Path, previous, t.Name, to.Dir)
		}
		names.ByName[t.Name] = to
		names.ByDir[to.Dir] = t.Name
	}
	return names, nil
}

// Interface is the connected, language-specific surface. Ports on the
// embedded Bubble retain the exact spelling that was published.
func (p *Position) Interface() []boundary.Port {
	if p.native != nil {
		return p.native
	}
	return p.Ports
}
