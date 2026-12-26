package verify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/selection/model"
)

func TestToolRecheckReadsContentNotMetadata(t *testing.T) {
	root := t.TempDir()
	names := map[string]string{"compile": filepath.Join(root, "tool"), "build": filepath.Join(root, "go")}
	if _, err := toolDigests(names); err == nil || !strings.Contains(err.Error(), "tool build:") {
		t.Fatal(err)
	}
	for k, path := range names {
		if err := os.WriteFile(path, []byte(k), 0644); err != nil {
			t.Fatal(err)
		}
	}
	before, err := toolDigests(names)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range before {
		if value != model.Digest([]byte(key)) {
			t.Fatal(key, value)
		}
	}
	file := names["compile"]
	st, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, []byte("changed"), 0644); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(file, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	after, err := toolDigests(names)
	if err != nil || after["compile"] != model.Digest([]byte("changed")) || after["build"] != before["build"] {
		t.Fatal(after, err)
	}
}

func TestExecutionConditionsAreRelevantAndReproducible(t *testing.T) {
	one, err := Conditions("actor/v1")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOFLAGS", "-run=Nothing")
	t.Setenv("UNDECLARED_SECRET", "private-input")
	two, err := Conditions("actor/v1")
	if err != nil || one.ID != two.ID {
		t.Fatal(err, "unrelated environment affected test")
	}
	if strings.Contains(strings.Join(two.env, "\n"), "private-input") || strings.Contains(strings.Join(two.env, "\n"), "Nothing") {
		t.Fatal("ambient input reached compiler")
	}
	other, err := Conditions("actor/v2")
	if err != nil || other.ID == one.ID {
		t.Fatal(err, "same authority")
	}
}

func TestGoDriverTools(t *testing.T) {
	env, err := Conditions("tools")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"go", "engine", "asm", "compile", "link", "vet"} {
		if env.Tools[name] == "" {
			t.Fatalf("missing digest for %s", name)
		}
	}
	if env.Tools["buildid"] != "" || env.Tools["test2json"] != "" {
		t.Fatal("standalone helpers are not used by go build or go test -json")
	}
	if err := env.Recheck(); err != nil {
		t.Fatal(err)
	}
}
