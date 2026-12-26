package main

import (
	"fmt"
	"os"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/tree"
)

func changeBinding(r *store.Repo, v emit.View, c change, at, arg string) (any, error) {
	p, err := v.Root.Find(at)
	if err != nil {
		return nil, err
	}
	rule := model.Binding{ID: arg}
	if c.action == "bind" {
		file, err := os.ReadFile(arg)
		if err != nil {
			return nil, err
		}
		protectDocument(r, arg, "binding file", file)
		rule = model.Binding{}
		if err := model.Decode(file, &rule); err != nil {
			return nil, err
		}
	}
	for _, ref := range (model.Bubble{Bindings: []model.Binding{rule}}).Dependencies() {
		if _, err := r.Load(ref); err != nil {
			return nil, err
		}
	}
	b, err := policy.EditBinding(p.Bubble, c.action, rule)
	if err != nil {
		return nil, err
	}
	ref := r.DB.Put(b)
	root, err := r.DB.Select(r.State.Root, at, ref)
	if err != nil {
		return nil, err
	}
	return activate(r, v, c, root, ref, at)
}

func activate(r *store.Repo, old emit.View, c change, root, ref, at string) (any, error) {
	c.trial = root
	c.selected[at] = ref
	return evaluate(r, old, c)
}

func publication(r *store.Repo, view emit.View, at string, options []string) (tree.Draft, error) {
	switch {
	case len(options) == 1 && options[0] == "--portable":
		if at != "." {
			return tree.Draft{}, fmt.Errorf("--portable requires the whole selected project (.)")
		}
		ref, err := emit.Pack(r.DB, view)
		if err != nil {
			return tree.Draft{}, err
		}
		return tree.Draft{Asset: r.DB[ref], Ref: ref, Changed: []string{at}}, nil
	case len(options) == 0:
		return tree.ReadDraft(r.Dir, view, at)
	case len(options) == 1 && options[0] == "--tree":
		return tree.ReadTree(r.Dir, view, at, r.DB)
	case len(options) == 2 && (options[0] == "--from" || options[0] == "--snapshot"):
		var ref string
		var err error
		if options[0] == "--snapshot" {
			ref, err = receive(r, options[1])
		} else {
			ref, err = tree.LoadRecipe(options[1], r.DB)
		}
		if err != nil {
			return tree.Draft{}, err
		}
		prior, err := r.DB.At(r.State.Root, at)
		if err != nil {
			return tree.Draft{}, err
		}
		d := tree.Draft{Asset: r.DB[ref], Ref: ref}
		if prior != ref {
			d.Changed = []string{at}
		}
		return d, nil
	default:
		all := false
		var add []string
		for len(options) > 0 {
			if options[0] == "--tree" && !all {
				all = true
				options = options[1:]
				continue
			}
			if options[0] != "--add" || len(options) < 2 {
				return tree.Draft{}, fmt.Errorf("publish SLOT [--tree [--add SLOT:FILE] | --from RECIPE]")
			}
			add = append(add, options[1])
			options = options[2:]
		}
		return tree.ReadSelection(r.Dir, view, at, r.DB, all, add)
	}
}

func provider(r *store.Repo, old emit.View, action string, args []string) (any, error) {
	c, rest, err := changeFlags(action, args)
	if err != nil {
		return nil, err
	}
	if len(rest) != 2 {
		return nil, fmt.Errorf("%s SLOT %s [--preview]", action, map[string]string{"replace": "REF", "derive": "NEW_ID"}[action])
	}
	at, ref := rest[0], rest[1]
	if action == "derive" {
		id := ref
		p, err := old.Root.Find(at)
		if err != nil {
			return nil, err
		}
		if !model.ValidID(id) || p.Go == "" || p.ID == id {
			return nil, fmt.Errorf("derive requires a new identity and a Go provider")
		}
		for ref := range r.State.Published {
			if strings.HasPrefix(ref, id+"@") {
				return nil, fmt.Errorf("identity %s already exists", id)
			}
		}
		draft, err := tree.ReadDraft(r.Dir, old, at)
		if err != nil {
			return nil, err
		}
		guard(r, func() error {
			current, err := tree.ReadDraft(r.Dir, old, at)
			if err != nil {
				return err
			}
			if current.Ref != draft.Ref {
				return fmt.Errorf("draft changed during derivation")
			}
			return nil
		})
		draft.Asset.ID = id
		draft.Asset.DerivedFrom = p.Ref
		ref = r.DB.Put(draft.Asset)
	} else if _, err := r.Load(ref); err != nil {
		return nil, err
	}
	c.trial, err = r.DB.Replace(r.State.Root, at, ref)
	if err != nil {
		return nil, err
	}
	c.selected = map[string]string{at: ref}
	return evaluate(r, old, c)
}
