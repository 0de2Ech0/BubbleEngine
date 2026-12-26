package emit

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
)

func TestDebugCannotReachPublishedOrInactiveFiles(t *testing.T) {
	for _, name := range []string{"extra.go", "extra_windows.go", "extra_linux.go", "extra_test.go"} {
		for _, dir := range []string{"//bed:watch x", "// bed:watch x", "//bed:unknown"} {
			if _, err := ParseSource(name, []byte("package x\n"+dir+"\n")); err == nil || !strings.Contains(err.Error(), name+":2: remove") {
				t.Error(name, dir, err)
			}
		}
	}
	if _, err := ParseSource("note.go", []byte("package x\nconst s=\"//bed:watch x\"\n/* //bed:watch x */")); err != nil {
		t.Fatal(err)
	}
	db, ref := fixture.NativeMinimal()
	root := db[ref]
	root.Slots = slices.Clone(root.Slots)
	fee := db[root.Slots[0].Ref]
	fee.Files = maps.Clone(fee.Files)
	fee.Files["bad_windows.go"] = []byte("package shipping\n//bed:watch x\n")
	root.Slots[0].Ref = db.Put(fee)
	if _, err := RenderFor(db, db.Put(root), "linux/amd64"); err == nil || !strings.Contains(err.Error(), "north/bad_windows.go:2") {
		t.Fatal(err)
	}
}

func TestDebugRelayUsesTheSameChecksOnlyWhenRequested(t *testing.T) {
	db, ref := fixture.NativeMinimal()
	root := db[ref]
	root.Bindings = []model.Binding{{ID: "nonnegative", Timing: "run", Target: "north.Quote", Check: "minimum/1", Phase: "before"}}
	v, err := Render(db, db.Put(root))
	if err != nil {
		t.Fatal(err)
	}
	p := v.Root.Children["north"]
	normal := v.Files["north/zz_bubble.go"].Data
	for _, raw := range []bool{true, false} {
		s, err := Debug(v, p, "Quote", raw, nil)
		if err != nil || s.Direct || len(s.Stubs) != 1 || s.Stubs[0].Provider != "rate.Charge" {
			t.Fatal(s, err)
		}
		if bytes.Contains(s.Source, []byte(`"north.Quote", ".", "nonnegative", "minimum/1", "before"`)) == raw ||
			!bytes.Contains(s.Source, []byte("beDebugResult(")) || bytes.Contains(s.Source, []byte("example.org/shipping/rate")) {
			t.Fatal(string(s.Source))
		}
	}
	if bytes.Contains(normal, []byte("beDebug")) || !bytes.Contains(normal, []byte("example.org/shipping/rate")) || !bytes.Contains(normal, []byte("nonnegative")) {
		t.Fatal(string(normal))
	}
}
