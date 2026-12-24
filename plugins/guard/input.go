package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Read only the fields we consume. A binding, ledger or proposal we will
// write back is decoded strictly. Existing edits pass through untouched.
type view struct {
	Version int
	snapshot
	Previous       *snapshot
	Baseline       *proposal
	ProposalSHA256 string
	Limit          string
}

type snapshot struct {
	Root      string
	Positions []position
	Assets    map[string]asset
	Graph     struct {
		Effects map[string]struct{ Needs []struct{ Kind string } }
	}
}
type position struct{ Slot, Ref, Role string }
type asset struct {
	ID, Effect string
	Ports      []struct{ ID, Dir string }
	Bindings   []binding
}
type proposal struct {
	Version   int               `json:"version"`
	Base      string            `json:"base"`
	Head      string            `json:"head"`
	Authority string            `json:"authority"`
	Scope     string            `json:"scope"`
	Edits     []json.RawMessage `json:"edits"`
}
type binding struct {
	With   map[string]string `json:"with,omitempty"`
	Group  string            `json:"group,omitempty"`
	ID     string            `json:"id"`
	Target string            `json:"target"`
	Timing string            `json:"timing"`
	Phase  string            `json:"phase,omitempty"`
	Check  string            `json:"check"`
	Input  int               `json:"input,omitempty"`
	Want   int               `json:"want,omitempty"`
	Share  bool              `json:"share,omitempty"`
	Read   string            `json:"read,omitempty"`
	Probe  string            `json:"probe,omitempty"`
}

type delta struct {
	Before *binding `json:"before,omitempty"`
	After  *binding `json:"after,omitempty"`
}

type ledger struct {
	Version int                `json:"version"`
	Group   string             `json:"group"`
	Owner   string             `json:"owner"`
	Asset   string             `json:"asset"`
	Items   map[string]binding `json:"items"`
}

func strict(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("extraneous JSON data")
	}
	return nil
}

func (b *binding) UnmarshalJSON(data []byte) error {
	type plain binding
	return strict(data, (*plain)(b))
}

// No access to repository services, identity or command execution. State is
// a comparison aid for the operator, never a capability or a review.
func openView(file, base string) (view, proposal, error) {
	var v view
	var p proposal
	raw, err := os.ReadFile(file)
	if err != nil {
		return v, p, err
	}
	if err = json.Unmarshal(raw, &v); err != nil {
		return v, p, err
	}
	if v.Version != 1 || v.Root == "" || v.Baseline == nil || v.Baseline.Version != 1 || v.Baseline.Head == "" || v.Baseline.Authority == "" || v.Baseline.Scope == "" || len(v.Baseline.Edits) > 0 {
		return v, p, fmt.Errorf("expected be view v1 with a current editable baseline")
	}
	p = *v.Baseline
	if v.ProposalSHA256 == "" {
		if base != "" || p.Base != v.Root {
			return v, p, fmt.Errorf("use be view --plan FILE for the proposal")
		}
	} else {
		if base == "" || v.Previous == nil || p.Base != v.Previous.Root {
			return v, p, fmt.Errorf("supply --from with the original proposal")
		}
		data, err := os.ReadFile(base)
		if err != nil {
			return v, p, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != v.ProposalSHA256 {
			return v, p, fmt.Errorf("different proposal bytes")
		}
		p = proposal{}
		if err = strict(data, &p); err != nil {
			return v, p, err
		}
		b := v.Baseline
		if p.Version != 1 || p.Base != b.Base || p.Head != b.Head || p.Authority != b.Authority || !within(b.Scope, p.Scope) || len(p.Edits) == 0 {
			return v, p, fmt.Errorf("proposal baseline mismatch")
		}
	}
	seen := map[string]bool{}
	for _, pos := range v.Positions {
		if seen[pos.Slot] || pos.Ref == "" || pos.Slot == "" || v.Assets[pos.Ref].ID == "" || pos.Role == "" {
			return v, p, fmt.Errorf("inconsistent position %q", pos.Slot)
		}
		seen[pos.Slot] = true
	}
	if v.ref(".") != v.Root {
		return v, p, fmt.Errorf("missing root position")
	}
	return v, p, nil
}

func (s snapshot) ref(at string) string {
	for _, p := range s.Positions {
		if p.Slot == at && p.Role == "component" {
			return p.Ref
		}
	}
	return ""
}

func within(base, at string) bool {
	return base == "." || base == at || strings.HasPrefix(at, base+"/")
}

var groupPattern = regexp.MustCompile("^[a-z][a-z0-9_]*$")

func readLedger(file, group, owner, asset string) (ledger, error) {
	l := ledger{1, group, owner, asset, map[string]binding{}}
	if file == "" {
		return l, nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return l, err
	}
	var old ledger
	if err = strict(data, &old); err != nil {
		return l, err
	}
	if old.Version != 1 || old.Owner != owner || old.Asset != asset || old.Group != group || old.Items == nil {
		return l, fmt.Errorf("state does not match this group and owner")
	}
	for key, b := range old.Items {
		if key != b.Target || b.Timing != "test" || b.Group != group || b.ID != entryID(group, key) {
			return l, fmt.Errorf("inconsistent state at %s", key)
		}
	}
	return old, nil
}

// Save fresh, explicit outputs only. An engine must still verify every
// previous value and the whole candidate, independently of the suggestion.
func writeNew(file string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(file))
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	for _, part := range strings.Split(filepath.ToSlash(abs), "/") {
		if strings.EqualFold(part, ".bubble") {
			return fmt.Errorf("choose a destination outside metadata")
		}
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}
