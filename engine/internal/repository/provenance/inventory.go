package provenance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"example.org/bubbleengine/internal/selection/model"
)

// Bound the work of validating a v1 inventory before expanding a graph.
const (
	maxExpandedBytes = 128 << 20
	MaxFile          = 16 << 20
	MaxObject        = 32 << 20
	MaxContents      = 80 << 20
	MaxEntries       = 50000
	MaxDepth         = 64
)

func ValidHex(s string, n int) bool {
	// Wire IDs contain complete bytes written as lowercase hex. No caller
	// needs a decoded copy to decide whether the spelling is valid.
	return len(s) == n && n%2 == 0 && strings.TrimLeft(s, "0123456789abcdef") == ""
}
func FullReference(ref string) bool {
	id, sum, ok := strings.Cut(ref, "@")
	return ok && len(id) <= 240 && model.ValidID(id) && ValidHex(sum, 64)
}

type FileRecord struct {
	Path   string `json:"path"`
	Class  string `json:"class,omitempty"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256,omitempty"`
}

func DescribeFile(name, class string, data []byte) FileRecord {
	return FileRecord{Path: name, Class: class, Bytes: int64(len(data)), SHA256: model.Digest(data)}
}

type ObjectRecord struct {
	Ref          string       `json:"ref"`
	Bytes        int64        `json:"bytes"`
	Dependencies []string     `json:"dependencies"`
	Files        []FileRecord `json:"files"`
}

func PortablePath(name string) error {
	if !model.SafeName(name) || len(name) > 1024 || strings.Count(name, "/") >= MaxDepth {
		return fmt.Errorf("unsafe or overlong portable path %q", name)
	}
	for _, segment := range strings.Split(name, "/") {
		if len(segment) > 240 {
			return fmt.Errorf("path segment too long in %q", name)
		}
	}
	return nil
}
func FileCheck(name string, b []byte) error {
	if err := PortablePath(name); err != nil {
		return err
	}
	if len(b) > MaxFile {
		return fmt.Errorf("file %s exceeds %d bytes", name, MaxFile)
	}
	// BE profiles belong outside the repository. They are never work inputs.
	if content := bytes.TrimSpace(b); len(content) > 0 && content[0] == '{' {
		var id struct{ Name, Token string }
		if json.Unmarshal(b, &id) == nil && id.Name != "" && id.Token != "" {
			return fmt.Errorf("move identity profile %s outside the project", name)
		}
	}
	return nil
}

func DescribeObject(ref string, b model.Bubble) (ObjectRecord, error) {
	info := ObjectRecord{Ref: ref, Dependencies: b.Dependencies()}
	if !FullReference(ref) || !model.ValidID(b.ID) || len(b.Files) > MaxEntries || len(info.Dependencies) > MaxEntries {
		return info, fmt.Errorf("invalid or oversized object %s", ref)
	}
	raw := model.Encode(b)
	if len(raw) > MaxObject || b.ID+"@"+model.Digest(raw) != ref {
		return info, fmt.Errorf("corrupt or oversized object %s", ref)
	}
	info.Bytes = int64(len(raw))
	paths := model.Keys(b.Files)
	for _, name := range paths {
		data := b.Files[name]
		if err := FileCheck(name, data); err != nil {
			return info, fmt.Errorf("%s: %w", ref, err)
		}
		info.Files = append(info.Files, DescribeFile(name, "", data))
	}
	if err := model.CheckPaths(paths); err != nil {
		return info, err
	}
	for _, s := range b.Slots {
		if !model.ValidID(s.ID) || s.ID == "self" || len(s.ID) > 240 {
			return info, fmt.Errorf("invalid slot in %s", ref)
		}
		if s.Dir != "" && s.Dir != "." {
			if err := PortablePath(s.Dir); err != nil {
				return info, err
			}
		}
	}
	return info, nil
}

// Duplicate containment paths can expand a small DAG exponentially. Bound
// the expanded work before invoking the ordinary static renderer.
type weight struct {
	nodes, depth int
	bytes        int64
}

func ValidateCatalog(db model.Catalog) ([]ObjectRecord, error) {
	if len(db) > MaxEntries {
		return nil, fmt.Errorf("too many objects")
	}
	var records []ObjectRecord
	var total int64
	var count int
	sizes := map[string]int64{}
	for _, ref := range model.Keys(db) {
		o, err := DescribeObject(ref, db[ref])
		if err != nil {
			return nil, err
		}
		total += o.Bytes
		count += len(o.Files) + len(o.Dependencies)
		if total > MaxContents || count > MaxEntries {
			return nil, fmt.Errorf("object inventory exceeds budget")
		}
		sizes[ref] = o.Bytes
		records = append(records, o)
	}
	weights := map[string]weight{}
	visiting := map[string]bool{}
	var measure func(string, int) (weight, error)
	measure = func(ref string, depth int) (weight, error) {
		if w, ok := weights[ref]; ok {
			return w, nil
		}
		b, ok := db[ref]
		if !ok {
			return weight{}, fmt.Errorf("missing dependency %s", ref)
		}
		if depth > MaxDepth || visiting[ref] {
			return weight{}, fmt.Errorf("dependency cycle or depth limit at %s", ref)
		}
		visiting[ref] = true
		w := weight{1, 1, sizes[ref]}
		for _, child := range b.Dependencies() {
			c, err := measure(child, depth+1)
			if err != nil {
				return w, err
			}
			w.nodes += c.nodes
			w.depth = max(w.depth, c.depth+1)
			w.bytes += c.bytes
			if w.nodes > MaxEntries || w.depth > MaxDepth || w.bytes > maxExpandedBytes {
				return w, fmt.Errorf("expanded closure exceeds budget for %s", ref)
			}
		}
		delete(visiting, ref)
		weights[ref] = w
		return w, nil
	}
	for _, o := range records {
		if _, err := measure(o.Ref, 1); err != nil {
			return nil, err
		}
	}
	return records, nil
}
