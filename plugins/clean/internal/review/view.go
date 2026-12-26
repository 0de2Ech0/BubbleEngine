// Package review derives advisory findings from supplied BE projections. It
// never opens a checkout, invokes project code or changes a test verdict.
package review

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
)

// View reads only the public fields needed by Clean. Unrecognized additions
// to the view do not alter the interpretation of the fields below.
type View struct {
	Version      int
	Root, Module string
	Positions    []position
	Assets       map[string]struct {
		ID, Go   string
		Bindings []json.RawMessage
	}
	Files Files
	Facts []map[string]string
	Graph struct {
		Packages map[string]unit
		Effects  map[string]effect
	}
	Architecture []struct{ Owner, Rule, Version, At, Status string }
	Forecast     *struct {
		Environment string
		Units       map[string]struct{ Inputs, Slot, Reason string }
	}
	Previous *struct {
		Root      string
		Positions []position
	}
	bySlot map[string]position
}

type position struct{ Slot, Ref, Role string }
type unit struct {
	Owner, Version       string
	Imports, TestImports []string
}
type effect struct {
	Declared, Static, Reason string
	Needs                    []struct {
		Kind string
		Via  []string
	}
}

// Files is the inventory supplied to a detached checkout scan.
type Files map[string]File

// File describes the projected file, not the stored (possibly packed) source.
type File struct {
	Owner, SHA256 string
	Bytes         int64
	Generated     bool
	Lines         *int
}

// Source selects handwritten Go across build targets. Fixture data, generated
// wrappers and vendored code must not earn coverage or trigger source hints.
func (f File) Source(name string) bool {
	if f.Generated || f.Lines == nil || !strings.HasSuffix(name, ".go") {
		return false
	}
	for _, s := range strings.Split(name, "/") {
		if s == "testdata" || s == "fixtures" || s == "vendor" {
			return false
		}
	}
	return true
}

func digest(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil && strings.ToLower(s) == s
}

// Decode checks identities and ownership before joining independent inputs.
func Decode(data []byte) (View, error) {
	var v View
	if err := json.Unmarshal(data, &v); err != nil {
		return View{}, fmt.Errorf("view: %w", err)
	}
	if v.Version != 1 || v.Root == "" || v.Graph.Packages == nil || v.Files == nil {
		return View{}, fmt.Errorf("expected a v1 be view --out projection")
	}
	if err := v.index(); err != nil {
		return View{}, err
	}
	if err := v.checkFiles(); err != nil {
		return View{}, err
	}
	if err := v.checkGraph(); err != nil {
		return View{}, err
	}
	return v, nil
}

func (v View) checkGraph() error {
	for name, u := range v.Graph.Packages {
		if name == "" || u.Version == "" || v.bySlot[u.Owner].Ref != u.Version {
			return fmt.Errorf("package %q has no matching position", name)
		}
	}
	for _, f := range v.Facts {
		switch f["kind"] {
		case "wire", "port", "binding":
			if v.bySlot[f["at"]].Ref == "" || f["kind"] == "wire" && v.bySlot[f["to"]].Ref == "" {
				return fmt.Errorf("unknown %s position %q", f["kind"], f["at"])
			}
		}
	}
	return nil
}

// Metadata identifies ignored directory entries even on case-folding systems.
func Metadata(s string) bool { return strings.EqualFold(s, ".bubble") || strings.EqualFold(s, ".git") }

func under(at, slot string) bool { return at == "." || slot == at || strings.HasPrefix(slot, at+"/") }

func (v *View) index() error {
	v.bySlot = map[string]position{}
	for _, p := range v.Positions {
		a := v.Assets[p.Ref]
		id, hash, ok := strings.Cut(p.Ref, "@")
		if p.Slot == "" || v.bySlot[p.Slot].Ref != "" || !ok || id == "" || a.ID != id || !digest(hash) {
			return fmt.Errorf("invalid or duplicate position %q", p.Slot)
		}
		v.bySlot[p.Slot] = p
	}
	if v.bySlot["."].Ref != v.Root {
		return fmt.Errorf("root and position disagree")
	}
	return nil
}

func (v View) checkFiles() error {
	for name, f := range v.Files {
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, ":\\\x00") || !digest(f.SHA256) || f.Bytes < 0 || v.bySlot[f.Owner].Ref == "" {
			return fmt.Errorf("invalid file measurement %q", name)
		}
		for _, s := range strings.Split(name, "/") {
			if Metadata(s) {
				return fmt.Errorf("metadata in view %q", name)
			}
		}
	}
	return nil
}
