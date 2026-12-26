package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/tree"
)

func TestImportPlanIsABoundary(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	put := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(source, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	put("go.mod", []byte("module example.org/unit\n\ngo 1.27.5\n"))
	put("unit.go", []byte("package unit\nfunc Unit() int {return 6}\n"))
	out, err := Run(target, []string{"import", source, "--id", "unit", "--preview"})
	if err != nil {
		t.Fatal(err)
	}
	plan := out.(tree.Intake)
	put("README.md", []byte("changed"))
	if _, err := Run(target, []string{"import", source, "--id", "unit", "--expect", plan.Digest}); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal(err)
	}
	files, err := os.ReadDir(target)
	if err != nil || len(files) != 0 {
		t.Fatal("preview/rejection changed target", err, files)
	}
	if _, err := os.Stat(filepath.Join(source, ".bubble")); !os.IsNotExist(err) {
		t.Fatal("changed source", err)
	}
}
func TestRepeatImportAfterInterruptedPreparation(t *testing.T) {
	for _, label := range []string{"in-place", "empty"} {
		t.Run(label, func(t *testing.T) {
			source := t.TempDir()
			target := source
			if label == "empty" {
				target = t.TempDir()
			}
			for name, data := range map[string]string{"go.mod": "module example.org/fresh\n\ngo 1.27.5\n", "price.go": "package fresh\nfunc Price() int{return 5}\n"} {
				if err := os.WriteFile(filepath.Join(source, name), []byte(data), 0644); err != nil {
					t.Fatal(err)
				}
			}
			r := store.NewRepo(target)
			plan, err := tree.PreviewGo(source, "fresh", r.DB)
			if err != nil {
				t.Fatal(err)
			}
			v, err := emit.Render(r.DB, plan.Root)
			if err != nil {
				t.Fatal(err)
			}
			stopped := errors.New("before first visible state")
			r.Observe = func(step string) error {
				if step == "prepared" {
					return stopped
				}
				return nil
			}
			if err = r.Commit("import", plan.Root, plan.Root, emit.View{}, v); !errors.Is(err, stopped) {
				t.Fatal(err)
			}
			if _, err = store.Recover(target); err != nil {
				t.Fatal(err)
			}
			retry, err := Run(target, []string{"import", source, "--id", "fresh", "--preview"})
			if err != nil || retry.(tree.Intake).Digest != plan.Digest {
				t.Fatal("retry changed", err)
			}
			if _, err = os.Stat(filepath.Join(target, ".bubble", "state.json")); !os.IsNotExist(err) {
				t.Fatal("preview committed", err)
			}
		})
	}
}
