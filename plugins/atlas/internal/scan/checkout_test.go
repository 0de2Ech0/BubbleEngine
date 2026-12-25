package scan

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"example.org/be-atlas/internal/analysis"
)

func compareCheckout(dir string, expected analysis.Files) (*analysis.Checkout, error) {
	return Inspect(dir, expected, nil)
}

func fixtureFile(data, owner string, generated bool) analysis.File {
	return analysis.File{SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(data))), Owner: owner, Bytes: len(data), Generated: generated}
}

func TestInspectOffersOnlyVerifiedHandwrittenGo(t *testing.T) {
	root := t.TempDir()
	expected := analysis.Files{}
	for _, name := range []string{"ok.go", "drift.go", "gen.go", "ok_test.go", "readme.md", "fixtures/input.go"} {
		want := "package p\n"
		f := fixtureFile(want, ".", name == "gen.go")
		f.Lines = new(1)
		expected[name] = f
		if name == "drift.go" {
			want = "package x\n" // Same length, different digest.
		}
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(want), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var seen []string
	got, err := Inspect(root, expected, func(name string, body []byte) {
		seen = append(seen, name)
		if string(body) != "package p\n" {
			t.Errorf("unexpected bytes from %s: %q", name, body)
		}
	})
	if err != nil || got.Matched != 5 || len(got.Drift) != 1 || got.Drift[0].Path != "drift.go" ||
		len(seen) != 1 || seen[0] != "ok.go" {
		t.Fatalf("checkout %+v, observed %q, error %v", got, seen, err)
	}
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
	src := analysis.Files{"cmd/a.go": fixtureFile("a", "entry", false),
		"go.mod":    fixtureFile("m", ".", false),
		"gen.go":    fixtureFile("g", "model", true),
		"rules.txt": fixtureFile("x", "v", false)}
	for path, data := range map[string]string{"cmd/a.go": "a", "gen.go": "g", "go.mod": "m", "rules.txt": "x"} {
		put(path, data)
	}
	put(".bubble/proof", "private")
	put(".git/config", "local")
	assert := func(matched, extras int, want ...analysis.Difference) {
		t.Helper()
		result, err := compareCheckout(root, src)
		if err != nil || result.Total != 4 || result.Matched != matched || result.Extra != extras || !reflect.DeepEqual(result.Drift, want) {
			t.Fatal(result, err)
		}
		review := string(analysis.Note(analysis.View{}, analysis.Report{Checkout: result}))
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
	assert(0, 1, analysis.Difference{Path: "cmd/a.go", Owner: "entry", Generated: false, Kind: "modified"}, analysis.Difference{Path: "gen.go", Owner: "model", Generated: true, Kind: "modified"},
		analysis.Difference{Path: "go.mod", Owner: ".", Generated: false, Kind: "type"}, analysis.Difference{Path: "rules.txt", Owner: "v", Generated: false, Kind: "missing"})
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
		if _, err := compareCheckout(root, analysis.Files{bad: fixtureFile("x", ".", false)}); err == nil {
			t.Fatal("invalid relative path accepted", bad)
		}
	}
	for _, src := range []analysis.Files{nil, {"x": {}}, {"missing-owner": fixtureFile("x", "", true)}} {
		if _, err := compareCheckout(root, src); err == nil {
			t.Fatal("incomplete input")
		}
	}
}
