// Run from the source root with: go test -count=1 -v examples/first_test.go
// Uses the public CLI. No installed BE, Python, plugin or private fixtures.
package examples_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func command(t *testing.T, dir string, want int, exe string, args ...string) []byte {
	t.Helper()
	c := exec.Command(exe, args...)
	c.Dir = dir
	var stderr bytes.Buffer
	c.Stderr = &stderr
	out, err := c.Output()
	if c.ProcessState == nil || c.ProcessState.ExitCode() != want || (err != nil && want == 0) {
		t.Fatalf("%s in %s: expected exit %d, got %v\n%s\n%s", c, dir, want, err, stderr.Bytes(), out)
	}
	t.Logf("exit %d  %s", want, c)
	return out
}

type receipt struct {
	Schema int
	OK     bool
	Data   json.RawMessage
	Error  string
}

type project struct{ dir, tool string }

func (p project) call(t *testing.T, code int, args ...string) receipt {
	t.Helper()
	var r receipt
	must(t, json.Unmarshal(command(t, p.dir, code, p.tool, args...), &r))
	if r.Schema != 1 || r.OK != (code == 0) {
		t.Fatalf("be %v: unexpected receipt %+v", args, r)
	}
	return r
}

func (p project) get(t *testing.T, args ...string) json.RawMessage {
	t.Helper()
	return p.call(t, 0, args...).Data
}

func (p project) ref(t *testing.T, args ...string) string {
	t.Helper()
	var r struct{ Ref string }
	must(t, json.Unmarshal(p.get(t, args...), &r))
	if !strings.HasPrefix(r.Ref, "shipping@") || len(r.Ref) != len("shipping@")+64 {
		t.Fatalf("be %v: expected full shipping ref, got %q", args, r.Ref)
	}
	return r.Ref
}

func files(t *testing.T, root string) map[string][32]byte {
	t.Helper()
	m := map[string][32]byte{}
	must(t, filepath.WalkDir(root, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name == filepath.Join(root, ".bubble") {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			t.Fatalf("unexpected file type: %s", name)
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		m[filepath.ToSlash(rel)] = sha256.Sum256(raw)
		return nil
	}))
	return m
}

func compare(t *testing.T, label string, want, got map[string][32]byte) {
	t.Helper()
	keys := make([]string, 0, len(want)+len(got))
	for key := range want {
		keys = append(keys, key)
	}
	for key := range got {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, k := range slices.Compact(keys) {
		a, exists := want[k]
		b, seen := got[k]
		if exists != seen || a != b {
			t.Fatalf("%s: drift at %s (expected file %t, present %t, expected %x, got %x)", label, k, exists, seen, a, b)
		}
	}
}

// Check selected versions via a fresh export. The live north file is a
// draft between publish and adopt and can already quote a different fee.
func (p project) prices(t *testing.T, stage, north, south string, fee int) {
	t.Helper()
	for _, choice := range []struct{ site, want string }{{"north", north}, {"south", south}} {
		if ref := p.ref(t, "inspect", choice.site); ref != choice.want {
			t.Fatalf("%s %s: want %s, got %s", stage, choice.site, choice.want, ref)
		}
	}
	dir := filepath.Join(t.TempDir(), stage)
	p.get(t, "export", dir)
	got := map[string]any{}
	must(t, json.Unmarshal(command(t, dir, 0, "go", "run", "./cmd/shop", "2700"), &got))
	want := map[string]any{"north": float64(fee), "northFree": fee == 0, "south": float64(900), "southFree": false}
	if !maps.Equal(got, want) {
		t.Fatalf("%s order 2700: want %v, got %v", stage, want, got)
	}
	if stage == "returned" {
		log := command(t, dir, 0, "go", "test", "-count=1", "-v", "./...")
		if !bytes.Contains(log, []byte("--- PASS: TestBEExternal_south2700 ")) || bytes.Contains(log, []byte("TestBEExternal_free2700")) {
			t.Fatalf("missing southern fee check or expired northern promise retained:\n%s", log)
		}
	}
}

func TestFirstChange(t *testing.T) {
	root, err := os.Getwd()
	must(t, err)
	if filepath.Base(root) == "examples" {
		root = filepath.Dir(root)
	}
	revision := "source archive (commit unavailable)"
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		if id, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output(); err == nil {
			revision = strings.TrimSpace(string(id))
		}
	}
	t.Logf("%s/%s  %s  %s", runtime.GOOS, runtime.GOARCH, runtime.Version(), revision)
	for _, key := range []string{"GOWORK", "GOPROXY", "GOSUMDB", "GOENV"} {
		t.Setenv(key, "off")
	}
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOFLAGS", "")
	t.Setenv("BE_IDENTITY", "")
	t.Setenv("CGO_ENABLED", "0")
	sdk := runtime.GOROOT()
	t.Setenv("GOROOT", sdk)
	t.Setenv("PATH", filepath.Join(sdk, "bin"))
	work := t.TempDir()
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	tool := filepath.Join(work, "be"+suffix)
	command(t, filepath.Join(root, "engine"), 0, "go", "build", "-trimpath", "-buildvcs=false", "-mod=readonly", "-o", tool, "./cmd/be")
	env := project{work, tool}
	sample := filepath.Join(work, "sample")
	t.Run("standalone", func(t *testing.T) {
		t.Setenv("PATH", "")
		t.Setenv("GOROOT", "")
		t.Logf("be version %s", env.get(t, "version"))
		env.get(t, "example", "sample")
		pinned := files(t, sample)
		compare(t, "samples/shipping", pinned, files(t, filepath.Join(root, "samples", "shipping")))
		must(t, os.WriteFile(filepath.Join(sample, "free.json"), []byte("user edit"), 0600))
		before := files(t, sample)
		env.call(t, 3, "example", "sample")
		compare(t, "existing directory", before, files(t, sample))
	})
	if t.Failed() {
		t.FailNow()
	}
	env.get(t, "example", "clean")
	shop := project{filepath.Join(work, "shop"), tool}
	must(t, os.Mkdir(shop.dir, 0700))
	shop.get(t, "init", "../clean/bubble.json")
	shop.get(t, "test")
	old := shop.ref(t, "inspect", "north")
	shop.prices(t, "initial", old, old, 500)
	file := filepath.Join(shop.dir, "north", "shipping.go")
	source, err := os.ReadFile(file)
	must(t, err)
	if bytes.Count(source, []byte("amount >= 3000")) != 1 {
		t.Fatal("expected one threshold in north/shipping.go")
	}
	must(t, os.WriteFile(file, bytes.Replace(source, []byte("amount >= 3000"), []byte("amount >= 2500"), 1), 0644))
	shop.get(t, "test", "--draft", "north")
	shop.get(t, "publish", "north", "--preview")
	next := shop.ref(t, "publish", "north")
	if next == old {
		t.Fatal("publication did not produce a new version")
	}
	shop.prices(t, "published", old, old, 500)
	shop.get(t, "adopt", "north="+next, "--preview")
	shop.get(t, "adopt", "north="+next)
	shop.prices(t, "selected", next, old, 0)
	south := filepath.Join(work, "south.json")
	must(t, os.WriteFile(south, []byte(`{"id":"south2700","target":"south.Quote","timing":"test","check":"equal/1","input":2700,"want":900}`), 0600))
	shop.get(t, "bind", ".", south)
	shop.get(t, "bind", ".", "../clean/free.json")
	history := shop.get(t, "history")
	state := shop.get(t, "status", "--files")
	before := files(t, shop.dir)
	shop.get(t, "adopt", "north="+old, "--preview")
	denial := shop.call(t, 3, "adopt", "north="+old)
	if !strings.Contains(denial.Error, "north.Quote [./free2700 equal/1] expected 0, got 500") {
		t.Fatalf("wrong refusal: %s", denial.Error)
	}
	if !bytes.Equal(history, shop.get(t, "history")) || !bytes.Equal(state, shop.get(t, "status", "--files")) {
		t.Fatal("refusal changed selection, publication or history")
	}
	compare(t, "refused rollback", before, files(t, shop.dir))
	shop.prices(t, "refused", next, old, 0)
	shop.get(t, "unbind", ".", "free2700")
	shop.get(t, "adopt", "north="+old, "--preview")
	shop.get(t, "adopt", "north="+old)
	shop.get(t, "test", "--force")
	shop.prices(t, "returned", old, old, 500)

	t.Run("incomplete SDK", func(t *testing.T) {
		// Keep the real driver. Omit just vet from the set BE needs to read.
		tmp := t.TempDir()
		dir := filepath.Join("pkg", "tool", runtime.GOOS+"_"+runtime.GOARCH)
		must(t, os.MkdirAll(filepath.Join(tmp, dir), 0700))
		for _, path := range []string{"VERSION", filepath.Join(dir, "asm"+suffix), filepath.Join(dir, "compile"+suffix), filepath.Join(dir, "link"+suffix)} {
			b, err := os.ReadFile(filepath.Join(sdk, path))
			must(t, err)
			must(t, os.WriteFile(filepath.Join(tmp, path), b, 0600))
		}
		t.Setenv("GOROOT", tmp)
		if why := shop.call(t, 3, "test", "--force").Error; !strings.Contains(why, "tool vet:") {
			t.Fatalf("expected missing vet diagnostic: %s", why)
		}
	})
}
