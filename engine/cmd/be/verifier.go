package main

import (
	"fmt"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/gosyntax"
	"example.org/bubbleengine/internal/model"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/store"
	"example.org/bubbleengine/internal/tree"
	"example.org/bubbleengine/internal/verify"
)

func publishCheck(r *store.Repo, old emit.View, file string) (any, error) {
	ref, err := tree.LoadRecipe(file, r.DB)
	if err != nil {
		return nil, err
	}
	if err := protectFiles(r, old); err != nil {
		return nil, err
	}
	guard(r, func() error {
		now, err := tree.LoadRecipe(file, r.DB)
		if err != nil {
			return err
		}
		if now != ref {
			return fmt.Errorf("checker source changed during verification")
		}
		return nil
	})
	if asset := r.DB[ref]; asset.Go == "" && len(asset.Ports) == 0 {
		rules, err := policy.Compile(r.DB, ref)
		if err != nil {
			return nil, err
		}
		if err := r.Commit("publish-check", r.State.Root, ref, old, old); err != nil {
			return nil, err
		}
		return result{"root": r.State.Root, "ref": ref, "criteria": rules}, nil
	}
	v, err := emit.Verifier(r.DB, ref)
	if err != nil {
		return nil, err
	}
	idx, err := verify.Analyze(v)
	if err != nil {
		return nil, err
	}
	report, done, err := check(r, v, idx, []string{"."}, model.Keys(idx.Units), settings{force: true})
	defer done()
	if err != nil {
		return report, fmt.Errorf("publish checker %s: %w", ref, err)
	}
	if err := r.Commit("publish-check", r.State.Root, ref, old, old); err != nil {
		return nil, err
	}
	return result{"root": r.State.Root, "ref": ref, "verification": report}, nil
}

func adoptCheck(r *store.Repo, old emit.View, c change, at, id, ref string) (any, error) {
	p, err := old.Root.Find(at)
	if err != nil {
		return nil, err
	}
	b := p.Bubble
	i := slices.IndexFunc(b.Bindings, func(rule model.Binding) bool { return rule.ID == id })
	if i < 0 || !strings.Contains(b.Bindings[i].Check, "@") {
		return nil, fmt.Errorf("%s: missing custom checker binding %s", at, id)
	}
	next, err := r.Load(ref)
	if err != nil {
		return nil, err
	}
	previous := r.DB[b.Bindings[i].Check]
	if previous.ID != next.ID {
		return nil, fmt.Errorf("%s: expected checker %s, got %s", id, previous.ID, next.ID)
	}
	if err := Compatible(id, gosyntax.Signatures(previous.Ports), gosyntax.Signatures(next.Ports)); err != nil {
		return nil, err
	}
	b.Bindings = slices.Clone(b.Bindings)
	b.Bindings[i].Check = ref
	owner := r.DB.Put(b)
	candidate, err := r.DB.Select(r.State.Root, at, owner)
	if err != nil {
		return nil, err
	}
	return activate(r, old, c, candidate, owner, at)
}
