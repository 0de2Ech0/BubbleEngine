package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func compareCheckout(dir string, expected map[string]file) (*checkout, error) {
	return inspectCheckout(dir, expected, nil)
}

func fixtureFile(data, owner string, generated bool) file {
	return file{SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(data))), Owner: owner, Bytes: len(data), Generated: generated}
}

func TestCheckDetachedTree(t *testing.T) {
	root := t.TempDir()
	put := func(path, data string) {
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	src := map[string]file{"cmd/a.go": fixtureFile("a", "entry", false),
		"go.mod":    fixtureFile("m", ".", false),
		"gen.go":    fixtureFile("g", "model", true),
		"rules.txt": fixtureFile("x", "v", false)}
	for path, data := range map[string]string{"cmd/a.go": "a", "gen.go": "g", "go.mod": "m", "rules.txt": "x"} {
		put(path, data)
	}
	put(".bubble/proof", "private")
	put(".git/config", "local")
	assert := func(matched, extras int, want ...difference) {
		t.Helper()
		result, err := compareCheckout(root, src)
		if err != nil || result.Total != 4 || result.Matched != matched || result.Extra != extras || !reflect.DeepEqual(result.Drift, want) {
			t.Fatal(result, err)
		}
		review := string(note(view{}, report{Checkout: result}))
		if strings.Contains(review, root) || strings.Contains(review, "secret") || strings.Contains(review, "private") {
			t.Fatal(review)
		}
	}
	assert(4, 0)
	put("secret-notes.txt", "private")
	assert(4, 1)
	put("cmd/a.go", "b")
	put("gen.go", "new")
	if err := os.Remove(filepath.Join(root, "rules.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "go.mod")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "go.mod"), 0755); err != nil {
		t.Fatal(err)
	}
	assert(0, 1, difference{"cmd/a.go", "entry", false, "modified"}, difference{"gen.go", "model", true, "modified"},
		difference{"go.mod", ".", false, "type"}, difference{"rules.txt", "v", false, "missing"})
	if raw, err := os.ReadFile(filepath.Join(root, "cmd/a.go")); err != nil || string(raw) != "b" {
		t.Fatal("modified input")
	}
	for _, wrong := range []string{filepath.Join(root, "cmd", "a.go"), filepath.Join(root, "absent")} {
		if _, err := compareCheckout(wrong, src); err == nil {
			t.Fatal("not a directory", wrong)
		}
	}
}

func TestRejectIncompleteOrUnsafeFileFacts(t *testing.T) {
	root := t.TempDir()
	for _, bad := range []string{"../extra", "a//b", "/tmp", ".git/config", ".bubble/data", "D:/outside", "folder\\file"} {
		if _, err := compareCheckout(root, map[string]file{bad: fixtureFile("x", ".", false)}); err == nil {
			t.Fatal("invalid relative path accepted", bad)
		}
	}
	for _, src := range []map[string]file{nil, {"x": {}}, {"missing-owner": fixtureFile("x", "", true)}} {
		if _, err := compareCheckout(root, src); err == nil {
			t.Fatal("incomplete input")
		}
	}
}
