package store

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/tree"
)

// A reviewer may publish exactly the staged asset at its assigned position.
type Submission struct {
	Proposal *model.Proposal `json:"proposal,omitempty"`
	Draft    string          `json:"draft"`
	Asset    model.Bubble    `json:"asset"`
}

// Private draft, proposal and review records use their exact content as
// identifiers. Only records referenced by successful events carry authority.
func (r *Repo) notePath(id string) (string, error) {
	if raw, err := hex.DecodeString(id); err != nil || len(raw) != 32 {
		return "", fmt.Errorf("invalid record id")
	}
	return tree.CheckedPath(r.meta(""), "notes/"+id+".json")
}

func (r *Repo) SaveNote(value any) (string, error) {
	raw := model.Encode(value)
	id := model.Digest(raw)
	file, err := r.notePath(id)
	if err != nil {
		return "", err
	}
	if current, err := os.ReadFile(file); err == nil {
		if model.Digest(current) != id {
			return "", fmt.Errorf("damaged record %s", id)
		}
		return id, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	// Notes are never authoritative before their event is committed.
	if err := tree.EnsureDir(filepath.Dir(file)); err != nil {
		return "", err
	}
	if err := atomicWrite(file, raw); err != nil {
		return "", err
	}
	return id, nil
}

func (r *Repo) Note(id string, out any) error {
	file, err := r.notePath(id)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("unavailable record %s", id)
	}
	if model.Digest(raw) != id || model.Decode(raw, out) != nil {
		return fmt.Errorf("damaged record %s", id)
	}
	return nil
}

func (s State) FindEvent(action, id string) (Event, error) {
	for i := len(s.History) - 1; i >= 0; i-- {
		e := s.History[i]
		if e.Item == id && e.Action == action {
			return e, nil
		}
	}
	return Event{}, fmt.Errorf("%s required for %s", action, id)
}

// A root that moved away and back must not silently resurrect old work.
func (s State) Head() string {
	for i := len(s.History) - 1; i >= 0; i-- {
		if e := s.History[i]; e.Root != e.Previous {
			return e.Op
		}
	}
	return ""
}

func (s State) Approved(id, actor string) (Event, error) {
	e, err := s.FindEvent("review", id)
	if err != nil {
		return Event{}, err
	}
	if e.By != actor || s.Team == nil || e.Details == nil || e.Details.Revision != s.Team.Members[actor].Revision {
		return Event{}, fmt.Errorf("review is stale or belongs to a different reviewer")
	}
	if e.Root != s.Root {
		return Event{}, fmt.Errorf("review baseline changed")
	}
	return e, nil
}
