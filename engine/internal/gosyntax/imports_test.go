package gosyntax

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestImportProjectionTouchesOnlyLocalPathTokens(t *testing.T) {
	prefix := "\ufeff// line one\r\npackage demo\r\n//line wrong.go:800\nimport (\n\t_ \"fmt\"\n\t. "
	tail := " // mod.org/x/a\n\tname /* keep */ "
	end := "\n\t\"mod.org/x2/b\"\n)\nconst text=\"mod.org/x/a\" // import \"mod.org/x/b\"\n"
	source := []byte(prefix + "`mod.org/x/a`" + tail + "\"mod.org/x/b\"" + end)
	want := []byte(prefix + "`be:a`" + tail + "\"be:b\"" + end)
	replace := func(a, b string) func(string) (string, error) {
		return func(in string) (string, error) {
			if rest, ok := strings.CutPrefix(in, a); ok {
				return b + rest, nil
			}
			return in, nil
		}
	}
	packed, err := RewriteImports("x.go", source, replace("mod.org/x/", "be:"))
	if err != nil || !bytes.Equal(packed, want) {
		t.Fatalf("pack: %q: %v", packed, err)
	}
	got, err := RewriteImports("x.go", packed, replace("be:", "mod.org/x/"))
	if err != nil || !bytes.Equal(got, source) {
		t.Fatalf("unpack: %q: %v", got, err)
	}
	_, err = RewriteImports("real.go", source, func(pkg string) (string, error) { return "", fmt.Errorf("unbound %s", pkg) })
	if err == nil || !strings.Contains(err.Error(), "real.go:5:") || strings.Contains(err.Error(), "wrong.go") {
		t.Fatal("diagnostic used a virtual filename", err)
	}
	for _, literal := range []string{"\"mod.org/x/\\x61\"", "`mod.org/x/\ra`"} {
		if _, err := RewriteImports("bad.go", []byte("package a\nimport "+literal), replace("mod.org/x/", "be:")); err == nil || !strings.Contains(err.Error(), "unescaped") {
			t.Fatalf("non-invertible %s: %v", literal, err)
		}
	}
}
