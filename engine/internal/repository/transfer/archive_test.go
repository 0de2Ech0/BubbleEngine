package transfer

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/repository/provenance"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/tree"
)

func metadata(r *store.Repo, name string) string {
	return filepath.Join(r.Dir, ".bubble", name)
}

func proofRepo(t *testing.T) *store.Repo {
	t.Helper()
	return fixtureRepo(t, "")
}

func fixtureRepo(t *testing.T, phase string) *store.Repo {
	t.Helper()
	db, root := fixture.NativeMinimal()
	v, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	r := store.NewRepo(t.TempDir())
	r.DB = db
	// Start ordinary transfers from a populated checkout. Commit still
	// creates a distinct history and verifies each file. Interruption
	// tests need the original empty destination until recovery.
	if phase == "" {
		if err := tree.WriteTree(r.Dir, v); err != nil {
			t.Fatal(err)
		}
	}
	var want error
	if phase != "" {
		want = errors.New("stop initializing")
		r.Observe = func(step string) error {
			if step == phase {
				return want
			}
			return nil
		}
	}
	if err := r.Commit("init", root, root, emit.View{}, v); !errors.Is(err, want) {
		t.Fatalf("init with interruption %q: %v", phase, err)
	}
	return r
}

func transferWrite(t *testing.T, file string, b []byte) {
	t.Helper()
	if err := os.WriteFile(file, b, 0600); err != nil {
		t.Fatal(err)
	}
}
func transferRead(t *testing.T, file string) []byte {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func publishUnused(t *testing.T, r *store.Repo, slot, doc string) string {
	t.Helper()
	v, err := emit.Render(r.DB, r.State.Root)
	if err != nil {
		t.Fatal(err)
	}
	b := v.Root.Children[slot].Bubble
	b.Doc = doc
	ref := r.DB.Put(b)
	if err = r.Commit("publish", r.State.Root, ref, v, v); err != nil {
		t.Fatal(err)
	}
	return ref
}
func TestPrivateArchiveRoundTrip(t *testing.T) {
	r := proofRepo(t)
	unused := publishUnused(t, r, "north", "published but not selected")
	root := r.State.Root
	tmp := t.TempDir()
	backup := filepath.Join(tmp, "private.json")
	folder := filepath.Join(tmp, "新 目录")
	draft := []byte("package shipping\r\n// 临时草稿\r\n")
	extra := []byte{0, 1, 255}
	transferWrite(t, filepath.Join(r.Dir, "north/fee.go"), draft)
	transferWrite(t, filepath.Join(r.Dir, "未跟踪.bin"), extra)
	if err := os.MkdirAll(filepath.Join(r.Dir, "空/子目录"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r.Dir, "rate/rate.go")); err != nil {
		t.Fatal(err)
	}
	r.Proofs = map[string][]byte{"test": []byte("source only")}
	if err := r.Complete(); err != nil {
		t.Fatal(err)
	}
	state := transferRead(t, metadata(r, "state.json"))
	preview, err := Backup(r, "", "test")
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Preview || preview.Root != root || len(preview.Manifest.Objects) != len(r.State.Published) {
		t.Fatalf("incorrect preview: %+v", preview)
	}
	report, err := Backup(r, backup, "test")
	if err != nil {
		t.Fatal(err)
	}
	if report.Preview || report.SHA256 != preview.SHA256 || report.Bytes != int64(len(transferRead(t, backup))) {
		t.Fatal("wrong size, digest or write status")
	}
	kinds := map[string]string{}
	for _, f := range report.Manifest.Files {
		kinds[f.Path] = f.Class
	}
	if kinds["north/fee.go"] != "draft" || kinds["未跟踪.bin"] != "untracked" || kinds["rate/rate.go"] != "missing" || kinds["go.mod"] != "selected" || kinds["空/子目录"] != "directory" {
		t.Fatal(kinds)
	}
	inspected, err := InspectArchive(backup, "")
	if err != nil || inspected.Trust != "unpinned" || inspected.SHA256 != report.SHA256 {
		t.Fatal(err, inspected.Trust)
	}
	for _, sha := range []string{"", strings.Repeat("0", 64)} {
		if _, err = Restore(backup, folder, sha, "", ""); err == nil {
			t.Fatal("restore without trusted digest")
		}
		if _, err = os.Lstat(folder); !os.IsNotExist(err) {
			t.Fatal("created directory before verification")
		}
	}
	restored, err := Restore(backup, folder, report.SHA256, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !restored.Restored || restored.Trust != "pinned" || restored.Root != root || restored.Manifest.Source != r.State.History[0].Op || restored.Reverified {
		t.Fatal("incorrect restoration status")
	}
	next, err := store.OpenRepo(folder)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(model.Encode(next.State), model.Encode(r.State)) || !bytes.Equal(state, transferRead(t, metadata(r, "state.json"))) {
		t.Fatal("changed history, selection or index")
	}
	if _, err = next.Load(unused); err != nil {
		t.Fatal(err)
	}
	if held, err := next.PeekEvidence(); err != nil || len(held) != 0 {
		t.Fatal("carried over verification authority")
	}
	if !bytes.Equal(transferRead(t, filepath.Join(folder, "north/fee.go")), draft) || !bytes.Equal(transferRead(t, filepath.Join(folder, "未跟踪.bin")), extra) {
		t.Fatal("file bytes lost")
	}
	if _, err = os.Stat(filepath.Join(folder, "rate/rate.go")); !os.IsNotExist(err) {
		t.Fatal("filled in a deleted file")
	}
	if d, err := os.Stat(filepath.Join(folder, "空/子目录")); err != nil || !d.IsDir() {
		t.Fatal("empty directory lost")
	}
	if _, err = Restore(backup, folder, report.SHA256, "", ""); err == nil {
		t.Fatal("overwrote project")
	}
	if _, err = Backup(r, backup, "test"); err == nil {
		t.Fatal("overwrote archive")
	}
	if _, err = Backup(next, filepath.Join(next.Dir, "inside.json"), "test"); err == nil {
		t.Fatal("backup inside project")
	}
	again, err := Backup(next, "", "test")
	if err != nil || again.Manifest.Records == 0 {
		t.Fatal("lost historical evidence", err)
	}
}

func TestArchiveBudgetsIncludeHistoricalRecords(t *testing.T) {
	// Reuse the same backing storage to exercise the aggregate ceiling.
	block := bytes.Repeat([]byte("x"), provenance.MaxFile)
	var a archive
	a.Files = map[string][]byte{}
	for i := 0; i < provenance.MaxContents/provenance.MaxFile; i++ {
		a.Files[string(rune('a'+i))] = block
	}
	if _, err := a.workList(emit.View{}); err != nil {
		t.Fatal("limit should be inclusive", err)
	}
	history := []byte("{}")
	a.Past = map[string][]byte{model.Digest(history): history}
	if _, err := a.workList(emit.View{}); err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatal("archive passed preflight but restored evidence exceeds the combined budget", err)
	}
	a.Past, a.Notes = nil, a.Past
	if _, err := a.workList(emit.View{}); err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatal("historical notes omitted from aggregate size", err)
	}
}

func TestArchiveWithoutPositionDocs(t *testing.T) {
	r := proofRepo(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "archive")
	if _, err := Backup(r, file, "test"); err != nil {
		t.Fatal(err)
	}
	var a archive
	if err := unpack(transferRead(t, file), archiveKind, &a); err != nil {
		t.Fatal(err)
	}
	if a.Manifest.Projection != emit.Current {
		t.Fatal("new archive has no export projection")
	}
	a.Manifest.Projection = ""
	early := pack(archiveKind, a)
	transferWrite(t, file, early)
	if report, err := InspectArchive(file, model.Digest(early)); err != nil || report.Projection != emit.AdjacentDocs {
		t.Fatal("unmarked archive with adjacent docs", report.Projection, err)
	}
	// Reconstruct the pre-document exporter independently of the reader.
	for _, item := range a.Manifest.Export {
		if item.Class == "generated" && strings.HasSuffix(item.Path, "_doc.md") {
			delete(a.Files, item.Path)
		}
	}
	for _, list := range []*[]provenance.FileRecord{&a.Manifest.Export, &a.Manifest.Files} {
		var kept []provenance.FileRecord
		for _, entry := range *list {
			if !strings.HasSuffix(entry.Path, "_doc.md") {
				kept = append(kept, entry)
			}
		}
		*list = kept
	}
	old := pack(archiveKind, a)
	transferWrite(t, file, old)
	dst := filepath.Join(dir, "restored")
	if report, err := Restore(file, dst, model.Digest(old), "", ""); err != nil || report.Projection != emit.NativeOnly {
		t.Fatal(report.Projection, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "shop_doc.md")); !os.IsNotExist(err) {
		t.Fatal("restore added a file absent from the archive", err)
	}
	a.Manifest.Export = a.Manifest.Export[1:]
	bad := pack(archiveKind, a)
	transferWrite(t, file, bad)
	if _, err := InspectArchive(file, model.Digest(bad)); err == nil || !strings.Contains(err.Error(), "manifest") {
		t.Fatal("accepted incomplete old export", err)
	}
}

func TestArchiveRefusesBusyPendingCorruptionAndChanges(t *testing.T) {
	r := proofRepo(t)
	stop, err := store.LockWriter(metadata(r, "writer"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = Backup(r, "", "test")
	stop()
	if err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatal(err)
	}
	pending := fixtureRepo(t, "visible")
	if _, err = Backup(pending, "", "test"); err == nil || !strings.Contains(err.Error(), "recover") {
		t.Fatal(err)
	}
	if err = r.Reserve(func(map[string][]byte) []string { return []string{"x"} }); err != nil {
		t.Fatal(err)
	}
	if _, err = Backup(r, "", "test"); err == nil || !strings.Contains(err.Error(), "verification") {
		t.Fatal(err)
	}
	r = proofRepo(t)
	unused := publishUnused(t, r, "north", "later")
	r.Observe = func(stage string) error {
		if stage == "archive-scan" {
			transferWrite(t, filepath.Join(r.Dir, "untracked"), []byte("changed"))
		}
		return nil
	}
	if _, err = Backup(r, "", "test"); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal("accepted changing files", err)
	}
	r.Observe = nil
	p := metadata(r, "objects/"+strings.Split(unused, "@")[1]+".json")
	transferWrite(t, p, []byte("damaged"))
	if _, err = Backup(r, "", "test"); err == nil || !strings.Contains(err.Error(), unused) {
		t.Fatal("unchecked historical object", err)
	}
}

func TestArchiveRejectsInconsistentManifestEvenWithNewChecksum(t *testing.T) {
	r := proofRepo(t)
	unused := publishUnused(t, r, "north", "later")
	d := t.TempDir()
	path := filepath.Join(d, "original")
	if _, err := Backup(r, path, "test"); err != nil {
		t.Fatal(err)
	}
	raw := transferRead(t, path)
	for _, tc := range []struct {
		name, want string
		edit       func(*archive)
	}{
		{"unselected object missing", "invalid publication history", func(a *archive) { delete(a.Objects, unused) }},
		{"wrong publication", "incorrect publication index", func(a *archive) { a.State.Published[unused] = a.State.History[0].Op }},
		{"broken predecessor", "broken source history", func(a *archive) { a.State.History[1].Previous = unused }},
		{"duplicated operation", "operation ID conflict", func(a *archive) { a.State.History[1].Op = a.State.History[0].Op }},
		{"path escape", "unsafe or overlong portable path", func(a *archive) { a.Files["../out"] = []byte("bad") }},
		{"missing parent", "missing parent of NORTH/fee.go", func(a *archive) { a.Files["NORTH/fee.go"] = nil }},
		{"case collision", "ambiguous paths", func(a *archive) { a.Files["GO.MOD"] = nil }},
		{"directory ambiguity", `"North" conflicts with file or directory "north"`, func(a *archive) { a.Directories = append(a.Directories, "North") }},
		{"reserved name", "unsafe or overlong portable path", func(a *archive) { a.Files["CON.txt"] = nil }},
		{"file versus parent", "duplicate directory", func(a *archive) { a.Files["north"] = nil }},
		{"metadata", "unsafe or overlong portable path", func(a *archive) { a.Files[".bubble/state.json"] = nil }},
		{"format mismatch", "archive source or format mismatch", func(a *archive) { a.State.Format = 1000 }},
		{"future repository format", "unsupported repository format 1000", func(a *archive) { a.State.Format, a.Manifest.Format = 1000, 1000 }},
		{"malformed claim", "archive manifest does not match data", func(a *archive) { a.Manifest.Files[0].SHA256 = "bad" }},
		{"unsupported export", "rebuild source export: unsupported export projection", func(a *archive) { a.Manifest.Projection = "go-future" }},
		{"false legacy export", "archive manifest does not match data", func(a *archive) { a.Manifest.Projection = emit.NativeOnly }},
		{"incomplete unmarked export", "archive manifest does not match data", func(a *archive) {
			a.Manifest.Projection = ""
			for i, f := range a.Manifest.Export {
				if f.Class == "generated" && strings.HasSuffix(f.Path, "_doc.md") {
					a.Manifest.Export = slices.Delete(a.Manifest.Export, i, i+1)
					return
				}
			}
		}},
		{"lost selected bytes", "archive manifest does not match data", func(a *archive) { delete(a.Files, "go.mod") }},
		{"path budget", "unsafe or overlong portable path", func(a *archive) { a.Files[strings.Repeat("x", 2000)] = nil }},
		{"segment budget", "path segment too long", func(a *archive) { a.Files[strings.Repeat("x", 241)] = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var a archive
			if err := unpack(raw, archiveKind, &a); err != nil {
				t.Fatal(err)
			}
			tc.edit(&a)
			data := pack(archiveKind, a)
			path := filepath.Join(t.TempDir(), "bad")
			transferWrite(t, path, data)
			target := filepath.Join(t.TempDir(), "work")
			pin := model.Digest(data)
			if _, err := InspectArchive(path, pin); err == nil || !strings.HasPrefix(err.Error(), tc.want) {
				t.Errorf("preview: got %v, want %q", err, tc.want)
			}
			if _, err := Restore(path, target, pin, "", ""); err == nil || !strings.HasPrefix(err.Error(), tc.want) {
				t.Errorf("restore: got %v, want %q", err, tc.want)
			}
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatal("materialized rejected data")
			}
		})
	}
	for _, tc := range []struct {
		name, want string
		data       []byte
	}{
		{"truncated", "invalid " + archiveKind + " container", raw[:len(raw)/2]},
		{"trailing data", "invalid " + archiveKind + " container", append(slices.Clone(raw), 'x')},
		{"checksum", archiveKind + " checksum mismatch", bytes.Replace(raw, []byte("go.mod"), []byte("go.txt"), 1)},
		{"future container", "unsupported " + archiveKind + " version 8", bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":8`), 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := filepath.Join(t.TempDir(), "damaged")
			transferWrite(t, bad, tc.data)
			if _, err := InspectArchive(bad, ""); err == nil || !strings.HasPrefix(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestArchiveSeparatesManagedAuthority(t *testing.T) {
	r := proofRepo(t)
	d := t.TempDir()
	key := filepath.Join(d, "original.json")
	digest, err := r.Issue("alice", key)
	if err != nil {
		t.Fatal(err)
	}
	r.State.Team = &policy.Team{Owner: "alice", Members: map[string]policy.Grant{"alice": {Digest: digest, Task: "manage", Scope: ".", Revision: "old", Review: true}}}
	if err := r.Identify(key); err != nil {
		t.Fatal(err)
	}
	v, err := emit.Render(r.DB, r.State.Root)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Apply(store.Event{Action: "manage", Ref: r.State.Root, Root: r.State.Root, Item: "alice"}, v, v); err != nil {
		t.Fatal(err)
	}
	r, err = store.OpenRepo(r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Backup(r, "", "test"); err == nil {
		t.Fatal("no owner")
	}
	if err = r.Identify(key); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(r.Dir, "copy")
	transferWrite(t, stray, transferRead(t, key))
	if _, err = Backup(r, "", "test"); err == nil {
		t.Fatal("included bearer profile")
	}
	if err = os.Remove(stray); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(d, "managed")
	src, err := Backup(r, path, "test")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(transferRead(t, path), []byte(digest)) {
		t.Fatal("active authority leaked")
	}
	folder := filepath.Join(d, "copy")
	if _, err = Restore(path, folder, src.SHA256, "", ""); err == nil {
		t.Fatal("silently dropped managed mode")
	}
	if _, err = Restore(path, folder, src.SHA256, "alice", key); err == nil {
		t.Fatal("overwrote profile")
	}
	if _, err = os.Lstat(folder); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("left partial restore")
	}
	newKey := filepath.Join(d, "new.json")
	if _, err = Restore(path, folder, src.SHA256, "alice", newKey); err != nil {
		t.Fatal(err)
	}
	fresh, err := store.OpenRepo(folder)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.State.Team == nil || len(fresh.State.Team.Members) != 1 || fresh.State.Team.Members["alice"].Revision == "old" || fresh.Identify(key) == nil || fresh.Identify(newKey) != nil {
		t.Fatal("inherited authority")
	}
}
