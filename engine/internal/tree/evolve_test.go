package tree

import (
	"bytes"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
)

func TestCompositeKeepsTheCallerAndForwardsTheRate(t *testing.T) {
	db, root := fixture.NativeMinimal()
	before, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	goFee := before.Root.Children["north"]
	ports := append([]boundary.Port(nil), goFee.Ports...)
	ports[0].Impl = ""
	composite := model.Bubble{ID: "shipping", Ports: ports, Slots: []model.Slot{{ID: "inner", Ref: goFee.Ref}},
		Links: []model.Link{{Need: "self.Quote", Give: "inner.Quote"}, {Need: "inner.Rate", Give: "self.Rate"}}}
	candidate, err := db.Select(root, "north", db.Put(composite))
	if err != nil {
		t.Fatal(err)
	}
	after, err := emit.Render(db, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before.Files["rate/rate.go"].Data, after.Files["rate/rate.go"].Data) {
		t.Fatal("rate changed")
	}
	body := string(after.Files["north/inner/zz_bubble.go"].Data)
	if !strings.Contains(body, "example.org/shipping/rate") || strings.Contains(body, "example.org/shipping/north") {
		t.Fatalf("did not resolve through the outer boundary: %s", body)
	}
	dir := t.TempDir()
	if err := WriteTree(dir, after); err != nil {
		t.Fatal(err)
	}
	editFile(t, dir, "north/inner/fee.go", append([]byte("// revised\n"), goFee.Files["fee.go"]...))
	d, err := ReadTree(dir, after, "north", db)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Changed) != 1 || d.Ref == after.Root.Children["north"].Ref || d.Asset.Slots[0].Ref == goFee.Ref {
		t.Fatalf("missing descendant edit %+v", d)
	}
	if got, err := db.At(candidate, "north/inner"); err != nil || got != goFee.Ref {
		t.Fatal("mutated baseline")
	}
}

func TestDraftAdditionsAreExplicitAndScoped(t *testing.T) {
	db, root := fixture.NativeMinimal()
	v, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := WriteTree(dir, v); err != nil {
		t.Fatal(err)
	}
	editFile(t, dir, "rate/more.go", []byte("package rate\n"))
	editFile(t, dir, "north/notes.txt", []byte("private"))
	changes, err := Changes(dir, v)
	if err != nil || strings.Join(changes.Untracked, ",") != "north/notes.txt,rate/more.go" {
		t.Fatal(changes, err)
	}
	d, err := ReadTree(dir, v, ".", db)
	if err != nil || d.Ref != root {
		t.Fatal(d, err)
	}
	next, err := ReadSelection(dir, v, ".", db, true, []string{"rate:more.go"})
	if err != nil || next.Ref == root || strings.Join(next.Changed, ",") != "rate/more.go" {
		t.Fatal(next, err)
	}
	r, err := db.At(next.Ref, "rate")
	if err != nil || string(db[r].Files["more.go"]) != "package rate\n" {
		t.Fatal(r, err)
	}
	if got, _ := db.At(next.Ref, "north"); got != v.Root.Children["north"].Ref {
		t.Fatal("included private notes")
	}
	for _, bad := range []string{"rate:rate.go", "north:zz_bubble.go", "rate:../north/notes.txt", "none:source.go", "rate:missing.go", "rate", ".:north/zz_bubble.go", "rate:MORE.go"} {
		if _, err := ReadSelection(dir, v, ".", db, true, []string{bad}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	for _, scope := range []struct {
		at  string
		all bool
	}{{".", false}, {"north", true}} {
		if _, err := ReadSelection(dir, v, scope.at, db, scope.all, []string{"rate:more.go"}); err == nil {
			t.Error("scope escaped", scope)
		}
	}
}
