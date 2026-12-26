package transfer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/repository/provenance"
	"example.org/bubbleengine/internal/repository/store"
)

const archiveKind = "be/private-archive"

// ArchiveReport contains the inventory and source-to-local mapping, never
// the private file contents. A restore makes no local test assertion.
type ArchiveReport struct {
	Root            string          `json:"root"`
	Projection      emit.Projection `json:"projection"`
	SHA256          string          `json:"sha256"`
	Bytes           int64           `json:"bytes"`
	Trust           string          `json:"trust"`
	Preview         bool            `json:"preview"`
	Restored        bool            `json:"restored"`
	Reverified      bool            `json:"reverified"`
	Host            emit.Target     `json:"host"`
	HostDifferences []string        `json:"hostDifferences,omitempty"`
	NewOwner        string          `json:"newOwner,omitempty"`
	Manifest        archiveManifest `json:"manifest"`
}

type chainStep struct {
	Op     string `json:"op"`
	After  string `json:"after,omitempty"`
	Root   string `json:"root"`
	SHA256 string `json:"sha256"`
}

type archiveManifest struct {
	origin
	Projection emit.Projection           `json:"projection,omitempty"`
	Managed    bool                      `json:"managed"`
	Published  map[string]string         `json:"published"`
	History    []chainStep               `json:"history"`
	Objects    []provenance.ObjectRecord `json:"objects"`
	Export     []provenance.FileRecord   `json:"export"`
	Files      []provenance.FileRecord   `json:"files"`
	Records    int                       `json:"records"`
	Metadata   []provenance.FileRecord   `json:"metadata"`
	Unfinished []string                  `json:"unfinished,omitempty"`
}

// Two unmarked v1 writers shared the same release string. A generated
// document selects the adjacent layout, never a handwritten name. This
// only chooses a renderer: the entire inventory must still match exactly.
func (m archiveManifest) layout() emit.Projection {
	if m.Projection != "" {
		return m.Projection
	}
	for _, f := range m.Export {
		if f.Class == "generated" && strings.HasSuffix(f.Path, "_doc.md") {
			return emit.AdjacentDocs
		}
	}
	return emit.NativeOnly
}

type archive struct {
	Manifest archiveManifest `json:"manifest"`
	State    store.State     `json:"state"`
	Objects  model.Catalog   `json:"objects"`
	workspaceFiles
}

type workspaceFiles struct {
	Files       map[string][]byte `json:"files"`
	Directories []string          `json:"directories"`
	Executable  []string          `json:"executable,omitempty"`
	Notes       map[string][]byte `json:"notes,omitempty"`
	Past        map[string][]byte `json:"past,omitempty"`
}

// Private chain digests include the complete local event. Only the public
// projection enters a delivery.
func checkLedger(s store.State, db model.Catalog) ([]chainStep, error) {
	if s.Pending != nil {
		return nil, fmt.Errorf("pending history; run be recover first")
	}
	if err := s.Ledger().Check(s.Root, db); err != nil {
		return nil, err
	}
	var steps []chainStep
	var hash, op string
	for _, event := range s.History {
		hash = model.Digest(model.Encode([]any{hash, event}))
		steps = append(steps, chainStep{event.Op, op, event.Root, hash})
		op = event.Op
	}
	return steps, nil
}

func (a *archive) inventory() (archiveManifest, error) {
	source := a.Manifest.origin
	m := archiveManifest{origin: source, Projection: a.Manifest.Projection, Published: a.State.Published, Managed: a.State.Team != nil}
	if err := source.check(); err != nil {
		return m, err
	}
	if a.State.Format != source.Format || len(a.State.History) == 0 || source.Source != a.State.History[0].Op {
		return m, fmt.Errorf("archive source or format mismatch")
	}
	var err error
	if m.Objects, err = provenance.ValidateCatalog(a.Objects); err != nil {
		return m, err
	}
	if m.History, err = checkLedger(a.State, a.Objects); err != nil {
		return m, err
	}
	if err = a.metadata(&m); err != nil {
		return m, err
	}
	v, err := a.Manifest.layout().RenderFor(a.Objects, a.State.Root, source.Platform)
	if err != nil {
		return m, fmt.Errorf("rebuild source export: %w", err)
	}
	m.Export = exportList(v)
	m.Files, err = a.workList(v)
	return m, err
}

func exportList(v emit.View) []provenance.FileRecord {
	var out []provenance.FileRecord
	for _, name := range model.Keys(v.Files) {
		f := v.Files[name]
		class := "source"
		if f.Generated {
			class = "generated"
		}
		out = append(out, provenance.DescribeFile(name, class, f.Data))
	}
	return out
}

func (a *archive) workList(v emit.View) ([]provenance.FileRecord, error) {
	if len(a.Files)+len(a.Directories)+len(a.Notes)+len(a.Past) > provenance.MaxEntries {
		return nil, fmt.Errorf("work inventory exceeds budget")
	}
	var records []provenance.FileRecord
	dirs := map[string]bool{}
	names := map[string]bool{}
	// Restored notes and past proofs share the same read budget as work
	// files. Account for them in their archived form, including provenance.
	var size int64
	for _, records := range []map[string][]byte{a.Notes, a.Past} {
		for _, raw := range records {
			size += int64(len(raw))
		}
	}
	if size > provenance.MaxContents {
		return nil, fmt.Errorf("work files and historical records exceed budget")
	}
	for _, name := range a.Directories {
		if err := provenance.PortablePath(name); err != nil {
			return nil, err
		}
		if _, ok := a.Files[name]; ok || dirs[name] {
			return nil, fmt.Errorf("duplicate directory %s", name)
		}
		if _, ok := v.Files[name]; ok {
			return nil, fmt.Errorf("directory conflicts with selected file %s", name)
		}
		dirs[name] = true
		records = append(records, provenance.FileRecord{Path: name, Class: "directory"})
	}
	for _, name := range a.Executable {
		if _, ok := a.Files[name]; !ok {
			return nil, fmt.Errorf("invalid executable file %s", name)
		}
	}
	if !slices.IsSorted(a.Executable) || len(slices.Compact(slices.Clone(a.Executable))) != len(a.Executable) {
		return nil, fmt.Errorf("invalid executable list")
	}
	for name := range v.Files {
		names[name] = true
	}
	for name, b := range a.Files {
		if err := provenance.FileCheck(name, b); err != nil {
			return nil, err
		}
		size += int64(len(b))
		if size > provenance.MaxContents {
			return nil, fmt.Errorf("work files and historical records exceed budget")
		}
		names[name] = true
	}
	all := model.Keys(names)
	// Every actual parent is present. Validate empty directories in the same
	// portable namespace by representing them as leaves, never OS-specific paths.
	empty := maps.Clone(dirs)
	for _, dir := range a.Directories {
		parent := path.Dir(dir)
		if parent != "." && !dirs[parent] {
			return nil, fmt.Errorf("missing parent of directory %s", dir)
		}
		delete(empty, parent)
	}
	for _, name := range all {
		parent := path.Dir(name)
		data, present := a.Files[name]
		if present && parent != "." && !dirs[parent] {
			return nil, fmt.Errorf("missing parent of %s", name)
		}
		for p := parent; p != "."; p = path.Dir(p) {
			delete(empty, p)
		}
		pinned, ok := v.Files[name]
		switch {
		case !present:
			records = append(records, provenance.FileRecord{Path: name, Class: "missing"})
		case !ok:
			records = append(records, provenance.DescribeFile(name, "untracked", data))
		case bytes.Equal(data, pinned.Data):
			records = append(records, provenance.DescribeFile(name, "selected", data))
		case pinned.Generated:
			records = append(records, provenance.DescribeFile(name, "generated-drift", data))
		default:
			records = append(records, provenance.DescribeFile(name, "draft", data))
		}
	}
	if err := model.CheckPaths(append(all, model.Keys(empty)...)); err != nil {
		return nil, err
	}
	return records, nil
}

func (a *archive) metadata(m *archiveManifest) error {
	if team := a.State.Team; team != nil {
		if !model.ValidID(team.Owner) {
			return fmt.Errorf("invalid prior team")
		}
		for _, grant := range team.Members {
			if grant.Digest != "" {
				return fmt.Errorf("archive contains live identity information")
			}
		}
	}
	pending := map[string]string{}
	for _, e := range a.State.History {
		switch e.Action {
		case "draft", "stage", "review", "apply":
			data, ok := a.Notes[e.Item]
			if !ok {
				return fmt.Errorf("missing %s note %s", e.Action, e.Item)
			}
			switch e.Action {
			case "draft":
				if e.Assignment == nil {
					return fmt.Errorf("missing draft assignment %s", e.Op)
				}
				pending[e.Item] = "draft"
			case "stage":
				var submission store.Submission
				if err := model.Decode(data, &submission); err != nil {
					return fmt.Errorf("invalid staged note %s: %w", e.Item, err)
				}
				if submission.Proposal == nil && (submission.Draft == "" || a.Notes[submission.Draft] == nil) {
					return fmt.Errorf("missing draft for submission %s", e.Op)
				}
				delete(pending, submission.Draft)
				pending[e.Item] = "stage"
			case "review", "apply":
				if e.Details == nil || a.Notes[e.Details.Report] == nil {
					return fmt.Errorf("missing verification report for %s", e.Op)
				}
				if e.Action == "apply" {
					delete(pending, e.Item)
				}
			}
		}
	}
	for _, id := range model.Keys(pending) {
		m.Unfinished = append(m.Unfinished, pending[id]+" "+id)
	}
	for _, set := range []struct {
		name    string
		records map[string][]byte
	}{{"notes", a.Notes}, {"past", a.Past}} {
		for _, id := range model.Keys(set.records) {
			b := set.records[id]
			if id != model.Digest(b) || !json.Valid(b) || len(b) > provenance.MaxFile {
				return fmt.Errorf("bad historical record %s", id)
			}
			if err := provenance.FileCheck(id, b); err != nil {
				return err
			}
			m.Metadata = append(m.Metadata, provenance.DescribeFile(set.name+"/"+id+".json", "historical", b))
		}
	}
	m.Records = len(m.Metadata)
	return nil
}

func (r source) collectFiles(source origin) (workspaceFiles, error) {
	return r.gather(source, true)
}

func (r source) gather(source origin, includeMetadata bool) (workspaceFiles, error) {
	files := workspaceFiles{Files: map[string][]byte{}, Notes: map[string][]byte{}, Past: map[string][]byte{}}
	var total int64
	count := 0
	read := func(filename string) ([]byte, error) {
		data, err := boundedFile(filename, min(provenance.MaxFile, provenance.MaxContents-total))
		total += int64(len(data))
		return data, err
	}
	err := filepath.WalkDir(r.Dir, func(file string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if file == r.Dir {
			if !d.IsDir() {
				return fmt.Errorf("expected a project directory")
			}
			return nil
		}
		rel, err := filepath.Rel(r.Dir, file)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if name == ".bubble" && d.IsDir() {
			return filepath.SkipDir
		}
		if err = provenance.PortablePath(name); err != nil {
			return err
		}
		count++
		if count > provenance.MaxEntries {
			return fmt.Errorf("too many workspace files")
		}
		if d.IsDir() {
			files.Directories = append(files.Directories, name)
			return nil
		}
		data, err := read(file)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode().Perm()&0111 != 0 {
			files.Executable = append(files.Executable, name)
		}
		files.Files[name] = data
		return nil
	})
	if err != nil {
		return files, err
	}
	slices.Sort(files.Executable)
	if !includeMetadata {
		return files, nil
	}
	entries, err := os.ReadDir(r.meta(""))
	if err != nil {
		return files, err
	}
	for _, d := range entries {
		name := d.Name()
		switch name {
		case "objects", "state.json", "writer":
			continue
		case "notes", "past":
			if !d.IsDir() {
				return files, fmt.Errorf("invalid metadata directory %s", name)
			}
			list, err := os.ReadDir(r.meta(name))
			if err != nil {
				return files, err
			}
			for _, item := range list {
				if strings.HasPrefix(item.Name(), ".be-write-") && item.Type().IsRegular() {
					continue
				}
				count++
				if count > provenance.MaxEntries {
					return files, fmt.Errorf("too many private records")
				}
				id := strings.TrimSuffix(item.Name(), ".json")
				if !provenance.ValidHex(id, 64) || item.Name() != id+".json" {
					return files, fmt.Errorf("unknown private record %s", item.Name())
				}
				data, err := read(r.meta(name + "/" + item.Name()))
				if err != nil {
					return files, err
				}
				if name == "notes" {
					files.Notes[id] = data
				} else {
					files.Past[id] = data
				}
			}
		case "evidence.json":
			raw, err := read(r.meta(name))
			if err != nil {
				return files, err
			}
			book, err := store.HistoricalEvidence(raw)
			if err != nil {
				return files, err
			}
			// Preserve source provenance separately. Never reinstall cache hits.
			record := model.Encode(struct {
				Origin   origin          `json:"origin"`
				Head     string          `json:"head"`
				Evidence json.RawMessage `json:"evidence"`
			}{source, r.State.History[len(r.State.History)-1].Op, book})
			files.Past[model.Digest(record)] = record
		default:
			if strings.HasPrefix(name, ".be-write-") && d.Type().IsRegular() {
				continue
			}
			return files, fmt.Errorf("unknown or incomplete project metadata %q; inspect the original and run be recover if pending", name)
		}
	}
	return files, nil
}
