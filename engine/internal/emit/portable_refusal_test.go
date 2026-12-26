package emit

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/selection/model"
)

func TestPackagedImportsAndAssetsFailClosed(t *testing.T) {
	db := model.Catalog{}
	lib := db.Put(model.Bubble{ID: "lib", Go: "lib", Files: map[string][]byte{"lib.go": []byte("package lib\n")}})
	check := func(name, src, reason string, targets ...model.Target) {
		t.Helper()
		files := map[string][]byte{"base.go": []byte("package app\n"), "assets/p.txt": []byte{1}, "testdata/case": []byte{2}}
		files[name] = []byte("package app\n" + src)
		app := db.Put(model.Bubble{ID: "app", Go: "app", Files: files})
		root := db.Put(model.Bubble{ID: "host", Files: map[string][]byte{"go.mod": []byte("module host.org/test\n")},
			Targets: append([]model.Target{{Name: "types", Slot: "lib"}}, targets...),
			Slots:   []model.Slot{{ID: "app", Dir: ".", Ref: app}, {ID: "lib", Ref: lib}}})
		_, err := RenderFor(db, root, "linux/amd64")
		if reason == "" && err != nil || reason != "" && (err == nil || !strings.Contains(err.Error(), reason)) {
			t.Errorf("%q: want %q, got %v", src, reason, err)
		}
	}
	check("ok.go", "import _ \"be:types\"", "")
	check("x.go", "import _ \"be:missing\"", "unbound logical target")
	check("x_windows.go", "import _ \"host.org/test/lib\"", "physical module path")
	check("x_test.go", "import _ \"be:types/bad\"", "unbound logical target")
	check("x.go", "", "invalid or duplicate", model.Target{Name: "types", Slot: "app"})
	check("x.go", "", "ambiguous logical targets", model.Target{Name: "second", Slot: "lib"})
	check("x.go", "", "unknown slot", model.Target{Name: "missing", Slot: "elsewhere"})
	check("x.go", "", "does not own", model.Target{Name: "root", Slot: "."})
	check("x.go", "", "invalid or duplicate", model.Target{Name: "self", Slot: "lib"})
	embed := "import _ \"embed\"\n//go:embed "
	check("a.go", embed+"assets/p.txt\nvar p string", "")
	check("a_test.go", embed+"testdata/case\nvar p string", "")
	check("a.go", embed+"testdata/case\nvar p string", "includes test fixture")
	check("a.go", embed+"lib/*\nvar p string", "crosses from app into lib")
	check("a_windows.go", embed+"lib/lib.go\nvar p string", "crosses from app into lib")
}
