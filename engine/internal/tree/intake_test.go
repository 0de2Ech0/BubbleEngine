package tree

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
)

func TestGoIntakeKeepsBytesAndRequiresExplicitPlan(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{
		"go.mod":    "module example.org/books\n\ngo 1.27.5\n",
		"books.go":  "package books\r\nfunc Available(n int) bool {return n>0}\r\n",
		"README.md": "图书", ".env": "private values", ".git/config": "personal",
	} {
		editFile(t, dir, name, []byte(data))
	}
	db := model.Catalog{}
	plan, err := PreviewGo(dir, "books", db)
	if err != nil {
		t.Fatal(err)
	}
	b := db[plan.Root]
	if b.Go != "books" || len(b.Files) != 3 || len(plan.Excluded) != 2 ||
		len(b.Ports) != 1 || b.Ports[0].Sig != "func(int) bool" {
		t.Fatal(b, plan)
	}
	again, err := PreviewGo(dir, "books", db)
	if err != nil || plan.Digest != again.Digest {
		t.Fatal(again, err)
	}
	editFile(t, dir, "api-v2/price.go", []byte("package price\nfunc Price() int {return 6}\n"))
	editFile(t, dir, "api-v2/data/item.txt", []byte("sku"))
	editFile(t, dir, "api-v2/price_test.go", []byte("package price_test\n"))
	added, err := PreviewGo(dir, "books", db)
	if err != nil || added.Digest == plan.Digest {
		t.Fatal(added, err)
	}
	v, err := emit.Render(db, added.Root)
	if err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		Generated map[string]struct{ Slot, SHA256 string }
	}
	if err := json.Unmarshal(model.Encode(added), &receipt); err != nil || len(receipt.Generated) != 3 {
		t.Fatalf("preview must disclose three generated paths: %s, %v", model.Encode(added), err)
	}
	for name, slot := range map[string]string{"books_doc.md": ".", "root_doc.md": "root", "api-v2/api_v2_doc.md": "api_v2"} {
		item := receipt.Generated[name]
		if item.Slot != slot || item.SHA256 != Fingerprint(v, name) || added.Files[name] != "" {
			t.Errorf("wrong intake projection for %s: %+v", name, item)
		}
	}
	unconfirmed := added
	unconfirmed.Digest = ""
	if model.Digest(model.Encode(unconfirmed)) != added.Digest {
		t.Fatal("confirmation does not cover the complete preview")
	}
	unconfirmed.Generated = nil
	if model.Digest(model.Encode(unconfirmed)) == added.Digest {
		t.Fatal("accepted a preview without generated paths")
	}
	if got := v.Files["api-v2/data/item.txt"]; got.Owner != "api_v2" || string(got.Data) != "sku" {
		t.Fatal(got)
	}
	if !bytes.Equal(v.Files["books.go"].Data, b.Files["books.go"]) {
		t.Fatal("changed line endings")
	}
	// A completed import installs generated metadata alongside the original inputs.
	for _, name := range []string{"books_doc.md", "root_doc.md", "api-v2/api_v2_doc.md"} {
		if !v.Files[name].Generated {
			t.Fatalf("missing generated %s", name)
		}
		editFile(t, dir, name, v.Files[name].Data)
	}
	draft, err := ReadTree(dir, v, ".", db)
	if err != nil || draft.Ref != added.Root || len(draft.Changed) != 0 {
		t.Fatal(draft, err)
	}
}

func TestGoIntakeRejectsUnsupportedInputs(t *testing.T) {
	for _, tc := range []struct{ file, data, part string }{
		{"extra.go", "package books\nimport \"C\"\n", "cgo"},
		{"extra.go", "//go:build missing\n\npackage books\n", "build"},
		{"extra.go", "package books\nfunc !", "extra.go"},
		{"zz_bubble.go", "package books", "generated"},
		{"a/go.mod", "module bad\n", "nested"},
		{"go.mod", "module example.org/books\nreplace x => ../x\n", "replace"},
		{"demo.go", "package books\n//go:linkname x y\nfunc x()\n", "linkname"},
	} {
		dir := t.TempDir()
		editFile(t, dir, "go.mod", []byte("module example.org/books\n\ngo 1.27.5\n"))
		editFile(t, dir, "books.go", []byte("package books\n"))
		editFile(t, dir, tc.file, []byte(tc.data))
		if _, err := PreviewGo(dir, "books", model.Catalog{}); err == nil || !strings.Contains(err.Error(), tc.part) {
			t.Errorf("%s: %v", tc.file, err)
		}
	}
}

func TestStandalonePackageRetainsIdentityWhenNested(t *testing.T) {
	db, root := fixture.NativeMinimal()
	child := model.Bubble{ID: "calculator", Go: "calc", Files: map[string][]byte{
		"go.mod":  []byte("module example.org/calc\n\ngo 1.27.5\n"),
		"go.sum":  []byte("retained checksum\n"),
		"calc.go": []byte("package calc\nfunc Double(n int)int{return n*2}\n"),
	}}
	pinned := db.Put(child)
	b := db[root]
	b.Slots = append(b.Slots, model.Slot{ID: "calc", Ref: pinned})
	root = db.Put(b)
	v, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := v.Files["calc/go.mod"]; ok {
		t.Fatal("module boundary hides the child from go test")
	}
	dir := t.TempDir()
	if err := WriteTree(dir, v); err != nil {
		t.Fatal(err)
	}
	d, err := ReadTree(dir, v, ".", db)
	if err != nil || d.Ref != root {
		t.Fatal(d, err)
	}
	if got, _ := db.At(d.Ref, "calc"); got != pinned {
		t.Fatal("lost original project identity")
	}
	editFile(t, dir, "calc/calc.go", []byte("package calc\nfunc Double(n int)int{return 2*n}\n"))
	draft, err := ReadDraft(dir, v, "calc")
	if err != nil || draft.Ref == pinned || len(draft.Changed) != 1 || draft.Changed[0] != "calc/calc.go" {
		t.Fatal("wrong child draft", draft, err)
	}
	for _, name := range []string{"go.mod", "go.sum"} {
		if !bytes.Equal(draft.Asset.Files[name], child.Files[name]) {
			t.Errorf("editing calc.go lost the mounted %s", name)
		}
	}
	if _, ok := v.Files["calc/go.sum"]; ok {
		t.Error("child checksum file escaped into the host")
	}
	editFile(t, dir, "calc/go.sum", []byte("untracked\n"))
	if _, err := ReadSelection(dir, v, "calc", db, false, []string{"calc:go.sum"}); err == nil || !strings.Contains(err.Error(), "calc/go.sum") {
		t.Errorf("expected --add to refuse replacing a mounted input, got %v", err)
	}
	child.Files["go.mod"] = []byte("module example.org/calc\nrequire example.org/x v1.2.3\n")
	b.Slots[len(b.Slots)-1].Ref = db.Put(child)
	if _, err := emit.Render(db, db.Put(b)); err == nil || !strings.Contains(err.Error(), "standalone") {
		t.Fatal(err)
	}
}

func TestIntakeDoesNotPromisePortsOrTestsFromAnotherPlatform(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod":           "module example.org/books\n\ngo 1.27.5\n",
		"books.go":         "package books\nfunc Price() int{return 4}\n",
		"books_js.go":      "package books\nfunc WebPrice() int{return 7}\n",
		"books_js_test.go": "package books\nimport \"testing\"\nfunc TestWeb(t *testing.T){t.Fatal()}\n",
	} {
		editFile(t, dir, name, []byte(src))
	}
	db := model.Catalog{}
	plan, err := PreviewGo(dir, "books", db)
	if err != nil {
		t.Fatal(err)
	}
	pkg := plan.Packages[0]
	if len(plan.Files) != 4 || len(pkg.Ports) != 1 || pkg.Ports[0].ID != "Price" || len(pkg.Tests) != 0 {
		t.Fatalf("unexpected declaration for this platform: %+v", pkg)
	}
}

func TestPreviewExcludesRenamedBuildProductsButKeepsBinaryResources(t *testing.T) {
	dir := t.TempDir()
	pe := append(make([]byte, 64), "PE\x00\x00"...)
	copy(pe, "MZ")
	pe[60] = 64
	files := map[string][]byte{
		"go.mod":           []byte("module example.org/books\n\ngo 1.27.5\n"),
		"books.go":         []byte("package books\n"),
		"client":           []byte("\x7fELF\x02\x01\x01\x00"),
		"cli.amd64":        pe,
		"old.backup":       []byte(strings.Join([]string{"-----BEGIN", "OPENSSH", "PRIVATE", "KEY-----\n"}, " ")),
		"cache.pfx":        []byte("local"),
		"assets/MZ":        []byte("MZ\x00\x80"),
		"assets/photo.dat": []byte("\x89PNG\r\n\x1a\n"),
	}
	for name, data := range files {
		editFile(t, dir, name, data)
	}
	db := model.Catalog{}
	plan, err := PreviewGo(dir, "books", db)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(plan.Excluded, ","); got != "cache.pfx,cli.amd64,client,old.backup" {
		t.Fatal("unexpected exclusions", got)
	}
	if len(plan.Files) != 4 || len(db[plan.Root].Files) != 4 {
		t.Fatal("wrong set of included files")
	}
	for _, name := range []string{"assets/MZ", "assets/photo.dat"} {
		if !bytes.Equal(db[plan.Root].Files[name], files[name]) {
			t.Error("resource changed", name)
		}
	}
}
