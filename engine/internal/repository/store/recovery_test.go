package store

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/tree"
)

var interruption = errors.New("test writer interrupted")

func interrupted(t *testing.T, stage string) (string, *Repo, emit.View) {
	t.Helper()
	dir := t.TempDir()
	db, root := fixture.NativeMinimal()
	v, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	r := NewRepo(dir)
	r.DB = db
	r.Observe = func(step string) error {
		if step == stage {
			return interruption
		}
		return nil
	}
	if err := r.Commit("init", root, root, emit.View{}, v); !errors.Is(err, interruption) {
		t.Fatalf("missed %s: %v", stage, err)
	}
	return dir, r, v
}

func TestRecoveryPhases(t *testing.T) {
	for _, stage := range []string{"prepared", "visible", "file", "written"} {
		t.Run(stage, func(t *testing.T) {
			dir, _, v := interrupted(t, stage)
			if _, err := OpenRepo(dir); err == nil {
				t.Fatal("pending checkout looks complete")
			}
			for i := 0; i < 2; i++ {
				if _, err := Recover(dir); err != nil {
					t.Fatal(err)
				}
			}
			if stage == "prepared" {
				if _, err := os.Stat(filepath.Join(dir, "go.mod")); !os.IsNotExist(err) {
					t.Fatal("unpublished state wrote a file")
				}
				if _, err := OpenRepo(dir); err == nil {
					t.Fatal("unpublished root was adopted")
				}
				return
			}
			r, err := OpenRepo(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(r.State.History) != 1 || r.State.Root != v.Root.Ref {
				t.Fatal("wrong root or duplicate operation")
			}
			for name, f := range v.Files {
				if _, got, err := tree.Current(dir, name); err != nil || got != model.Digest(f.Data) {
					t.Fatal("wrong final file", name, err)
				}
			}
		})
	}
}

func TestRecoveryPreservesLaterWork(t *testing.T) {
	dir, _, _ := interrupted(t, "visible")
	if err := os.MkdirAll(filepath.Join(dir, "north"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "north/fee.go"), []byte("changed while we were away"), 0644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := Recover(dir); err == nil || !strings.Contains(err.Error(), "north/fee.go") {
			t.Fatal("wanted conflict at later edit", err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); !os.IsNotExist(err) {
		t.Fatal("wrote before checking all paths")
	}
	if data, _, _ := tree.Current(dir, "north/fee.go"); string(data) != "changed while we were away" {
		t.Fatal("lost later edit")
	}
}

func TestCorruptStateCannotDriveRecovery(t *testing.T) {
	dir, r, _ := interrupted(t, "visible")
	name := r.meta("state.json")
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, raw[:len(raw)-1], 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Recover(dir); err == nil || !strings.Contains(err.Error(), "metadata") {
		t.Fatal("corrupt metadata", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); !os.IsNotExist(err) {
		t.Fatal("write after corruption")
	}
}

func TestSecondWriterIsRefused(t *testing.T) {
	dir := t.TempDir()
	r := NewRepo(dir)
	if err := r.exclusive(func() error {
		err := NewRepo(dir).exclusive(func() error { t.Fatal("second writer entered"); return nil })
		if err == nil || !strings.Contains(err.Error(), "writer busy") {
			t.Fatal(err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestFinishRechecksFilesWrittenEarly(t *testing.T) {
	dir, _, v := interrupted(t, "visible")
	r, err := loadRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	first := r.State.Pending.Writes[0].Name
	already := false
	r.Observe = func(stage string) error {
		if stage == "file" && !already {
			already = true
			return os.WriteFile(filepath.Join(dir, first), []byte("edited during checkout"), 0644)
		}
		return nil
	}
	if err := r.finish(v); err == nil || !strings.Contains(err.Error(), first) {
		t.Fatal(first, err)
	}
	if _, err := OpenRepo(dir); err == nil {
		t.Fatal("completed a conflicting operation")
	}
	if _, err := Recover(dir); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatal(err)
	}
	data, _, err := tree.Current(dir, first)
	if err != nil || string(data) != "edited during checkout" {
		t.Fatal("user edit lost")
	}
}

func TestRecoveryChecksIndependentPublicationObject(t *testing.T) {
	r := proofRepo(t)
	root := r.State.Root
	v, err := emit.Render(r.DB, root)
	if err != nil {
		t.Fatal(err)
	}
	b := v.Root.Children["rate"].Bubble
	b.Doc = "new published content"
	ref := r.DB.Put(b)
	r.Observe = func(step string) error {
		if step == "visible" {
			return interruption
		}
		return nil
	}
	if err := r.Commit("publish", root, ref, v, v); !errors.Is(err, interruption) {
		t.Fatal(err)
	}
	file, _ := r.object(ref)
	if err := os.WriteFile(file, []byte("damaged publication"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Recover(r.Dir); err == nil || !strings.Contains(err.Error(), "corrupt object") {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, model.Encode(b), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Recover(r.Dir); err != nil {
		t.Fatal(err)
	}
	opened, err := OpenRepo(r.Dir)
	if err != nil || len(opened.State.History) != 2 || opened.State.Root != root || !opened.State.Released(ref) {
		t.Fatal(err)
	}
}

// The helper exits the process at a deterministic point while still
// holding the writer handle. No production crash flag is required.
func TestWriterProcessDeath(t *testing.T) {
	const key = "BUBBLE_TEST_CHECKOUT_CHILD"
	if phase := os.Getenv(key); phase != "" {
		db, root := fixture.NativeMinimal()
		v, err := emit.Render(db, root)
		if err != nil {
			t.Fatal(err)
		}
		dir := os.Getenv("BUBBLE_TEST_EMPTY_CHECKOUT")
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			t.Fatal("test workspace must be empty")
		}
		r := NewRepo(dir)
		r.DB = db
		r.Observe = func(step string) error {
			if step == phase {
				os.Exit(29)
			}
			return nil
		}
		if err := r.Commit("open", root, root, emit.View{}, v); err != nil {
			t.Fatal(err)
		}
		if phase == "unacknowledged" {
			os.Exit(29)
		}
		t.Fatal("missed controlled exit")
	}
	for _, phase := range []string{"prepared", "visible", "file", "written", "unacknowledged"} {
		t.Run(phase, func(t *testing.T) {
			dir := t.TempDir()
			cmd := exec.Command(os.Args[0], "-test.run=^TestWriterProcessDeath$")
			cmd.Env = append(os.Environ(), key+"="+phase, "BUBBLE_TEST_EMPTY_CHECKOUT="+dir)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 29 {
				t.Fatalf("%v %s", err, out)
			}
			for i := 0; i < 2; i++ {
				if _, err := Recover(dir); err != nil {
					t.Fatal(err)
				}
			}
			db, root := fixture.NativeMinimal()
			v, err := emit.Render(db, root)
			if err != nil {
				t.Fatal(err)
			}
			if phase == "prepared" {
				if _, err := OpenRepo(dir); err == nil {
					t.Fatal("prepared was visible")
				}
				if _, err := os.Stat(filepath.Join(dir, "go.mod")); !os.IsNotExist(err) {
					t.Fatal("premature write", err)
				}
				r := NewRepo(dir)
				r.DB = db
				if err := r.Commit("open", root, root, emit.View{}, v); err != nil {
					t.Fatal(err)
				}
			}
			r, err := OpenRepo(dir)
			if err != nil || r.State.Root != root || len(r.State.History) != 1 {
				t.Fatal("root/operation count", err)
			}
			delta, err := tree.Changes(dir, v)
			if err != nil || len(delta.Untracked)+len(delta.Modified)+len(delta.Generated)+len(delta.Missing) != 0 {
				t.Fatal(delta, err)
			}
		})
	}
}

func TestLostCommittedStateIsNotANewProject(t *testing.T) {
	dir, r, _ := interrupted(t, "visible")
	if err := os.Remove(r.meta("state.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := Recover(dir); err == nil || !strings.Contains(err.Error(), "metadata") {
		t.Fatal("missing committed state was mistaken for uncommitted setup", err)
	}
}
