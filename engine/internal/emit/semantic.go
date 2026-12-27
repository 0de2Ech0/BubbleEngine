package emit

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path"
	"strings"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/gosyntax"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

// One universe per candidate. The only package sources available to go/types
// are the active files of this module. Go build remains authoritative for
// bodies, the standard library, vendor code and inaccessible declarations.
type universe struct {
	view     View
	packages map[string]*types.Package
	sources  map[string][]string
	nominal  map[string]string
}

func (u *universe) activeSources(name string) ([]string, error) {
	if u.packages == nil {
		u.packages = map[string]*types.Package{}
		// Index this fixed view once. Keep file order for diagnostics and
		// defer target selection and parsing until a package is requested.
		u.sources = map[string][]string{}
		for _, key := range model.Keys(u.view.Files) {
			if strings.HasSuffix(key, ".go") && !strings.HasSuffix(key, "_test.go") {
				pkg := path.Join(u.view.Module, path.Dir(key))
				u.sources[pkg] = append(u.sources[pkg], key)
			}
		}
	}
	var keys []string
	for _, key := range u.sources[name] {
		active, err := u.view.Target.ActiveSource(key, u.view.Files[key].Data)
		if err != nil {
			return nil, err
		}
		if active {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("package %s not in the fixed module", name)
	}
	return keys, nil
}

func (u *universe) Import(name string) (*types.Package, error) {
	if pkg, seen := u.packages[name]; seen {
		if pkg == nil {
			return nil, fmt.Errorf("import cycle at %s", name)
		}
		return pkg, nil
	}
	keys, err := u.activeSources(name)
	u.packages[name] = nil
	if err != nil {
		return nil, err
	}
	set := token.NewFileSet()
	files := make([]*ast.File, 0, len(keys))
	for _, key := range keys {
		parsed, err := parser.ParseFile(set, key, u.view.Files[key].Data, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		files = append(files, parsed)
	}
	config := types.Config{Importer: u, IgnoreFuncBodies: true, Error: func(error) {}}
	pkg, _ := config.Check(name, set, files, nil)
	if pkg == nil {
		return nil, fmt.Errorf("cannot resolve %s", name)
	}
	u.packages[name] = pkg
	return pkg, nil
}

// go/types can return invalid placeholder types for imports outside the
// candidate. Two invalid placeholders can be Identical. Only rely on
// resolved identities in the supported alias subset. Defined types are
// nominal, so their fields need not be traversed.
func resolved(t types.Type) bool {
	switch t := types.Unalias(t).(type) {
	case *types.Basic:
		return t.Kind() != types.Invalid
	case *types.Named:
		return t.TypeArgs().Len() == 0
	case *types.Slice:
		return resolved(t.Elem())
	case *types.Pointer:
		return resolved(t.Elem())
	case *types.Map:
		return resolved(t.Key()) && resolved(t.Elem())
	case *types.Signature:
		return resolved(t.Params()) && resolved(t.Results())
	case *types.Tuple:
		for i := 0; i < t.Len(); i++ {
			if !resolved(t.At(i).Type()) {
				return false
			}
		}
		return true
	}
	return false
}

func (u *universe) same(at string, a, b boundary.Port, provider *graph.Position) error {
	if gosyntax.Key(a) == gosyntax.Key(b) {
		return nil
	}
	mismatch := fmt.Sprintf("%s: signature %s differs from %s", at, gosyntax.Key(a), gosyntax.Key(b))
	left, e1 := u.signatureType(nil, a)
	// A native offer spells its own named types without an import.
	// Use the actual declaration in this view, never the caller's wrapper.
	if b.Dir != "give" {
		provider = nil
	}
	right, e2 := u.signatureType(provider, b)
	if e1 != nil || e2 != nil {
		return fmt.Errorf("%s: %w", mismatch, errors.Join(e1, e2))
	}
	if !resolved(left) || !resolved(right) {
		return fmt.Errorf("%s: unresolved alias in fixed module", mismatch)
	}
	if !types.Identical(left, right) {
		return fmt.Errorf("%s", mismatch)
	}
	return nil
}

func (v View) checkLinks() error {
	u := universe{view: v}
	return v.Walk(func(p *graph.Position) error {
		for _, port := range p.Interface() {
			if target := p.Routes[port.ID]; target.At != nil {
				if err := u.same(p.Path+"."+port.ID+" -> "+target.At.Path+"."+target.Port.ID, port, target.Port, target.At); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// A rename is unambiguous only when both previous paths disappear from
// the opposite tree and the provider occurs exactly once on each side.
func singlePlacement(root, provider *graph.Position, other string) bool {
	if _, err := root.Find(other); err == nil {
		return false
	}
	count := 0
	_ = root.Walk(func(p *graph.Position) error {
		if p.Ref == provider.Ref {
			count++
		}
		return nil
	})
	return count == 1
}

// Keep the logical name and immutable type provider together across
// placements. Never collapse two occurrences of a shared package.
func alignPackages(left, right *universe, a, b *graph.Position) {
	left.nominal, right.nominal = nil, nil
	if a.Packages == nil || b.Packages == nil {
		return
	}
	for name, src := range a.Packages.ByName {
		dst := b.Packages.ByName[name]
		if dst == nil || src.Ref != dst.Ref {
			continue
		}
		if src.Path != dst.Path && (!singlePlacement(left.view.Root, src, dst.Path) || !singlePlacement(right.view.Root, dst, src.Path)) {
			continue
		}
		before, after := path.Join(left.view.Module, src.Dir), path.Join(right.view.Module, dst.Dir)
		if before == after {
			continue
		}
		if left.nominal == nil {
			left.nominal = map[string]string{}
			right.nominal = map[string]string{}
		}
		left.nominal[before] = logical + name
		right.nominal[after] = logical + name
	}
}

// A public but currently unwired offer still has a consumer promise.
func CheckTransition(old, next View, selected map[string]string, edits ...model.Edit) error {
	for _, e := range edits {
		if e.PortPaths == nil {
			continue
		}
		a, err := old.Root.Find(e.At)
		b, other := next.Root.Find(e.At)
		if err != nil || other != nil || !bytes.Equal(model.Encode(a.Interface()), model.Encode(b.Interface())) {
			return fmt.Errorf("%s: portPaths must preserve the entire native interface", e.At)
		}
	}
	original, incoming := universe{view: old}, universe{view: next}
	for _, at := range model.Keys(selected) {
		before, err := old.Root.Find(at)
		if err != nil {
			continue
		}
		after, err := next.Root.Find(at)
		if err != nil {
			continue
		}
		alignPackages(&original, &incoming, before, after)
		for _, a := range before.Interface() {
			if b, err := after.Endpoint("self." + a.ID); err == nil {
				if len(a.Imports)+len(b.Port.Imports) == 0 && gosyntax.Key(a) == gosyntax.Key(b.Port) {
					continue
				}
				left, _, e1 := original.identity(before, a)
				right, _, e2 := incoming.identity(after, b.Port)
				if e1 != nil || e2 != nil {
					return fmt.Errorf("%s.%s: cannot compare signature %s -> %s: %w", at, a.ID, gosyntax.Key(a), gosyntax.Key(b.Port), errors.Join(e1, e2))
				}
				if left != right {
					return fmt.Errorf("%s.%s: signature %s differs from %s", at, a.ID, left, right)
				}
			}
		}
	}
	return nil
}

// Resolve uses across active files. Locals, fields and methods with the
// same spelling have different objects. The generated caller is intentional.
func preventBypass(p *graph.Position, set *token.FileSet, files []*ast.File) error {
	protected := map[string]string{}
	for _, port := range p.Interface() {
		for _, h := range p.Hooks {
			if port.Impl != "" && h.Timing == "run" && strings.HasSuffix(h.Target, "."+port.ID) {
				protected[port.Impl] = port.ID
			}
		}
	}
	if len(protected) == 0 {
		return nil
	}
	for _, port := range p.Ports {
		if primary := protected[port.Impl]; primary != "" && primary != port.ID {
			return fmt.Errorf("%s.%s: %s can bypass the checked port", p.Path, primary, port.ID)
		}
	}
	info := types.Info{Uses: map[*ast.Ident]types.Object{}}
	// Resolve package-local names even if generated needs are not present yet.
	config := types.Config{Error: func(error) {}}
	pkg, _ := config.Check(p.Dir, set, files, &info)
	if pkg == nil {
		return fmt.Errorf("%s: cannot resolve protected implementation", p.Path)
	}
	for _, file := range files {
		var problem error
		ast.Inspect(file, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				if port := protected[id.Name]; port != "" && info.Uses[id] != nil && info.Uses[id] == pkg.Scope().Lookup(id.Name) {
					problem = fmt.Errorf("%s.%s: %s may bypass the guard via %s, call %s", p.Path, port, set.Position(id.Pos()), id.Name, port)
				}
			}
			return problem == nil
		})
		if problem != nil {
			return problem
		}
	}
	return nil
}
