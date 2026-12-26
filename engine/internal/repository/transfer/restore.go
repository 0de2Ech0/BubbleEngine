package transfer

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/repository/provenance"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/tree"
)

// Backup takes one writer reservation, then repeats the editable inputs.
// An external editor does not participate in the writer protocol; stop it
// first. A detected difference aborts before creating the private file.
func Backup(repo *store.Repo, file, version string) (ArchiveReport, error) {
	var report ArchiveReport
	err := repo.ReadConsistent(func(view store.Reading) error {
		r := source{view}
		src := identify(r.State, version)
		work, err := r.collectFiles(src)
		if err != nil {
			return err
		}
		db, err := r.readCatalog(model.Keys(r.State.Published))
		if err != nil {
			return err
		}
		a := archive{State: r.State, Objects: db, workspaceFiles: work,
			Manifest: archiveManifest{origin: src, Projection: emit.Current}}
		if t := a.State.Team; t != nil {
			old := *t
			old.Members = maps.Clone(t.Members)
			for member, g := range old.Members {
				g.Digest = ""
				old.Members[member] = g
			}
			a.State.Team = &old
		}
		if a.Manifest, err = a.inventory(); err != nil {
			return err
		}
		data := pack(archiveKind, a)
		if len(data) > maxPacket {
			return fmt.Errorf("archive exceeds %d bytes", maxPacket)
		}
		if repo.Observe != nil {
			if err = repo.Observe("archive-scan"); err != nil {
				return err
			}
		}
		again, err := r.collectFiles(src)
		if err != nil {
			return err
		}
		if !bytes.Equal(model.Encode(work), model.Encode(again)) {
			return fmt.Errorf("workspace changed during backup, stop writers and retry")
		}
		if err = r.Check(db); err != nil {
			return err
		}
		if file != "" {
			if err = r.writePacket(file, data); err != nil {
				return err
			}
		}
		report = ArchiveReport{Root: a.State.Root, Projection: a.Manifest.layout(), Manifest: a.Manifest, Bytes: int64(len(data)), SHA256: model.Digest(data), Trust: "local", Host: emit.Host, Preview: file == ""}
		return nil
	})
	return report, err
}

func inspectArchive(file, pin string) (archive, ArchiveReport, error) {
	var a archive
	var report ArchiveReport
	data, err := readPacket(file, archiveKind, pin, &a)
	if err != nil {
		return a, report, err
	}
	actual, err := a.inventory()
	if err != nil {
		return a, report, err
	}
	if !bytes.Equal(model.Encode(actual), model.Encode(a.Manifest)) {
		return a, report, fmt.Errorf("archive manifest does not match data")
	}
	report = ArchiveReport{Root: a.State.Root, Projection: actual.layout(), Manifest: actual, Bytes: int64(len(data)), SHA256: model.Digest(data), Trust: "unpinned", Host: emit.Host, Preview: true}
	if pin != "" {
		report.Trust = "pinned"
	}
	if actual.Platform != emit.Host {
		view, err := report.Projection.RenderFor(a.Objects, a.State.Root, emit.Host)
		if err != nil {
			return a, report, fmt.Errorf("local export: %w", err)
		}
		prior := make(map[string]bool, len(actual.Export))
		for _, f := range actual.Export {
			prior[f.Path] = true
			if tree.Fingerprint(view, f.Path) != f.SHA256 {
				report.HostDifferences = append(report.HostDifferences, f.Path)
			}
		}
		for _, name := range model.Keys(view.Files) {
			if !prior[name] {
				report.HostDifferences = append(report.HostDifferences, name)
			}
		}
	}
	return a, report, nil
}
func InspectArchive(file, pin string) (ArchiveReport, error) {
	_, report, err := inspectArchive(file, pin)
	return report, err
}

// An empty, explicitly named directory can be used as a destination.
// No existing tree is merged with the archive or removed recursively.
func restoreDestination(dir string) (string, os.FileInfo, error) {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return "", nil, err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(absolute))
	if err != nil {
		return "", nil, err
	}
	if err = outsideMetadata(parent); err != nil {
		return "", nil, err
	}
	if !model.SafeName(filepath.Base(absolute)) {
		return "", nil, fmt.Errorf("unsafe destination")
	}
	target := filepath.Join(parent, filepath.Base(absolute))
	info, err := os.Lstat(target)
	if os.IsNotExist(err) {
		return target, nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	if !info.IsDir() {
		return "", nil, fmt.Errorf("restore requires a new or empty directory, no links")
	}
	contents, err := os.ReadDir(target)
	if err != nil || len(contents) != 0 {
		return "", nil, fmt.Errorf("restore requires a new or empty directory")
	}
	return target, info, nil
}

func installArchive(temp, target string, original os.FileInfo) error {
	_, current, err := restoreDestination(target)
	if err != nil {
		return err
	}
	if (current == nil) != (original == nil) || current != nil && !os.SameFile(current, original) {
		return fmt.Errorf("restore destination changed")
	}
	if original != nil {
		// A non-empty directory cannot be removed by this operation.
		if err = os.Remove(target); err != nil {
			return err
		}
	}
	if err = os.Rename(temp, target); err != nil && original != nil {
		if fix := os.Mkdir(target, original.Mode().Perm()); fix != nil {
			return fmt.Errorf("rename: %w; could not recreate empty directory: %v", err, fix)
		}
	}
	return err
}

// Restore materializes only after the envelope, history, all objects and the
// source export have been verified. It never invokes Go or a project process.
func Restore(file, dir, pin, owner, profile string) (ArchiveReport, error) {
	var empty ArchiveReport
	if !provenance.ValidHex(pin, 64) {
		return empty, fmt.Errorf("restore requires a separately trusted SHA-256 digest")
	}
	a, report, err := inspectArchive(file, pin)
	if err != nil {
		return empty, err
	}
	if a.Manifest.Managed {
		if !model.ValidID(owner) || profile == "" {
			return report, fmt.Errorf("managed archive requires --owner NAME NEW_PROFILE; old grants will be inactive")
		}
	} else if owner != "" || profile != "" {
		return report, fmt.Errorf("--owner applies to a managed archive")
	}
	target, original, err := restoreDestination(dir)
	if err != nil {
		return report, err
	}
	temp, err := os.MkdirTemp(filepath.Dir(target), ".be-restore-")
	if err != nil {
		return report, err
	}
	defer os.RemoveAll(temp)
	r := store.NewRepo(temp)
	if err = a.materialize(temp); err != nil {
		return report, err
	}
	var issued string
	if a.Manifest.Managed {
		path, err := filepath.Abs(profile)
		if err != nil {
			return report, err
		}
		parent, err := filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil {
			return report, err
		}
		if err = outsideMetadata(parent); err != nil {
			return report, err
		}
		profile = filepath.Join(parent, filepath.Base(path))
		if rel, e := filepath.Rel(target, profile); e == nil && filepath.IsLocal(rel) {
			return report, fmt.Errorf("profile must stay outside restore destination")
		}
		issued, err = r.Issue(owner, profile)
		if err != nil {
			return report, err
		}
		defer func() {
			if !report.Restored {
				// Only the new profile issued by this attempt may be discarded.
				if data, e := boundedFile(profile, 4096); e == nil && model.Digest(data) == issued {
					_ = os.Remove(profile)
				}
			}
		}()
		grant := policy.Grant{Scope: ".", Task: "manage", Revision: model.Digest(model.Encode([]string{"restore", pin, issued})), Review: true, Digest: issued}
		a.State.Team = &policy.Team{Owner: owner, Members: map[string]policy.Grant{owner: grant}}
		report.NewOwner = owner
	}
	if err = r.InitCopy(a.State, a.Objects); err != nil {
		return report, err
	}
	if err = a.copyRecords(temp); err != nil {
		return report, err
	}
	if err = a.readBack(temp, profile); err != nil {
		return report, err
	}
	if err = installArchive(temp, target, original); err != nil {
		return report, err
	}
	report.Restored, report.Preview = true, false
	return report, nil
}

func (a *archive) materialize(dir string) error {
	for _, name := range a.Directories {
		if err := tree.EnsureDir(filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			return err
		}
	}
	for _, name := range model.Keys(a.Files) {
		dest, err := tree.CheckedPath(dir, name)
		if err != nil {
			return err
		}
		if err = tree.SaveNew(dest, a.Files[name], 0600); err != nil {
			return err
		}
		if _, ok := slices.BinarySearch(a.Executable, name); ok {
			if err = os.Chmod(dest, 0755); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *archive) copyRecords(dir string) error {
	meta := func(name string) string { return filepath.Join(dir, ".bubble", name) }
	for _, set := range []struct {
		name    string
		records map[string][]byte
	}{{"notes", a.Notes}, {"past", a.Past}} {
		if len(set.records) == 0 {
			continue
		}
		if err := tree.EnsureDir(meta(set.name)); err != nil {
			return err
		}
		for _, id := range model.Keys(set.records) {
			if !provenance.ValidHex(id, 64) || strings.ContainsAny(id, "/\\") {
				return fmt.Errorf("invalid record name")
			}
			if err := tree.SaveNew(meta(set.name+"/"+id+".json"), set.records[id], 0600); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *archive) readBack(dir, profile string) error {
	live, err := store.OpenRepo(dir)
	if err != nil {
		return err
	}
	if profile != "" {
		if err = live.Identify(profile); err != nil {
			return err
		}
	}
	return live.ReadConsistent(func(locked store.Reading) error {
		live := source{locked}
		if !bytes.Equal(model.Encode(live.State), model.Encode(a.State)) {
			return fmt.Errorf("restored publication index or history changed")
		}
		db, err := live.readCatalog(model.Keys(live.State.Published))
		if err != nil {
			return err
		}
		if !bytes.Equal(model.Encode(db), model.Encode(a.Objects)) {
			return fmt.Errorf("restored objects differ")
		}
		files, err := live.collectFiles(a.Manifest.origin)
		if err != nil {
			return err
		}
		original := a.workspaceFiles
		if emit.Host != a.Manifest.Platform {
			// Executable bits are not portable between Windows and Linux.
			files.Executable, original.Executable = nil, nil
		}
		if !bytes.Equal(model.Encode(files), model.Encode(original)) {
			return fmt.Errorf("restored files or historical records differ")
		}
		view, err := a.Manifest.layout().RenderFor(db, live.State.Root, a.Manifest.Platform)
		if err != nil {
			return err
		}
		if !slices.Equal(exportList(view), a.Manifest.Export) {
			return fmt.Errorf("restored native export differs from source")
		}
		return nil
	})
}
