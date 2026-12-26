package model

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"example.org/bubbleengine/internal/boundary"
)

// Bubble is the only releasable unit. A Go package implements its ports
// directly. An assembly delegates its ports to pinned child positions.
type Bubble struct {
	Assertions  []Assertion       `json:"assertions,omitempty"`
	ID          string            `json:"id"`
	Doc         string            `json:"doc,omitempty"`
	Go          string            `json:"go,omitempty"`
	Files       map[string][]byte `json:"files,omitempty"`
	Ports       []boundary.Port   `json:"ports,omitempty"`
	Slots       []Slot            `json:"slots,omitempty"`
	Links       []Link            `json:"links,omitempty"`
	Bindings    []Binding         `json:"bindings,omitempty"`
	Examples    []Example         `json:"examples,omitempty"`
	Read        string            `json:"read,omitempty"`
	Effect      string            `json:"effect,omitempty"`
	DerivedFrom string            `json:"derivedFrom,omitempty"`
	Targets     []Target          `json:"targets,omitempty"`
}

// A boundary names a package by occurrence relative to its own root.
// No source filename, module prefix or export directory is stored here.
type Target struct {
	Name string `json:"name"`
	Slot string `json:"slot"`
}

type Slot struct {
	ID   string `json:"id"`
	Ref  string `json:"ref"`
	Dir  string `json:"dir,omitempty"`
	Open bool   `json:"open,omitempty"`
}

type Link struct {
	Need string `json:"need"`
	Give string `json:"give"`
}

type Catalog map[string]Bubble

type Definition struct {
	Bubble
	Source string `json:"source,omitempty"`
}

type Recipe struct {
	Root   string       `json:"root"`
	Assets []Definition `json:"assets"`
}

func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func Encode(value any) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		// Only closed, JSON-compatible value types are stored in the catalog.
		panic(err)
	}
	return data
}

func Reference(b Bubble) string {
	return b.ID + "@" + Digest(Encode(b))
}

// Put interns one immutable value. To edit a value, copy its mutable fields.
func (db Catalog) Put(b Bubble) string {
	ref := Reference(b)
	db[ref] = b
	return ref
}

func SplitSlot(s string) ([]string, error) {
	if s == "." {
		return nil, nil
	}
	steps := strings.Split(s, "/")
	for _, name := range steps {
		if !ValidID(name) || name == "self" {
			return nil, fmt.Errorf("invalid slot path %q", s)
		}
	}
	return steps, nil
}

func (db Catalog) At(root, slot string) (string, error) {
	steps, err := SplitSlot(slot)
	if err != nil {
		return "", err
	}
	ref := root
	for _, id := range steps {
		children := db[ref].Slots
		ref = ""
		for _, child := range children {
			if id == child.ID {
				ref = child.Ref
				break
			}
		}
		if ref == "" {
			return "", fmt.Errorf("%s: no slot %q", slot, id)
		}
	}
	if _, ok := db[ref]; !ok {
		return "", fmt.Errorf("%s: unknown ref %q", slot, ref)
	}
	return ref, nil
}

// Select builds a trial root, copying only the selected ancestor chain.
// No workspace or publication record is changed by this calculation.
func (db Catalog) Select(root, slot, next string) (string, error) {
	return db.selectAt(root, slot, next, false)
}

func (db Catalog) Replace(root, slot, next string) (string, error) {
	return db.selectAt(root, slot, next, true)
}

func (db Catalog) selectAt(root, slot, next string, switchProvider bool) (string, error) {
	if err := db.checkChoice(root, slot, next, switchProvider); err != nil {
		return "", err
	}
	steps, _ := SplitSlot(slot)
	return db.replace(root, steps, next), nil
}

func (db Catalog) checkChoice(root, slot, next string, switchProvider bool) error {
	old, err := db.At(root, slot)
	if err != nil {
		return err
	}
	before := db[old]
	after, ok := db[next]
	if !ok {
		return fmt.Errorf("%s: unknown ref %q", slot, next)
	}
	if switchProvider {
		steps, _ := SplitSlot(slot)
		if len(steps) == 0 {
			return fmt.Errorf("cannot replace the project identity")
		}
		owner := root
		for i, id := range steps {
			for _, s := range db[owner].Slots {
				if s.ID == id {
					if i == len(steps)-1 && !s.Open {
						return fmt.Errorf("%s: closed position", slot)
					}
					owner = s.Ref
					break
				}
			}
		}
	} else if before.ID != after.ID {
		return fmt.Errorf("%s: asset %q cannot replace %q", slot, after.ID, before.ID)
	}
	return Compatible(slot, boundary.Structural(before.Ports), boundary.Structural(after.Ports))
}

func (db Catalog) replace(ref string, steps []string, next string) string {
	if len(steps) == 0 {
		return next
	}
	b := db[ref]
	b.Slots = append([]Slot(nil), b.Slots...)
	for i, c := range b.Slots {
		if c.ID == steps[0] {
			b.Slots[i].Ref = db.replace(c.Ref, steps[1:], next)
			break
		}
	}
	return db.Put(b)
}

// Resolve accepts local aliases only at the editing boundary. Persisted
// versions refer to complete content addresses, never a moving "latest".
func (r Recipe) Resolve(db Catalog) (string, error) {
	defs := map[string]Bubble{}
	for _, d := range r.Assets {
		if !ValidID(d.ID) {
			return "", fmt.Errorf("invalid asset ID %q", d.ID)
		}
		if _, ok := defs[d.ID]; ok {
			return "", fmt.Errorf("duplicate asset %s", d.ID)
		}
		defs[d.ID] = d.Bubble
	}
	done := map[string]string{}
	stack := map[string]bool{}
	var pin func(string) (string, error)
	pin = func(id string) (string, error) {
		if _, ok := db[id]; ok {
			return id, nil
		}
		if ref, ok := done[id]; ok {
			return ref, nil
		}
		if stack[id] {
			return "", fmt.Errorf("containment cycle at %s", id)
		}
		b, ok := defs[id]
		if !ok {
			return "", fmt.Errorf("unknown asset %q", id)
		}
		stack[id] = true
		b.Slots = append([]Slot(nil), b.Slots...)
		for i, s := range b.Slots {
			ref, err := pin(s.Ref)
			if err != nil {
				return "", fmt.Errorf("%s/%s: %w", id, s.ID, err)
			}
			b.Slots[i].Ref = ref
		}
		b.Bindings = append([]Binding(nil), b.Bindings...)
		for i, h := range b.Bindings {
			if len(h.With) > 0 {
				b.Bindings[i].With = map[string]string{}
				for _, key := range Keys(h.With) {
					value := h.With[key]
					if id, ok := strings.CutPrefix(value, "@"); ok && ValidID(id) {
						ref, err := pin(id)
						if err != nil {
							return "", err
						}
						value = ref
					}
					b.Bindings[i].With[key] = value
				}
			}
			if h.Probe != "" {
				ref, err := pin(h.Probe)
				if err != nil {
					return "", fmt.Errorf("%s observation %s: %w", id, h.ID, err)
				}
				b.Bindings[i].Probe = ref
			}
			if strings.Contains(h.Check, "/") {
				continue
			}
			ref, err := pin(h.Check)
			if err != nil {
				return "", fmt.Errorf("%s binding %s: %w", id, h.ID, err)
			}
			b.Bindings[i].Check = ref
		}
		delete(stack, id)
		done[id] = db.Put(b)
		return done[id], nil
	}
	root, err := pin(r.Root)
	if err != nil {
		return "", err
	}
	for _, d := range r.Assets {
		if done[d.ID] == "" {
			return "", fmt.Errorf("unused asset %s", d.ID)
		}
	}
	return root, nil
}

type Binding struct {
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

type Example struct {
	Input   int            `json:"input"`
	Seen    int            `json:"seen"`
	Want    int            `json:"want"`
	Verdict string         `json:"verdict"`
	Facts   map[string]int `json:"facts,omitempty"`
}

func (b Bubble) Dependencies() []string {
	out := make([]string, 0, len(b.Slots))
	for _, s := range b.Slots {
		out = append(out, s.Ref)
	}
	for _, h := range b.Bindings {
		if h.Probe != "" {
			out = append(out, h.Probe)
		}
		if strings.Contains(h.Check, "@") {
			out = append(out, h.Check)
		}
	}
	return out
}

func Keys[V any](m map[string]V) []string {
	ids := make([]string, 0, len(m))
	for key := range m {
		ids = append(ids, key)
	}
	sort.Strings(ids)
	return ids
}

func Decode(data []byte, dest any) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("invalid UTF-8 in JSON")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(dest); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("trailing JSON data")
	}
	// Canonical objects and evidence are the common case. Declarations
	// can also be hand-written, with any spacing or field order.
	if bytes.Equal(data, Encode(dest)) {
		return nil
	}
	return uniqueKeys(json.NewDecoder(bytes.NewReader(data)))
}

// encoding/json accepts repeated fields, including escaped spellings and
// case variants. A later empty list must never erase earlier requirements.
func uniqueKeys(d *json.Decoder) error {
	token, err := d.Token()
	if err != nil {
		return err
	}
	if token != json.Delim('{') && token != json.Delim('[') {
		return nil
	}
	seen := map[string]bool{}
	for d.More() {
		if token == json.Delim('{') {
			key, err := d.Token()
			if err != nil {
				return err
			}
			field := strings.ToUpper(strings.ToLower(key.(string)))
			if seen[field] {
				return fmt.Errorf("duplicate JSON key %q at byte %d", key, d.InputOffset())
			}
			seen[field] = true
		}
		if err := uniqueKeys(d); err != nil {
			return err
		}
	}
	_, err = d.Token()
	return err
}

// ValidID accepts [a-z][a-z0-9_]*. Identifiers in references are ASCII.
func ValidID(name string) bool {
	for i := 0; i < len(name); i++ {
		c := name[i]
		if 'a' <= c && c <= 'z' || i > 0 && (c == '_' || '0' <= c && c <= '9') {
			continue
		}
		return false
	}
	return name != ""
}
