package shiptemplate

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestTemplateReturnsIndependentCopies(t *testing.T) {
	a, err := Files()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"bubble.json", "project/go.mod", "shipping/shipping.go", "shipping/shipping_test.go", "free.json", "composite.json"} {
		if a[path] == "" {
			t.Fatalf("missing %s", path)
		}
	}
	for name := range a {
		if strings.HasSuffix(name, ".src") {
			t.Fatalf("leaked build suffix in %q", name)
		}
	}
	delete(a, "bubble.json")
	if b, err := Files(); err != nil || b["bubble.json"] == "" {
		t.Fatal("caller modified future exports", err)
	}
}

func TestAmbiguousTemplateNames(t *testing.T) {
	input := fstest.MapFS{
		"sample/bubble.json": &fstest.MapFile{Data: []byte("manifest")},
		"sample/a":           &fstest.MapFile{Data: []byte("first")},
		"sample/a.src":       &fstest.MapFile{Data: []byte("second")},
	}
	if _, err := unpack(input); err == nil || !strings.Contains(err.Error(), "duplicate template path \"a\"") {
		t.Fatalf("conflicting outputs: %v", err)
	}
	delete(input, "sample/a.src")
	delete(input, "sample/bubble.json")
	if _, err := unpack(input); err == nil || !strings.Contains(err.Error(), "bubble.json") {
		t.Fatalf("missing recipe: %v", err)
	}
}
