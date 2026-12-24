package verify

import (
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
)

func TestScopeHonorsPositionDirectory(t *testing.T) {
	db, root := fixture.NativeShop()
	v, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	for at, want := range map[string]string{".": "./...", "north": "./north"} {
		got, err := Targets(v, at)
		if err != nil || len(got) != 1 || got[0] != want {
			t.Fatal(at, got, err)
		}
	}
}

func TestLocalPackageInModuleRootHasOneVerificationScope(t *testing.T) {
	db, root := fixture.NativeShop()
	shop := db[root]
	shop.Slots[0].Dir = "."
	v, err := emit.Render(db, db.Put(shop))
	if err != nil {
		t.Fatal(err)
	}
	targets, err := Targets(v, "north")
	if err != nil || !matches(".", targets) || matches("rate", targets) {
		t.Fatal("one imported package selected unrelated modules", targets, err)
	}
}
