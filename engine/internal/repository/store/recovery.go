package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/tree"
)

// The receipt and the new choice become visible together. Pending can be
// cleared only after the file operations of that same receipt have completed.
type Intent struct {
	Op     string       `json:"op"`
	Writes []tree.Write `json:"writes"`
}

type envelope struct {
	Body State  `json:"body"`
	Sum  string `json:"sha256"`
}

// CanStart recognizes a first writer interrupted before state.json became
// visible. Objects alone cannot distinguish this from a damaged old project.
// A preview only reads this condition. Apply rechecks it under the lock.
func (r *Repo) CanStart() error {
	info, err := os.Lstat(r.meta(""))
	if os.IsNotExist(err) {
		return nil
	}
	invalid := fmt.Errorf("existing or damaged project metadata, use a snapshot")
	if err != nil || !info.IsDir() {
		return invalid
	}
	entries, err := os.ReadDir(r.meta(""))
	if err != nil {
		return err
	}
	writer, starting := false, false
	for _, entry := range entries {
		name := entry.Name()
		switch {
		case name == "writer" && entry.Type().IsRegular():
			writer = true
		case name == "starting" && entry.Type().IsRegular():
			s, err := entry.Info()
			if err != nil || s.Size() != 0 {
				return invalid
			}
			starting = true
		case name == "objects" && entry.IsDir(), strings.HasPrefix(name, ".be-write-") && entry.Type().IsRegular():
		default:
			return invalid
		}
	}
	if !writer || len(entries) > 1 && !starting {
		return invalid
	}
	return nil
}

func (r *Repo) beginFirst() error {
	if err := r.CanStart(); err != nil {
		return err
	}
	f, err := os.OpenFile(r.meta("starting"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

func (r *Repo) endFirst() error {
	file := r.meta("starting")
	info, err := os.Lstat(file)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() != 0 {
		return fmt.Errorf("damaged initial metadata")
	}
	return os.Remove(file)
}

func unseal(data []byte, state *State) error {
	var env envelope
	if err := model.Decode(data, &env); err != nil {
		return err
	}
	if model.Digest(model.Encode(env.Body)) != env.Sum {
		return fmt.Errorf("checksum mismatch")
	}
	*state = env.Body
	return nil
}

func (r *Repo) record(state State) error {
	data := model.Encode(envelope{state, model.Digest(model.Encode(state))})
	if err := atomicWrite(r.meta("state.json"), data); err != nil {
		return err
	}
	r.Base = model.Digest(data)
	r.State = state
	return nil
}

func (r *Repo) step(phase string) error {
	if r.Observe != nil {
		return r.Observe(phase)
	}
	return nil
}

func (r *Repo) finish(view emit.View) error {
	for _, w := range r.State.Pending.Writes {
		if err := writeOne(r.Dir, w, view); err != nil {
			return fmt.Errorf("pending %s: %w", r.State.Pending.Op, err)
		}
		if err := r.step("file"); err != nil {
			return err
		}
	}
	if err := r.step("written"); err != nil {
		return err
	}
	// Another editor may have changed an early file while later files
	// were being installed. Keep the intent until the entire set agrees.
	for _, w := range r.State.Pending.Writes {
		_, now, err := tree.Current(r.Dir, w.Name)
		if err != nil {
			return err
		}
		if now != w.After {
			return fmt.Errorf("pending %s: %s changed during checkout", r.State.Pending.Op, w.Name)
		}
	}
	state := r.State
	state.Pending = nil
	return r.record(state)
}

// Recover re-derives the entire write set from immutable versions. A broken
// receipt, an unrelated root or an intervening edit cannot authorize a write.
func Recover(dir string) (any, error) {
	handle := NewRepo(dir)
	if info, err := os.Lstat(handle.meta("")); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("missing project metadata")
	}
	var report map[string]any
	err := handle.exclusive(func() error {
		r, err := loadRepo(dir)
		if err != nil {
			if _, stat := os.Lstat(handle.meta("state.json")); errors.Is(stat, fs.ErrNotExist) {
				if err := handle.CanStart(); err != nil {
					return err
				}
				report = map[string]any{"state": "not committed"}
				return nil
			}
			return err
		}
		if r.State.Team != nil {
			if err := r.Identify(os.Getenv("BE_IDENTITY")); err != nil {
				return err
			}
			if r.Actor != r.State.Team.Owner {
				return fmt.Errorf("owner required for managed recovery")
			}
		}
		last := r.State.History[len(r.State.History)-1]
		report = map[string]any{"state": "complete", "root": r.State.Root, "operation": last.Op}
		plan := r.State.Pending
		if plan == nil {
			return nil
		}
		if last.Op != plan.Op || last.Root != r.State.Root || r.State.Published[last.Ref] == "" {
			return fmt.Errorf("inconsistent recovery receipt %s", plan.Op)
		}
		for _, ref := range append([]string{last.Ref}, releasedBy(last)...) {
			if _, err := r.Load(ref); err != nil {
				return err
			}
		}
		var prior emit.View
		if last.Previous != "" {
			if _, err = r.Load(last.Previous); err != nil {
				return err
			}
			prior, err = emit.Render(r.DB, last.Previous)
			if err != nil {
				return err
			}
		}
		next, err := emit.Render(r.DB, last.Root)
		if err != nil {
			return err
		}
		derived, err := tree.PlanFiles(dir, prior, next)
		if err != nil {
			return err
		}
		if !slices.Equal(derived, plan.Writes) {
			return fmt.Errorf("inconsistent write set %s", plan.Op)
		}
		if last.Previous == "" {
			if err := r.endFirst(); err != nil {
				return err
			}
		}
		report["state"] = "recovered"
		return r.finish(next)
	})
	return report, err
}

func releasedBy(event Event) []string {
	refs := make([]string, 0, len(event.Selections))
	for _, at := range model.Keys(event.Selections) {
		refs = append(refs, event.Selections[at])
	}
	return refs
}
