package main

import (
	"fmt"
	"os"
	"path"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/tree"
)

func baseline(r *store.Repo) model.Proposal {
	s := r.State
	scope := "."
	if s.Team != nil {
		scope = s.Team.Members[r.Actor].Scope
	}
	return model.Proposal{Version: 1, Base: s.Root, Head: s.Head(), Authority: s.AuthorityAt(r.Actor), Scope: scope, Edits: []model.Edit{}}
}

func readPlan(r *store.Repo, file string) (model.Proposal, error) {
	var p model.Proposal
	raw, err := os.ReadFile(file)
	if err != nil {
		return p, err
	}
	if err := model.Decode(raw, &p); err != nil {
		return p, err
	}
	protectDocument(r, file, "proposal", raw)
	return p, nil
}

// The CLI editor and independent tools write the same public document.
// Every selection must name a fixed ref or an existing occurrence.
func makePlan(r *store.Repo, v emit.View, args []string) (any, error) {
	p := baseline(r)
	var dest, portable string
	if len(args) >= 2 && args[0] == "--from" {
		var err error
		p, err = readPlan(r, args[1])
		if err != nil {
			return nil, err
		}
		args = args[2:]
	}
	first := len(p.Edits)
	for len(args) > 0 {
		if len(args) < 2 {
			return nil, fmt.Errorf("plan requires option and value pairs")
		}
		op, arg := args[0], args[1]
		args = args[2:]
		switch op {
		case "--scope":
			p.Scope = arg
			continue
		case "--out":
			dest = arg
			continue
		case "--portable":
			if portable != "" || len(p.Edits) > 0 {
				return nil, fmt.Errorf("--portable requires a single published version")
			}
			var err error
			p.Edits, err = portablePlan(r, v, arg)
			if err != nil {
				return nil, err
			}
			portable = arg
			continue
		case "--move", "--relocate":
			if err := planMove(&p, v.Root, op, arg); err != nil {
				return nil, err
			}
			continue
		}
		at, value, has := strings.Cut(arg, "=")
		name := ""
		switch op {
		case "--slot", "--remove":
			name = path.Base(at)
			at = path.Dir(at)
		case "--copy", "--file", "--delete", "--target", "--untarget", "--link", "--unlink":
			at, name, _ = strings.Cut(at, ":")
		}
		owner, err := v.Root.Find(at)
		if err != nil {
			return nil, err
		}
		e := model.Edit{At: at, From: owner.Ref}
		switch op {
		case "--target", "--untarget":
			if !model.ValidID(name) || name == "self" || has != (op == "--target") {
				return nil, fmt.Errorf("expected --target OWNER:NAME=SLOT or --untarget OWNER:NAME")
			}
			e.Target = &model.Delta[model.Target]{}
			if i := slices.IndexFunc(owner.Targets, func(t model.Target) bool { return t.Name == name }); i >= 0 {
				e.Target.Before = &owner.Targets[i]
			}
			if has {
				if _, err := model.SplitSlot(value); err != nil {
					return nil, err
				}
				e.Target.After = &model.Target{Name: name, Slot: value}
			}
		case "--link", "--unlink":
			if name == "" || has != (op == "--link") {
				return nil, fmt.Errorf("expected --link OWNER:NEED=GIVE or --unlink OWNER:NEED")
			}
			e.Link = &model.Delta[model.Link]{}
			if i := slices.IndexFunc(owner.Links, func(l model.Link) bool { return l.Need == name }); i >= 0 {
				e.Link.Before = &owner.Links[i]
			}
			if has {
				e.Link.After = &model.Link{Need: name, Give: value}
			}
		case "--select", "--replace", "--slot":
			if !strings.Contains(value, "@") {
				node, err := v.Root.Find(value)
				if err != nil {
					return nil, err
				}
				value = node.Ref
			}
			if op == "--slot" {
				e.Slot = &model.Delta[model.Slot]{After: &model.Slot{ID: name, Ref: value}}
			} else {
				e.Select = value
				e.Replace = op == "--replace"
			}
		case "--remove":
			i := slices.IndexFunc(owner.Slots, func(s model.Slot) bool { return s.ID == name })
			if i < 0 || has {
				return nil, fmt.Errorf("expected an existing slot path")
			}
			e.Slot = &model.Delta[model.Slot]{Before: &owner.Slots[i]}
		case "--bind", "--update":
			raw, err := os.ReadFile(value)
			if err != nil {
				return nil, err
			}
			var b model.Binding
			if err := model.Decode(raw, &b); err != nil {
				return nil, err
			}
			e.Binding = &model.Delta[model.Binding]{After: &b}
			if op == "--update" {
				i := slices.IndexFunc(owner.Bindings, func(old model.Binding) bool { return b.ID == old.ID })
				if i < 0 {
					return nil, fmt.Errorf("no binding %s/%s, use --bind to add it", at, b.ID)
				}
				e.Binding.Before = &owner.Bindings[i]
			}
		case "--unbind", "--copy":
			if op == "--unbind" {
				name = value
			}
			i := slices.IndexFunc(owner.Bindings, func(b model.Binding) bool { return b.ID == name })
			if i < 0 {
				return nil, fmt.Errorf("no binding %s/%s", at, name)
			}
			b := owner.Bindings[i]
			if op == "--unbind" {
				e.Binding = &model.Delta[model.Binding]{Before: &b}
			} else {
				b.Target, b.ID, _ = strings.Cut(value, ":")
				b.Group = ""
				e.Binding = &model.Delta[model.Binding]{After: &b}
			}
		case "--file", "--delete":
			f := &model.FileEdit{Name: name, Hash: "-", Delete: op == "--delete"}
			if old, ok := owner.Files[name]; ok {
				f.Hash = model.Digest(old)
			}
			if !f.Delete {
				data, err := os.ReadFile(value)
				if err != nil {
					return nil, err
				}
				f.Data = &data
			} else if has {
				return nil, fmt.Errorf("expected --delete SLOT:FILE")
			}
			e.File = f
		default:
			return nil, fmt.Errorf("unknown plan action %s", op)
		}
		p.Edits = append(p.Edits, e)
	}
	if err := projectPlanFiles(r, v, p, first); err != nil {
		return nil, err
	}
	root, _, err := r.Rebuild(p, r.Actor)
	if err != nil {
		return nil, err
	}
	if portable != "" && root != portable {
		return nil, fmt.Errorf("portable proposal cannot reproduce %s with these edits", portable)
	}
	if dest == "" {
		return p, nil
	}
	out, err := tree.Outside(r.Dir, dest)
	if err != nil {
		return nil, err
	}
	if err := store.SaveDocument(out, p); err != nil {
		return nil, err
	}
	return result{"file": dest, "edits": len(p.Edits), "base": p.Base}, nil
}

// New --file inputs use the proposed placement regardless of flag order.
// Existing proposal bytes already use storage names. For a coupled change
// expand the layout in memory only, without running any partial program.
func projectPlanFiles(r *store.Repo, v emit.View, p model.Proposal, first int) error {
	var pending []model.Edit
	for _, e := range p.Edits[first:] {
		if f := e.File; f != nil && f.Data != nil && strings.HasSuffix(f.Name, ".go") {
			pending = append(pending, e)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	layout := p
	layout.Edits = nil
	for _, e := range p.Edits {
		if e.File == nil || e.At == "." && e.File.Name == "go.mod" {
			layout.Edits = append(layout.Edits, e)
		}
	}
	if len(layout.Edits) > 0 {
		root, _, err := r.Rebuild(layout, r.Actor)
		if err != nil {
			return err
		}
		v.Root, err = emit.Connected(r.DB, root)
		if err != nil {
			return err
		}
		v.Module, _, err = emit.Module(v.Root.Files["go.mod"])
		if err != nil {
			return err
		}
	}
	for _, e := range pending {
		owner, err := v.Root.Find(e.At)
		if err != nil {
			return err
		}
		f := e.File
		data, err := v.StoreFile(owner, f.Name, *f.Data)
		if err != nil {
			return err
		}
		f.Data = &data
	}
	return nil
}

func changePlan(r *store.Repo, old emit.View, args []string) (any, error) {
	c, pos, err := changeFlags("change", args)
	if err != nil {
		return nil, err
	}
	stage := len(pos) == 3 && pos[1] == "--stage"
	if len(pos) == 1 {
		c.preview = true
	} else if len(pos) != 3 || c.preview || !stage && pos[1] != "--confirm" {
		return nil, fmt.Errorf("change PROPOSAL [--preview | --confirm DIGEST | --stage DIGEST]")
	}
	p, err := readPlan(r, pos[0])
	if err != nil {
		return nil, err
	}
	c.trial, c.selected, err = r.Rebuild(p, r.Actor)
	if err != nil {
		return nil, err
	}
	c.request = &p
	if !c.preview && pos[2] != c.digest() {
		return nil, fmt.Errorf("confirmation differs from proposal or candidate")
	}
	if !c.preview && (r.State.Team != nil) != stage {
		return nil, fmt.Errorf("managed proposals require --stage and independent review; local changes require --confirm")
	}
	if !stage {
		return evaluate(r, old, c)
	}
	c.preview = true
	preview, err := evaluate(r, old, c)
	if err != nil {
		return preview, err
	}
	data := preview.(result)
	if reason, ok := data["blocked"]; ok {
		return data, fmt.Errorf("cannot stage: %v", reason)
	}
	member := r.State.Team.Members[r.Actor]
	a := policy.Assignment{Actor: r.Actor, Revision: member.Revision, Task: member.Task, Slot: p.Scope}
	id, err := r.SaveNote(store.Submission{Proposal: &p})
	if err != nil {
		return nil, err
	}
	if err := r.Apply(store.Event{Action: "stage", Item: id, Assignment: &a, Root: p.Base, Ref: p.Base}, old, old); err != nil {
		return nil, err
	}
	data["stage"] = id
	data["preview"] = false
	return data, nil
}

func (c change) digest() string { return model.Digest(model.Encode([]any{c.request, c.trial})) }

func batchCandidate(r *store.Repo, old emit.View, e store.Event, p *model.Proposal, action string, publish bool, withdraw string) (any, error) {
	a := e.Assignment
	if a == nil || a.Slot != p.Scope {
		return nil, fmt.Errorf("inconsistent proposal assignment")
	}
	if err := r.State.Team.Current(*a); err != nil {
		return nil, err
	}
	if r.Actor != a.Actor || action != "proposal" {
		if err := r.State.Team.Admit(*a, r.Actor); err != nil {
			return nil, err
		}
	}
	root, pins, err := r.Rebuild(*p, a.Actor)
	if err != nil {
		return nil, err
	}
	event := store.Event{Action: action, Item: e.Item, Assignment: a, Details: &store.Review{Publish: publish, Batch: true}}
	if action == "apply" {
		review, err := r.State.Approved(e.Item, r.Actor)
		if err != nil {
			return nil, err
		}
		event.Approval = review.Op
		event.Details = review.Details
		withdraw = event.Details.Withdraw
	}
	r.Authority = model.Digest(model.Encode([]string{r.Authority, e.Item, a.Revision}))
	c := change{action: action, trial: root, selected: pins, request: p, managed: &event, preview: action == "proposal", withdraw: withdraw, cfg: settings{force: action == "review"}}
	return evaluate(r, old, c)
}
