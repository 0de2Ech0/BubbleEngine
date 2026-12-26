package main

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/tree"
	"example.org/bubbleengine/internal/verify"
)

// A draft contains only a single native position's hand-maintained files.
// Generated code and other positions cannot ride along on a submission.
type workspace struct {
	Work      policy.Assignment `json:"work"`
	Directory string            `json:"directory"`
	Head      string            `json:"head"`
	Ref       string            `json:"ref"`
}

func newDraft(r *store.Repo, v emit.View, at, dest string) (any, error) {
	member := r.State.Team.Members[r.Actor]
	work := policy.Assignment{Actor: r.Actor, Revision: member.Revision, Task: member.Task, Slot: at}
	if err := r.State.Team.Current(work); err != nil {
		return nil, err
	}
	p, err := v.Root.Find(at)
	if err != nil {
		return nil, err
	}
	if p.Go == "" || strings.HasPrefix(p.Dir, "vendor/") {
		return nil, fmt.Errorf("draft requires a native application package")
	}
	dest, err = tree.Outside(r.Dir, dest)
	if err != nil {
		return nil, err
	}
	source := emit.View{Files: map[string]emit.File{}}
	for name, data := range p.Files {
		if f, ok := v.Files[path.Join(p.Dir, name)]; ok && f.Owner == at {
			data = f.Data
		}
		source.Files[name] = emit.File{Data: data}
	}
	if err := Export(dest, source); err != nil {
		return nil, err
	}
	note := workspace{work, dest, r.State.Head(), p.Ref}
	id, err := r.SaveNote(note)
	if err != nil {
		return nil, err
	}
	e := store.Event{Action: "draft", Item: id, Assignment: &work, Root: r.State.Root, Ref: p.Ref}
	if err := r.Apply(e, v, v); err != nil {
		return nil, err
	}
	return result{"draft": id, "author": r.Actor, "task": work.Task, "slot": at, "ref": p.Ref, "files": model.Keys(p.Files)}, nil
}

func workspaceFor(r *store.Repo, id string) (workspace, error) {
	var dir workspace
	e, err := r.State.FindEvent("draft", id)
	if err != nil {
		return dir, err
	}
	if err := r.Note(id, &dir); err != nil {
		return dir, err
	}
	if e.Assignment == nil || *e.Assignment != dir.Work || dir.Ref != e.Ref {
		return dir, fmt.Errorf("inconsistent draft record")
	}
	if err := r.State.Team.Current(dir.Work); err != nil {
		return dir, err
	}
	ref, err := r.DB.At(r.State.Root, dir.Work.Slot)
	if err != nil || ref != dir.Ref || dir.Head != r.State.Head() {
		return dir, fmt.Errorf("stale draft baseline at %s", dir.Work.Slot)
	}
	return dir, nil
}

func (w workspace) read(r *store.Repo, v emit.View) (model.Bubble, error) {
	out := r.DB[w.Ref]
	p, err := v.Root.Find(w.Work.Slot)
	if err != nil {
		return out, err
	}
	dest, err := tree.Outside(r.Dir, w.Directory)
	if err != nil || dest != w.Directory {
		return out, fmt.Errorf("draft directory changed")
	}
	info, err := os.Lstat(dest)
	if err != nil || !info.IsDir() {
		return out, fmt.Errorf("draft directory unavailable")
	}
	files, err := tree.ScanFiles(dest)
	if err != nil {
		return out, err
	}
	for _, name := range model.Keys(out.Files) {
		if _, ok := files[name]; !ok {
			return out, fmt.Errorf("%s: missing draft input", name)
		}
	}
	for _, name := range model.Keys(files) {
		if _, ok := out.Files[name]; !ok {
			return out, fmt.Errorf("%s: unexpected draft input", name)
		}
		files[name], err = v.StoreFile(p, name, files[name])
		if err != nil {
			return out, err
		}
	}
	out.Files = files
	return out, nil
}

func (w workspace) unchanged(r *store.Repo, v emit.View, ref string) error {
	b, err := w.read(r, v)
	if err != nil {
		return err
	}
	if model.Reference(b) != ref {
		return fmt.Errorf("draft changed since staging")
	}
	return nil
}

func stage(r *store.Repo, v emit.View, id string) (any, error) {
	w, err := workspaceFor(r, id)
	if err != nil {
		return nil, err
	}
	if r.Actor != w.Work.Actor {
		return nil, fmt.Errorf("only stage your own draft")
	}
	b, err := w.read(r, v)
	if err != nil {
		return nil, err
	}
	ref := r.DB.Put(b)
	if ref == w.Ref {
		return nil, fmt.Errorf("%s: no edits", w.Work.Slot)
	}
	trial, err := r.DB.Select(r.State.Root, w.Work.Slot, ref)
	if err != nil {
		return nil, err
	}
	preview, err := emit.Render(r.DB, trial)
	if err != nil {
		return nil, err
	}
	if grant := r.State.Team.Members[r.Actor]; grant.Limit != "" || grant.TestLimit != "" {
		idx, err := verify.Analyze(preview)
		if err != nil {
			return nil, err
		}
		if err := verify.Limit(v, preview, idx, grant); err != nil {
			return nil, err
		}
	}
	key, err := r.SaveNote(store.Submission{Draft: id, Asset: b})
	if err != nil {
		return nil, err
	}
	guard(r, func() error { return w.unchanged(r, v, ref) })
	e := store.Event{Action: "stage", Item: key, Assignment: &w.Work, Root: r.State.Root, Ref: w.Ref}
	if err := r.Apply(e, v, v); err != nil {
		return nil, err
	}
	return result{"stage": key, "author": r.Actor, "candidate": trial, "slot": w.Work.Slot, "ref": ref, "base": r.State.Root}, nil
}

func candidate(r *store.Repo, v emit.View, action, id string, publish bool, withdraw ...string) (any, error) {
	e, err := r.State.FindEvent("stage", id)
	if err != nil {
		return nil, err
	}
	var s store.Submission
	if err := r.Note(id, &s); err != nil {
		return nil, err
	}
	if s.Proposal != nil {
		digest := ""
		if len(withdraw) > 0 {
			digest = withdraw[0]
		}
		return batchCandidate(r, v, e, s.Proposal, action, publish, digest)
	}
	if len(withdraw) > 0 {
		return nil, fmt.Errorf("no architecture withdrawal on native draft")
	}
	w, err := workspaceFor(r, s.Draft)
	if err != nil {
		return nil, err
	}
	if e.Assignment == nil || *e.Assignment != w.Work {
		return nil, fmt.Errorf("inconsistent assignment")
	}
	if r.Actor != w.Work.Actor || action != "proposal" {
		if err := r.State.Team.Admit(w.Work, r.Actor); err != nil {
			return nil, err
		}
	}
	ref := r.DB.Put(s.Asset)
	trial, err := r.DB.Select(r.State.Root, w.Work.Slot, ref)
	if err != nil {
		return nil, err
	}
	if action == "proposal" {
		changes := map[string]result{}
		for name, data := range s.Asset.Files {
			before := r.DB[w.Ref].Files[name]
			if !bytes.Equal(data, before) {
				changes[name] = result{"before": before, "after": data}
			}
		}
		return result{"stage": id, "author": w.Work.Actor, "task": w.Work.Task, "slot": w.Work.Slot,
			"base": r.State.Root, "ref": ref, "candidate": trial, "changedBase64": changes}, nil
	}
	if err := w.unchanged(r, v, ref); err != nil {
		return nil, err
	}
	event := store.Event{Action: action, Item: id, Assignment: &w.Work}
	if action == "review" {
		event.Details = &store.Review{Publish: publish}
	}
	if action == "apply" {
		review, err := r.State.Approved(id, r.Actor)
		if err != nil {
			return nil, err
		}
		event.Approval = review.Op
		event.Details = review.Details
	}
	guard(r, func() error {
		var now store.Submission
		if err := r.Note(id, &now); err != nil {
			return err
		}
		var note workspace
		if err := r.Note(s.Draft, &note); err != nil {
			return err
		}
		return w.unchanged(r, v, ref)
	})
	r.Authority = model.Digest(model.Encode([]string{r.Authority, id, w.Work.Revision}))
	return evaluate(r, v, change{action: action, selected: map[string]string{w.Work.Slot: ref},
		trial: trial, managed: &event, cfg: settings{force: action == "review"}})
}
