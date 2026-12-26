package graph

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/gosyntax"
	"example.org/bubbleengine/internal/selection/model"
)

// Position is an occurrence, specific to this expansion.
type Position struct {
	model.Bubble
	Path     string
	Dir      string
	Ref      string
	Packages *Namespace
	native   []boundary.Port
	Children map[string]*Position
	Routes   map[string]Endpoint
	Hooks    []Hook
}

type Endpoint struct {
	At   *Position
	Port boundary.Port
}

// Expand follows containment only. Wiring and the host's call graph have
// different cycle rules. The same ref may occur more than once in a tree.
func Expand(db model.Catalog, root string) (*Position, error) {
	return Assemble(db, root, nil)
}

// Assemble resolves the declarations in each occurrence's namespace
// before connecting ports. The stored Bubble is never a working copy.
func Assemble(db model.Catalog, root string, project func(*Position) ([]boundary.Port, error)) (*Position, error) {
	// Presence records a verified immutable object for this expansion.
	// Only an active ancestor forms a cycle. Each use still gets its own
	// position, routes and wiring checks.
	active := map[string]bool{}
	var grow func(string, string, string) (*Position, error)
	grow = func(ref, at, dir string) (*Position, error) {
		b, ok := db[ref]
		if !ok {
			return nil, fmt.Errorf("%s: unknown ref %s", at, ref)
		}
		visiting, verified := active[ref]
		if visiting {
			return nil, fmt.Errorf("%s: containment cycle %s", at, ref)
		}
		if !verified && (!model.ValidID(b.ID) || model.Reference(b) != ref) {
			return nil, fmt.Errorf("%s: invalid object %q", at, ref)
		}
		if b.Go != "" && (!gosyntax.Package(b.Go) || len(b.Slots)+len(b.Links) != 0) {
			return nil, fmt.Errorf("%s: a Go package cannot own wiring", at)
		}
		switch b.Effect {
		case "", "pure", "unknown", "read", "report":
		default:
			return nil, fmt.Errorf("%s: unsupported effect %q", at, b.Effect)
		}
		if b.Effect == "pure" && b.Read != "" {
			return nil, fmt.Errorf("%s: inconsistent read declaration", at)
		}
		active[ref] = true
		p := &Position{Bubble: b, Path: at, Dir: dir, Ref: ref, Children: map[string]*Position{}, Routes: map[string]Endpoint{}}
		seen := map[string]bool{}
		for _, port := range b.Ports {
			if !gosyntax.Public(port.ID) || seen[port.ID] || port.Sig == "" ||
				(port.Dir != "give" && port.Dir != "need" && port.Dir != "verify") {
				return nil, fmt.Errorf("%s.%s: invalid or duplicate port", at, port.ID)
			}
			seen[port.ID] = true
			kinds := map[string]bool{}
			for _, f := range port.Failures {
				if port.Dir != "give" || !model.ValidID(f.ID) || kinds[f.ID] || f.Code == "" ||
					(f.RepeatSafe && f.MaxAttempts < 1) || (!f.RepeatSafe && f.MaxAttempts != 0) {
					return nil, fmt.Errorf("%s.%s: invalid public failure %q or maxAttempts", at, port.ID, f.ID)
				}
				kinds[f.ID] = true
			}
		}
		for _, s := range b.Slots {
			if !model.ValidID(s.ID) || s.ID == "self" || p.Children[s.ID] != nil {
				return nil, fmt.Errorf("%s: invalid or duplicate slot %q", at, s.ID)
			}
			name := s.Dir
			if name == "" {
				name = s.ID
			}
			if name != "." && !model.SafeName(name) {
				return nil, fmt.Errorf("%s/%s: unsafe directory %q", at, s.ID, name)
			}
			child, err := grow(s.Ref, path.Join(at, s.ID), path.Join(dir, name))
			if err != nil {
				return nil, err
			}
			p.Children[s.ID] = child
		}
		active[ref] = false
		return p, nil
	}
	rootNode, err := grow(root, ".", ".")
	if err != nil {
		return nil, err
	}
	var connect func(*Position, *Namespace) error
	connect = func(p *Position, names *Namespace) error {
		if len(p.Targets) != 0 {
			local, err := BindTargets(p, p.Targets)
			if err != nil {
				return err
			}
			names = local
		}
		p.Packages = names
		if project != nil && len(p.Ports) > 0 {
			ports, err := project(p)
			if err != nil {
				return fmt.Errorf("%s: %w", p.Path, err)
			}
			p.native = ports
		}
		for _, s := range p.Slots {
			if err := connect(p.Children[s.ID], names); err != nil {
				return err
			}
		}
		return wire(p)
	}
	if err := connect(rootNode, nil); err != nil {
		return nil, err
	}
	for _, p := range rootNode.Ports {
		if p.Dir == "need" {
			return nil, fmt.Errorf("self.%s: no provider at root", p.ID)
		}
	}
	return rootNode, nil
}

func (p *Position) Walk(fn func(*Position) error) error {
	if err := fn(p); err != nil {
		return err
	}
	for _, s := range p.Slots {
		if err := p.Children[s.ID].Walk(fn); err != nil {
			return err
		}
	}
	return nil
}

func (p *Position) Endpoint(name string) (Endpoint, error) {
	slot, id, ok := strings.Cut(name, ".")
	child := p.Children[slot]
	if slot == "self" {
		child = p
	}
	if ok && child != nil {
		for _, port := range child.Interface() {
			if port.ID == id {
				port.Sig = gosyntax.Canonical(port.Sig)
				return Endpoint{child, port}, nil
			}
		}
	}
	return Endpoint{}, fmt.Errorf("%s: unknown endpoint %s", p.Path, name)
}

// A binding may belong to any consumer ancestor. Wiring still uses
// direct endpoints, so a descendant cannot short-circuit an assembly.
func (p *Position) Offer(name string) (Endpoint, error) {
	at, id, ok := strings.Cut(name, ".")
	if !ok || !strings.Contains(at, "/") {
		return p.Endpoint(name)
	}
	child, err := p.Find(at)
	if err != nil {
		return Endpoint{}, err
	}
	return child.Endpoint("self." + id)
}

// A composite's own outward port is a demand on the inside. A need on
// its boundary can supply a child. This reversal keeps forwarding explicit.
func wire(owner *Position) error {
	if owner.Go != "" {
		return nil
	}
	for _, link := range owner.Links {
		from, err := owner.Endpoint(link.Need)
		if err != nil {
			return err
		}
		to, err := owner.Endpoint(link.Give)
		if err != nil {
			return err
		}
		if (from.Port.Dir == "need") == (from.At == owner) {
			return fmt.Errorf("%s: %s has wrong direction for need", owner.Path, link.Need)
		}
		if (to.Port.Dir == "need") != (to.At == owner) {
			return fmt.Errorf("%s: %s has wrong direction for provider", owner.Path, link.Give)
		}
		if !gosyntax.Fits(from.Port, to.Port) {
			return fmt.Errorf("%s: %s signature %s differs from %s %s", owner.Path, link.Need, from.Port.TypeID(), link.Give, to.Port.TypeID())
		}
		if _, ok := from.At.Routes[from.Port.ID]; ok {
			return fmt.Errorf("%s: %s has multiple providers", owner.Path, link.Need)
		}
		from.At.Routes[from.Port.ID] = to
	}
	for _, s := range owner.Slots {
		child := owner.Children[s.ID]
		for _, port := range child.Ports {
			if port.Dir == "need" && child.Routes[port.ID].At == nil {
				return fmt.Errorf("%s.%s: no provider", child.Path, port.ID)
			}
		}
	}
	for _, port := range owner.Ports {
		if port.Dir != "need" && owner.Routes[port.ID].At == nil {
			return fmt.Errorf("%s: self.%s has no provider", owner.Path, port.ID)
		}
	}
	return nil
}

type Hook struct {
	model.Binding
	Owner    *Position
	Checker  *Position
	ProbeAt  *Position
	Order    int
	Attempts int
	Recovery Endpoint
}

func (h Hook) Label(p *Position, port string) string {
	return fmt.Sprintf("%s.%s [%s/%s %s]", p.Path, port, h.Owner.Path, h.ID, h.Check)
}

func (p *Position) Rules(id, phase string) []Hook {
	var hooks []Hook
	for _, h := range p.Hooks {
		if h.Timing == "run" && h.Phase == phase && strings.HasSuffix(h.Target, "."+id) {
			hooks = append(hooks, h)
		}
	}
	// Attachment walks ancestors first. Each holder orders only its
	// own rules. Results and failures visit holders in reverse order.
	if phase != "before" {
		slices.Reverse(hooks)
	}
	for i := 0; i < len(hooks); {
		end := i + 1
		for end < len(hooks) && hooks[end].Owner == hooks[i].Owner {
			end++
		}
		slices.SortStableFunc(hooks[i:end], func(a, b Hook) int { return a.Order - b.Order })
		i = end
	}
	return hooks
}
func (p *Position) Find(at string) (*Position, error) {
	steps, err := model.SplitSlot(at)
	if err != nil {
		return nil, err
	}
	for _, id := range steps {
		p = p.Children[id]
		if p == nil {
			return nil, fmt.Errorf("unknown slot %q", at)
		}
	}
	return p, nil
}
