package emit

import (
	"maps"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/selection/model"
)

func fixedLibrary(id string) model.Bubble {
	return model.Bubble{ID: id, Go: id, Files: map[string][]byte{
		"go.mod":                          []byte("module example.org/" + id + "\ngo 1.27.5\nrequire example.org/d v1.0.0\n"),
		"go.sum":                          []byte("example.org/d v1.0.0 h1:sample\n"),
		"vendor/modules.txt":              []byte("# example.org/d v1.0.0\n## explicit; go 1.23.0\nexample.org/d/money\n"),
		"vendor/example.org/d/money/x.go": []byte("package money\nfunc Fee() int{return 7}"),
		"vendor/example.org/d/LICENSE":    []byte("terms"),
		"lib.go":                          []byte("package " + id + "\nimport \"example.org/d/money\"\nfunc Quote()int{return money.Fee()}"),
	}}
}

func TestMountUsesVerifiedHostInputs(t *testing.T) {
	db := model.Catalog{}
	lib := db.Put(fixedLibrary("lib"))
	host := fixedLibrary("host")
	host.Go = ""
	delete(host.Files, "lib.go")
	host.Slots = []model.Slot{{ID: "one", Ref: lib}, {ID: "two", Ref: lib}}
	v, err := Render(db, db.Put(host))
	if err != nil {
		t.Fatal(err)
	}
	for k := range v.Files {
		if strings.Contains(k, "/vendor/") || strings.HasSuffix(k, "/go.mod") || strings.HasSuffix(k, "/go.sum") {
			t.Fatal("module leaked", k)
		}
	}
	if string(v.Files["two/lib.go"].Data) != string(db[lib].Files["lib.go"]) {
		t.Fatal("source lost")
	}
	for _, key := range []string{"vendor/example.org/d/money/x.go", "vendor/modules.txt", "go.mod", "go.sum", "vendor/example.org/d/LICENSE", "vendor/example.org/d/money/extra.go"} {
		bad := host
		bad.Files = maps.Clone(host.Files)
		switch key {
		case "vendor/modules.txt":
			delete(bad.Files, key)
		case "go.mod":
			bad.Files[key] = []byte(strings.Replace(string(bad.Files[key]), "v1.0.0", "v2.0.0", 1))
		case "vendor/example.org/d/money/extra.go":
			bad.Files[key] = []byte("package money\nfunc init(){}")
		default:
			bad.Files[key] = []byte("changed")
		}
		if _, err := Render(db, db.Put(bad)); err == nil || !strings.Contains(err.Error(), "one") {
			t.Errorf("accepted or mislocated %s: %v", key, err)
		}
	}
}

func TestFixedVendorRejectsAmbiguity(t *testing.T) {
	for _, edit := range []struct{ key, value string }{
		{"vendor/modules.txt", "# example.org/d v1.0.0\n## explicit\nexample.org/d/money\nexample.org/d/money\n"},
		{"vendor/modules.txt", "# example.org/d v1.0.0\n## explicit\nexample.org/other\n"},
		{"vendor/modules.txt", "# example.org/d v2.0.0\n## explicit\nexample.org/d/money\n"},
		{"vendor/modules.txt", "# example.org/d v1.0.0\n## explicit\nexample.org/d/money\nexample.org/d/empty\n"},
		{"vendor/modules.txt", "# example.org/d v1.0.0\n## explicit\n## explicit\nexample.org/d/money\n"},
		{"vendor/modules.txt", "# example.org/d v1.0.0\nexample.org/d/money\n## explicit; go 1.24.0\n"},
		{"elsewhere/vendor/modules.txt", "unexpected"},
		{"vendor/example.org/d/money/x.go", "package money\nimport _ \"example.org/lib/hidden\""},
		{"vendor/example.org/d/money/x.go", "package money\nimport \"C\""},
		{"vendor/example.org/d/money/x.go", "package money\n//bed:watch n\nfunc Fee()int{return 7}"},
		{"vendor/example.org/d/money/y.s", "native"},
		{"vendor/example.org/d/money/y_test.go", "package money"},
	} {
		b := fixedLibrary("lib")
		b.Files[edit.key] = []byte(edit.value)
		db := model.Catalog{}
		if _, err := Render(db, db.Put(b)); err == nil {
			t.Errorf("accepted %q in %s", edit.value, edit.key)
		}
	}
}

func TestBuildConstraintsWithWhitespace(t *testing.T) {
	const path = "vendor/example.org/d/money/gated.go"
	for _, line := range []string{
		"//+build windows", "// +build linux", "//  +build go1.27",
		"//\t+build amd64.v1", "//\u00a0+build never", "// +builder",
	} {
		b := fixedLibrary("lib")
		b.Files[path] = []byte(line + "\n\npackage money\nimport _ \"strings\"\n")
		db := model.Catalog{}
		if _, err := Render(db, db.Put(b)); err == nil || !strings.Contains(err.Error(), path+": unsupported directive "+line) {
			t.Errorf("%q: want unsupported directive at %s, got %v", line, path, err)
		}
	}
	const text = "// See //  +build in the old sources.\npackage lib\nconst example = \"//  +build go1.27\"\n"
	if _, err := ParseSource("lib.go", []byte(text)); err != nil {
		t.Fatalf("ordinary comment or literal rejected: %v", err)
	}
}

func TestFixedModuleDoesNotHidePackages(t *testing.T) {
	for _, dir := range []string{"vendor/foo", "other/vendor/hidden"} {
		db := model.Catalog{}
		child := db.Put(model.Bubble{ID: "lib", Go: "lib", Files: map[string][]byte{"active.go": []byte("package lib")}})
		root := db.Put(model.Bubble{ID: "app", Files: map[string][]byte{"go.mod": []byte("module example.org/app\n")}, Slots: []model.Slot{{ID: "child", Dir: dir, Ref: child}}})
		if _, err := Render(db, root); err == nil {
			t.Fatal("untracked package", dir)
		}
	}
}
