package scan

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"example.org/be-clean/internal/review"
)

func TestSiblingScopesAndPhysicalLocations(t *testing.T) {
	tests, err := testCases("check_test.go", []byte(`package p
import ( tt "testing"; env "os" )
//line bogus.go:100
func TestGroup(t *tt.T) {
 t.Run("one",func(x *tt.T){ x.Setenv("K","v");x.Parallel() })
 t.Run("two",func(x *tt.T){ x.Chdir(".") })
}
func TestParent(t *tt.T) {
 t.Run("three",func(x *tt.T){ x.Chdir(".") })
 t.Parallel()
 env.Setenv("K","v")
 {env:=local();env.Clearenv()}
}
func TestLog(t *tt.T){t.Log("example")}
func TestWork(t *tt.T){t.Log(calculate())}
func TestEmpty(*tt.T){}
func TestMain(m *tt.M){}
func Testable(t *tt.T){}
func (s S) TestMethod(t *tt.T){}
`))
	if err != nil || len(tests) != 5 {
		t.Fatal(tests, err)
	}
	if !slices.Equal(tests[0].Conflicts, []string{"check_test.go:5"}) || tests[0].At != "check_test.go:4" {
		t.Fatal(tests[0])
	}
	slices.Sort(tests[1].Conflicts)
	if !slices.Equal(tests[1].Conflicts, []string{"check_test.go:11", "check_test.go:9"}) {
		t.Fatal(tests[1])
	}
	if !tests[2].Empty || tests[3].Empty || !tests[4].Empty {
		t.Fatal(tests[2:])
	}
}

func TestParallelCleanupAndDeferFollowTheOwningTest(t *testing.T) {
	tests, err := testCases("hooks_test.go", []byte(`package p
import ( tt "testing"; env "os" )
func TestPending(t *tt.T) {
 t.Cleanup(func(){
  env.Unsetenv("K")
  defer func(){ t.Chdir(".") }()
 })
 defer func(){ t.Setenv("K","v") }()
 t.Parallel()
 _ = func(){ env.Clearenv() }
 other.Cleanup(func(){ env.Clearenv() })
 { t:=other; t.Cleanup(func(){ env.Clearenv() }) }
 t.Cleanup(func(){ env:=local(); env.Clearenv() })
 defer consume(func(){ env.Clearenv() })
}
func TestChildren(t *tt.T) {
 t.Run("parallel",func(x *tt.T){
  x.Parallel()
  x.Cleanup((func(){ env.Setenv("X","1") }))
 })
 t.Run("serial",func(x *tt.T){ defer func(){ env.Chdir(".") }() })
 t.Cleanup(func(){ env.Clearenv() })
}
func TestParent(t *tt.T) {
 t.Run("inherits",func(child *tt.T){
  defer func(){ env.Clearenv() }()
 })
 t.Parallel()
}
`))
	want := [][]string{{"hooks_test.go:5", "hooks_test.go:6", "hooks_test.go:8"}, {"hooks_test.go:19"}, {"hooks_test.go:26"}}
	if err != nil || len(tests) != len(want) {
		t.Fatal(tests, err)
	}
	for i, test := range tests {
		if !slices.Equal(test.Conflicts, want[i]) {
			t.Errorf("%s: got %v, want %v", test.Name, test.Conflicts, want[i])
		}
	}
}

func file(body string) review.File {
	lines := 1
	return review.File{Owner: ".", Lines: &lines, Bytes: int64(len(body)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(body)))}
}

func TestOnlyHashMatchedHandwrittenSourceCounts(t *testing.T) {
	dir := t.TempDir()
	expected := review.Files{}
	for _, name := range []string{"ok.go", "ok_test.go", "zz.go", "bad.go", "drift.go", "absent.go", "testdata/x.go", "extra.go", ".bubble/private.go", ".git/local"} {
		body := "package p\n// Yes returns true.\nfunc Yes()bool{return true}\n"
		if name == "ok_test.go" {
			body = "package p\nimport \"testing\"\nfunc TestYes(t *testing.T){t.Log(1)}\n"
		}
		if name == "bad.go" {
			body = "package ?"
		}
		f := file(body)
		f.Generated = name == "zz.go"
		if name != "extra.go" && !review.Metadata(filepath.Dir(name)) {
			expected[name] = f
		}
		if name == "absent.go" {
			continue
		}
		path := filepath.Join(dir, name)
		if name == "drift.go" {
			body = "!" + body[1:]
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Inspect(dir, expected)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 7 || got.Matched != 5 || got.Extra != 1 || got.Sources != 4 || got.Parsed != 1 || got.ParsedTests != 1 || got.Tests != 1 || got.Documented != 1 || got.Public != 1 {
		t.Fatalf("bad checkout counts: %+v", got)
	}
	want := []review.Drift{{Path: "absent.go", Kind: "missing"}, {Path: "bad.go", Kind: "unparseable"}, {Path: "drift.go", Kind: "modified"}}
	if !slices.Equal(got.Drift, want) {
		t.Fatal(got.Drift)
	}
	if _, err := Inspect(dir, nil); err == nil {
		t.Fatal("accepted missing inventory")
	}
	// The walker must not resolve a view-controlled name, even if a caller
	// bypasses the CLI decoder.
	if out, err := Inspect(dir, review.Files{"../private.go": file("x")}); err != nil || out.Matched != 0 || out.Drift[0].Kind != "missing" {
		t.Fatal(out, err)
	}
}

func TestWireNamesIgnoreStringsAndComments(t *testing.T) {
	names := exportedNames("shop.go", []byte("package p\n// Price() is old.\nfunc quote()string{ Rate();return \"Shipping\" }\n"))
	if !names["Rate"] || len(names) != 1 {
		t.Fatal(names)
	}
}
