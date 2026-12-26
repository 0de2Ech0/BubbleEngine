package emit

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
)

func TestMountedModuleSumsStayWithLibrary(t *testing.T) {
	for _, sum := range []string{"", "old dependency\n"} {
		db := model.Catalog{}
		lib := db.Put(model.Bubble{ID: "lib", Go: "lib", Files: map[string][]byte{
			"go.mod": []byte("module example.org/lib\n"), "go.sum": []byte(sum),
			"lib.go": []byte("package lib\n"), "testdata/go.sum": []byte("fixture"),
		}})
		host := db.Put(model.Bubble{ID: "host", Files: map[string][]byte{
			"go.mod": []byte("module example.org/host\n"), "go.sum": []byte("host"),
		}, Targets: []model.Target{{Name: "item", Slot: "part"}}, Slots: []model.Slot{{ID: "part", Ref: lib}}})
		v, err := Render(db, host)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"part/go.mod", "part/go.sum"} {
			if _, exists := v.Files[name]; exists {
				t.Errorf("mounted %q as %s", sum, name)
			}
		}
		if string(v.Files["go.sum"].Data) != "host" || string(v.Files["part/testdata/go.sum"].Data) != "fixture" {
			t.Fatal("lost the host checksum file or an ordinary fixture")
		}
		alone, err := Render(db, lib)
		if err != nil {
			t.Fatal(err)
		}
		// Old archives must reproduce their exact original file inventory.
		legacy, err := Projection("go-docs-v2").RenderFor(db, host, Host)
		if err != nil {
			t.Fatal(err)
		}
		for name, files := range map[string]map[string]File{"go.sum": alone.Files, "part/go.sum": legacy.Files} {
			if f, ok := files[name]; !ok || string(f.Data) != sum {
				t.Errorf("%s: missing or changed %q", name, sum)
			}
		}
	}
}

func TestLogicalTargetsAreIndependentOfThePackingHost(t *testing.T) {
	db, ref := fixture.NativeMinimal()
	shop := db[ref]
	lib := db.Put(model.Bubble{ID: "kit", Go: "kit", Files: map[string][]byte{"kit_linux.go": []byte("package kit\nconst Size=1\n")}})
	shop.Slots = append(shop.Slots, model.Slot{ID: "kit", Ref: lib})
	fee := db[shop.Slots[0].Ref]
	fee.Files = map[string][]byte{"fee.go": fee.Files["fee.go"], "x_linux.go": []byte("package shipping\nimport \"example.org/shipping/kit\"\nvar _ = kit.Size\n")}
	shop.Slots[0].Ref = db.Put(fee)
	source := db.Put(shop)
	var want string
	for _, os := range []Target{"linux/amd64", "windows/amd64"} {
		current, err := RenderFor(db, source, os)
		if err != nil {
			t.Fatal(err)
		}
		packed, err := Pack(db, current)
		if err != nil || want != "" && packed != want {
			t.Errorf("%s: got %s want %s: %v", os, packed, want, err)
			continue
		}
		want = packed
		v, err := RenderFor(db, packed, os)
		if err != nil || string(v.Files["north/x_linux.go"].Data) != string(fee.Files["x_linux.go"]) {
			t.Fatal(os, err)
		}
		for _, old := range []Projection{NativeOnly, AdjacentDocs} {
			if _, err := old.RenderFor(db, packed, os); err == nil {
				t.Fatal("logical imports under legacy export", old)
			}
		}
	}
}

func TestNestedObserversFollowTheirOwnPackage(t *testing.T) {
	db, ref := fixture.NativeMinimal()
	shop := db[ref]
	observe := db.Put(model.Bubble{ID: "audit", Go: "audit", Files: map[string][]byte{
		"audit.go": []byte("package audit\nimport d \"example.org/shipping/internal/domain\"\nfunc Observe(int,string,string){_ = d.Price(1)}\n"),
	}})
	lib := db.Put(model.Bubble{ID: "domain", Go: "domain", Files: map[string][]byte{"d.go": []byte("package domain\ntype Price int\n")}})
	shop.Slots = append(shop.Slots, model.Slot{ID: "domain", Dir: "internal/domain", Ref: lib})
	shop.Bindings = []model.Binding{{ID: "audit", Timing: "run", Phase: "before", Target: "north.Quote", Probe: observe, Check: "observe/1"}}
	v, err := Render(db, db.Put(shop))
	if err != nil {
		t.Fatal(err)
	}
	packed, err := Pack(db, v)
	if err != nil {
		t.Fatal(err)
	}
	host := db.Put(model.Bubble{ID: "host", Files: map[string][]byte{"go.mod": []byte("module example.org/host\n")}, Slots: []model.Slot{{ID: "one", Ref: packed}, {ID: "two", Ref: packed}}})
	mounted, err := Render(db, host)
	if err != nil {
		t.Fatal(err)
	}
	if len(mounted.Probes) != 2 {
		t.Fatalf("expected 2 probe occurrences, got %d", len(mounted.Probes))
	}
	// When the outer project itself migrates later, nested deployments
	// already have a complete namespace. Retain both child selections.
	upgraded, err := Pack(db, mounted)
	if err != nil {
		t.Fatal("cannot pack host of packaged children", err)
	}
	outer, err := Render(db, upgraded)
	if err != nil {
		t.Fatal(err)
	}
	for _, side := range []string{"one", "two"} {
		if outer.Root.Children[side].Ref != packed {
			t.Fatal("repacked a nested namespace", side)
		}
	}
	for _, side := range []string{"one", "two"} {
		binding := mounted.Root.Children[side].Children["north"].Hooks[0]
		probe := binding.ProbeAt
		if probe.Ref != db[packed].Bindings[0].Probe || !strings.HasPrefix(probe.Dir, side+"/internal/observations/") ||
			!strings.Contains(string(mounted.Files[probe.Dir+"/audit.go"].Data), `"example.org/host/`+side+`/internal/domain"`) ||
			!strings.Contains(string(mounted.Files[side+"/north/zz_bubble.go"].Data), `"example.org/host/`+probe.Dir+`"`) {
			t.Fatalf("probe selected neighbor %s %s", side, probe.Dir)
		}
	}
}

func TestPackingRejectsMixedRuleParameters(t *testing.T) {
	db, ref := fixture.NativeMinimal()
	shop := db[ref]
	rule := db.Put(model.Bubble{ID: "rule", Assertions: []model.Assertion{{
		Version: 1, For: model.Fact{"kind": "position", "at": "$item"},
		Forbid: model.Fact{"kind": "dependency", "path": "$item", "at": "=at"},
	}}})
	shop.Bindings = []model.Binding{{ID: "no", Target: "self", Timing: "architecture", Check: rule, With: map[string]string{"item": "example.org/shipping/rate"}}}
	v, err := Render(db, db.Put(shop))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Pack(db, v); err == nil || !strings.Contains(err.Error(), "item") {
		t.Fatal("name reused as path and position", err)
	}
}
