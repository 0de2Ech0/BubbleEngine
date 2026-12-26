package emit

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/gosyntax"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

// Only dependency.path is a package selector. Parameters used elsewhere
// keep their literal values. Never change a shared assertion or binding.
func (v *View) projectSelectors() error {
	for i := range v.Duties {
		d := &v.Duties[i]
		owner, _ := v.Root.Find(d.Owner)
		m := imports{v.Module, owner, owner.Packages}
		for _, f := range []*model.Fact{&d.For, &d.Require, &d.Forbid} {
			if (*f)["kind"] != "dependency" {
				continue
			}
			value := (*f)["path"]
			if param, ok := strings.CutPrefix(value, "$"); ok {
				value = d.Binding.With[param]
			}
			if key, ok := strings.CutPrefix(value, logical); ok {
				to, err := m.resolve(key)
				if err != nil {
					return fmt.Errorf("architecture %s/%s: %w", d.Owner, d.Binding.ID, err)
				}
				d.Dependencies = append(d.Dependencies, to.Path)
				*f = maps.Clone(*f)
				(*f)["path"] = path.Join(v.Module, to.Dir)
			} else if owner.Packages != nil && m.local(value) {
				return fmt.Errorf("architecture %s/%s: use a logical target for dependency %q", d.Owner, d.Binding.ID, value)
			}
		}
	}
	return nil
}

// Pack is an explicit, one-time migration of an existing selection.
// A native project and a packed project must have the same handwritten
// export. No draft bytes are collected here. A consumer changing a pinned
// probe still has to acknowledge that change through a binding edit.
func Pack(db model.Catalog, v View) (string, error) {
	if v.Root.Packages != nil {
		return "", fmt.Errorf("%s: already has logical targets", v.Root.Path)
	}
	var targets []model.Target
	used := map[string]bool{"self": true}
	err := v.Root.Walk(func(p *graph.Position) error {
		if !v.modulePackage(p) {
			return nil
		}
		key := p.ID
		for i := 2; used[key]; i++ {
			key = fmt.Sprintf("%s_%d", p.ID, i)
		}
		used[key] = true
		targets = append(targets, model.Target{Name: key, Slot: p.Path})
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(targets) == 0 {
		return "", fmt.Errorf("no module packages to pack")
	}
	names, err := graph.BindTargets(v.Root, targets)
	if err != nil {
		return "", err
	}
	// Parameter names are user-defined. Inspect the rule, not its label.
	params := map[[2]string]map[string]bool{}
	for _, d := range v.Duties {
		for _, f := range []model.Fact{d.For, d.Require, d.Forbid} {
			for _, field := range model.Keys(f) {
				key, ok := strings.CutPrefix(f[field], "$")
				if !ok {
					continue
				}
				isPath := f["kind"] == "dependency" && field == "path"
				id := [2]string{d.Owner, d.Binding.ID}
				if params[id] == nil {
					params[id] = map[string]bool{}
				}
				if prior, seen := params[id][key]; seen && prior != isPath && (imports{module: v.Module}).local(d.Binding.With[key]) {
					return "", fmt.Errorf("architecture %s/%s: split parameter %s used as both a package and a literal", d.Owner, d.Binding.ID, key)
				}
				params[id][key] = isPath
			}
		}
	}
	probes := map[string]string{}
	var pack func(*graph.Position) (string, error)
	pack = func(p *graph.Position) (string, error) {
		// The host can name a package inside an already packed library.
		// Its own imports, rules and probes stay in its original namespace.
		if p.Packages != nil {
			return p.Ref, nil
		}
		b := p.Bubble
		if p == v.Root {
			b.Targets = targets
		}
		m := imports{v.Module, p, names}
		b.Files = maps.Clone(p.Files)
		for _, name := range model.Keys(b.Files) {
			if strings.HasSuffix(name, ".go") && !strings.HasPrefix(name, "vendor/") {
				data, err := gosyntax.RewriteImports(path.Join(p.Dir, name), p.Files[name], m.stored)
				if err != nil {
					return "", err
				}
				b.Files[name] = data
			}
		}
		ports, err := mapPorts(p.Ports, m.stored)
		if err != nil {
			return "", err
		}
		b.Ports = ports
		b.Slots = slices.Clone(p.Slots)
		for i, s := range p.Slots {
			child, err := pack(p.Children[s.ID])
			if err != nil {
				return "", err
			}
			b.Slots[i].Ref = child
		}
		b.Bindings = slices.Clone(p.Bindings)
		for i, h := range p.Bindings {
			if h.Timing == "architecture" {
				ref, err := m.packRule(db, h.Check)
				if err != nil {
					return "", err
				}
				b.Bindings[i].Check = ref
			}
			if h.Probe != "" {
				if probes[h.Probe] == "" {
					ref, err := pack(v.Probes[h.Probe])
					if err != nil {
						return "", err
					}
					probes[h.Probe] = ref
				}
				b.Bindings[i].Probe = probes[h.Probe]
			}
			keys := params[[2]string{p.Path, h.ID}]
			if len(keys) > 0 {
				mapped := maps.Clone(h.With)
				for _, key := range model.Keys(keys) {
					if !keys[key] {
						continue
					}
					mapped[key], err = m.stored(h.With[key])
					if err != nil {
						return "", err
					}
				}
				b.Bindings[i].With = mapped
			}
		}
		return db.Put(b), nil
	}
	return pack(v.Root)
}

// Embedded literal selectors belong to a separately pinned rule, not
// the binding parameters. Keep unrelated facts and the old rule intact.
func (m imports) packRule(db model.Catalog, ref string) (string, error) {
	b := db[ref]
	b.Slots = slices.Clone(b.Slots)
	for i, s := range b.Slots {
		next, err := m.packRule(db, s.Ref)
		if err != nil {
			return "", err
		}
		b.Slots[i].Ref = next
	}
	b.Assertions = slices.Clone(b.Assertions)
	for i := range b.Assertions {
		r := &b.Assertions[i]
		for _, f := range []*model.Fact{&r.For, &r.Require, &r.Forbid} {
			if (*f)["kind"] != "dependency" || !m.local((*f)["path"]) {
				continue
			}
			key, err := m.stored((*f)["path"])
			if err != nil {
				return "", err
			}
			*f = maps.Clone(*f)
			(*f)["path"] = key
		}
	}
	return db.Put(b), nil
}
