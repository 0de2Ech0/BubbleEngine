package store

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/repository/provenance"
	"example.org/bubbleengine/internal/tree"
)

// Published is the authoritative set of releases. An object that made it
// to disk without a state transition is unreachable.

type State struct {
	Pending    *Intent               `json:"pending,omitempty"`
	Format     int                   `json:"format"`
	Root       string                `json:"root"`
	Published  map[string]string     `json:"published"`
	History    []Event               `json:"history"`
	Team       *policy.Team          `json:"team,omitempty"`
	Deliveries []provenance.Delivery `json:"deliveries,omitempty"`
}

type Event struct {
	Withdraw   string             `json:"withdraw,omitempty"`
	Op         string             `json:"op"`
	Action     string             `json:"action"`
	Previous   string             `json:"previous"`
	Root       string             `json:"root"`
	Ref        string             `json:"ref"`
	Selections map[string]string  `json:"selections,omitempty"`
	By         string             `json:"by,omitempty"`
	Assignment *policy.Assignment `json:"assignment,omitempty"`
	Item       string             `json:"item,omitempty"`
	Approval   string             `json:"approval,omitempty"`
	Details    *Review            `json:"review,omitempty"`
}

type Repo struct {
	Actor           string
	identity        string
	Authority       string
	ticket          string
	proofBase       string
	Proofs          map[string][]byte
	EvidenceWarning string
	Observe         func(stage string) error
	Guard           func() error // recheck mutable inputs inside the final writer lock
	Dir             string
	State           State
	DB              model.Catalog
	Base            string
}

func NewRepo(dir string) *Repo {
	return &Repo{Dir: dir, DB: model.Catalog{}, State: State{Format: model.FormatVersion, Published: map[string]string{}}}
}

func (r *Repo) meta(name string) string {
	return filepath.Join(r.Dir, ".bubble", name)
}

func readState(r *Repo) ([]byte, error) {
	info, err := os.Lstat(r.meta(""))
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("metadata is not a directory")
	}
	file, err := tree.CheckedPath(r.meta(""), "state.json")
	if err != nil {
		return nil, err
	}
	return os.ReadFile(file)
}

func OpenRepo(dir string) (*Repo, error) {
	r, err := loadRepo(dir)
	if err != nil {
		return nil, err
	}
	if r.State.Pending != nil {
		return nil, fmt.Errorf("operation %s needs be recover", r.State.Pending.Op)
	}
	return r, nil
}

func loadRepo(dir string) (*Repo, error) {
	r := NewRepo(dir)
	data, err := readState(r)
	if err != nil {
		return nil, fmt.Errorf("read project metadata: %w", err)
	}
	if err := unseal(data, &r.State); err != nil {
		return nil, fmt.Errorf("project metadata: %w", err)
	}
	supported, err := Readable(r.State.Format)
	if err != nil || !supported || r.State.Root == "" || len(r.State.History) == 0 {
		return nil, fmt.Errorf("invalid project metadata or format")
	}
	r.Base = model.Digest(data)
	if _, err := r.Load(r.State.Root); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Repo) object(ref string) (string, error) {
	id, sum, ok := strings.Cut(ref, "@")
	_, err := hex.DecodeString(sum)
	if !ok || !model.ValidID(id) || len(sum) != 64 || err != nil {
		return "", fmt.Errorf("invalid ref %q", ref)
	}
	return tree.CheckedPath(r.meta(""), "objects/"+sum+".json")
}

func (r *Repo) Load(ref string) (model.Bubble, error) {
	if r.State.Published[ref] == "" {
		return model.Bubble{}, fmt.Errorf("unpublished ref %q", ref)
	}
	if b, ok := r.DB[ref]; ok {
		return b, nil
	}
	file, err := r.object(ref)
	if err != nil {
		return model.Bubble{}, err
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return model.Bubble{}, fmt.Errorf("load %s: %w", ref, err)
	}
	var b model.Bubble
	if model.Digest(raw) != strings.Split(ref, "@")[1] || model.Decode(raw, &b) != nil || model.Reference(b) != ref {
		return model.Bubble{}, fmt.Errorf("corrupt object %s", ref)
	}
	r.DB[ref] = b
	for _, child := range b.Dependencies() {
		if _, err := r.Load(child); err != nil {
			return model.Bubble{}, err
		}
	}
	return b, nil
}

func operationID() (string, error) {
	var b [16]byte
	_, err := rand.Read(b[:])
	return hex.EncodeToString(b[:]), err
}

func atomicWrite(file string, data []byte) error {
	return stageAndRename(filepath.Dir(file), file, data, replaceMetadata)
}

// Interrupted temp files belong to metadata. Recheck the destination
// after flushing the staged bytes, immediately before replacement.
func stageAndRename(dir, file string, data []byte, install func(string, string) error) error {
	if err := tree.EnsureDir(filepath.Dir(file)); err != nil {
		return err
	}
	if err := tree.EnsureDir(dir); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".be-write-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(0644)
	}
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return install(tmp, file)
}

func (r *Repo) publish(ref, op string, state *State) error {
	if state.Published[ref] != "" {
		return nil
	}
	b, ok := r.DB[ref]
	if !ok {
		return fmt.Errorf("missing candidate %s", ref)
	}
	// Validate before descending. A failed staging pass can only leave
	// immutable objects outside the published index.
	if err := r.putObject(ref, b); err != nil {
		return err
	}
	for _, child := range b.Dependencies() {
		if err := r.publish(child, op, state); err != nil {
			return err
		}
	}
	state.Published[ref] = op
	return nil
}

func (r *Repo) putObject(ref string, b model.Bubble) error {
	file, err := r.object(ref)
	if err != nil {
		return err
	}
	data := model.Encode(b)
	if b.ID+"@"+model.Digest(data) != ref {
		return fmt.Errorf("invalid candidate %s", ref)
	}
	if current, err := os.ReadFile(file); errors.Is(err, fs.ErrNotExist) {
		return atomicWrite(file, data)
	} else if err != nil {
		return err
	} else if !bytes.Equal(current, data) {
		return fmt.Errorf("corrupt object %s", ref)
	}
	return nil
}

func (r *Repo) exclusive(fn func() error) error {
	if err := tree.EnsureDir(r.meta("")); err != nil {
		return err
	}
	lock, err := tree.CheckedPath(r.meta(""), "writer")
	if err != nil {
		return err
	}
	release, err := LockWriter(lock)
	if err != nil {
		return fmt.Errorf("writer busy: %w", err)
	}
	defer release()
	return fn()
}

func (r *Repo) checkBase() error {
	data, err := readState(r)
	if errors.Is(err, fs.ErrNotExist) && r.Base == "" {
		return nil
	}
	if err != nil {
		return err
	}
	if model.Digest(data) != r.Base {
		return fmt.Errorf("stale project, reopen and recompute")
	}
	return nil
}

// Confirmation belongs to the current holder, baseline and exact outcome.
// Even switching back to the same content cannot revive an old approval.
func (r *Repo) Withdrawal(old, next emit.View) ([]string, string) {
	if old.Root == nil || next.Root == nil || old.Root.Ref == next.Root.Ref {
		return nil, ""
	}
	lost := policy.Withdrawals(old.Plan, next.Plan)
	if len(lost) == 0 {
		return nil, ""
	}
	return lost, model.Digest(model.Encode([]any{r.State.Head(), old.Root.Ref, next.Root.Ref, lost, r.Authority}))
}

// Commit submits a single-reference event through Apply.
func (r *Repo) Commit(action, root, ref string, old, next emit.View) error {
	return r.Apply(Event{Action: action, Root: root, Ref: ref}, old, next)
}

// Apply is the sole selection transition. The caller supplies the exact views
// it verified, including any choice that did not require a source edit.
func (r *Repo) Apply(event Event, old, next emit.View) error {
	root, ref := event.Root, event.Ref
	return r.exclusive(func() error {
		if err := r.checkBase(); err != nil {
			return err
		}
		if _, want := r.Withdrawal(old, next); want != event.Withdraw || want != "" && r.State.Team != nil && r.State.Team.Owner != r.Actor {
			return fmt.Errorf("architecture withdrawal lacks current authorization")
		}
		if err := r.authorize(event); err != nil {
			return err
		}
		if event.By == "" {
			event.By = r.Actor
		}
		if next.Root == nil || next.Root.Ref != root || (old.Root != nil && old.Root.Ref != r.State.Root) {
			return fmt.Errorf("wrong candidate base or target")
		}
		plan, err := tree.PlanFiles(r.Dir, old, next)
		if err != nil {
			return err
		}
		op, err := operationID()
		if err != nil {
			return err
		}
		s := r.State
		if r.Base == "" {
			if err := r.beginFirst(); err != nil {
				return err
			}
		}
		s.Published = maps.Clone(r.State.Published)
		if err := r.publish(ref, op, &s); err != nil {
			return err
		}
		for _, at := range model.Keys(event.Selections) {
			if err := r.publish(event.Selections[at], op, &s); err != nil {
				return err
			}
		}
		if err := r.publish(root, op, &s); err != nil {
			return err
		}
		event.Op = op
		event.Previous = s.Root
		s.History = append(s.History, event)
		s.Root = root
		s.Pending = &Intent{Op: op, Writes: plan}
		if err := r.step("prepared"); err != nil {
			return err
		}
		if err := r.finalCheck(s); err != nil {
			return err
		}
		if err := r.record(s); err != nil {
			return err
		}
		if event.Previous == "" {
			if err := r.endFirst(); err != nil {
				return err
			}
		}
		if err := r.step("visible"); err != nil {
			return err
		}
		if err := r.finish(next); err != nil {
			return err
		}
		if err := r.saveProofs(); err != nil {
			r.EvidenceWarning = err.Error()
		}
		return nil
	})
}

func writeOne(dir string, w tree.Write, next emit.View) error {
	_, now, err := tree.Current(dir, w.Name)
	if err != nil {
		return err
	}
	if now == w.After {
		return nil
	}
	if now != w.Before {
		return fmt.Errorf("%s: conflict, keep current file", w.Name)
	}
	target, err := tree.CheckedPath(dir, w.Name)
	if err != nil {
		return err
	}
	if w.After == "" {
		return os.Remove(target)
	}
	if tree.Fingerprint(next, w.Name) != w.After {
		return fmt.Errorf("%s: invalid target", w.Name)
	}
	return stageAndRename(filepath.Join(dir, ".bubble"), target, next.Files[w.Name].Data, func(tmp, file string) error {
		_, hash, err := tree.Current(dir, w.Name)
		if err != nil {
			return err
		}
		if hash != w.Before {
			return fmt.Errorf("%s: changed during write", w.Name)
		}
		return os.Rename(tmp, file)
	})
}
