package emit

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/fixture"
)

func TestNativeCallsKnowTheirOrigin(t *testing.T) {
	db, root := fixture.NativeMinimal()
	view, err := Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	src := view.Files["north/zz_bubble.go"]
	if !src.Generated || src.Owner != "north" || !strings.Contains(string(src.Data), "example.org/shipping/rate") ||
		!strings.Contains(string(src.Data), ".Charge(") || !strings.Contains(string(src.Data), "quote(") {
		t.Fatalf("want calls to quote and the selected rate, got %s", src.Data)
	}
	if f := view.Files["north/fee.go"]; f.Generated || f.Name != "fee.go" || f.Owner != "north" {
		t.Errorf("lost source identity: %+v", f)
	}
}

func TestBadSourceRetainsPosition(t *testing.T) {
	db, root := fixture.NativeMinimal()
	shop := db[root]
	fee := db[shop.Slots[0].Ref]
	fee.Files = map[string][]byte{"fee.go": []byte("package shipping\nfunc quote(n int)(bool,error){return false,nil}\n")}
	choice, err := db.Select(root, "north", db.Put(fee))
	if err != nil {
		t.Fatal(err)
	}
	_, err = Render(db, choice)
	if err == nil || !strings.Contains(err.Error(), "north.Quote") || !strings.Contains(err.Error(), "bool") {
		t.Fatalf("want actual signature at north.Quote, got %v", err)
	}
}

func TestFileAndDirectoryAliasesAreRejectedBeforeBuilding(t *testing.T) {
	for _, names := range [][2]string{
		{"rates", "RATES/local.txt"},
		{"doc/South.txt", "DOC/North.txt"},
		{"docs/Ά.txt", "docs/ά.txt"},
		{"docs/Σ.txt", "docs/ς.txt"},
		{"north", "north/rule.txt"},
	} {
		db, root := fixture.NativeMinimal()
		app := db[root]
		for _, name := range names {
			app.Files[name] = []byte("rate")
		}
		if _, err := Render(db, db.Put(app)); err == nil || (!strings.Contains(err.Error(), "ambiguous") && !strings.Contains(err.Error(), "conflicts")) {
			t.Errorf("aliases %q should fail at planning: %v", names, err)
		}
	}
}

func TestAssetCannotDeclareInactiveOrNestedPortImplementations(t *testing.T) {
	for _, name := range []string{"_ignored.go", ".hidden.go", "testdata/fee.go", "lib/fee.go"} {
		db, root := fixture.NativeMinimal()
		shop := db[root]
		fee := db[shop.Slots[0].Ref]
		fee.Files = map[string][]byte{name: fee.Files["fee.go"]}
		shop.Slots[0].Ref = db.Put(fee)
		_, err := Render(db, db.Put(shop))
		if err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "north") {
			t.Errorf("port came from a file outside north: %s: %v", name, err)
		}
	}
}

func TestInactivePlatformDoesNotSatisfyFixedPort(t *testing.T) {
	db, root := fixture.NativeMinimal()
	shop := db[root]
	fee := db[shop.Slots[0].Ref]
	fee.Files = map[string][]byte{"fee_js.go": fee.Files["fee.go"], "fee.go": []byte("package shipping\n")}
	shop.Slots[0].Ref = db.Put(fee)
	_, err := Render(db, db.Put(shop))
	if err == nil || !strings.Contains(err.Error(), "north.Quote") {
		t.Fatal("inactive port", err)
	}
}
