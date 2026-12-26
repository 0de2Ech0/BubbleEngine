package emit

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

func TestExactGoWiring(t *testing.T) {
	db := model.Catalog{}
	port := boundary.Port{ID: "Quote", Dir: "give", Sig: "func(x.Order, []x.Zone) (x.Charge, x.Breakdown, error)", Imports: map[string]string{"x": "example.org/shop/prices"}}
	ask := port
	ask.Dir = "need"
	ask.Imports = map[string]string{"d": "example.org/shop/prices"}
	ask.Sig = strings.ReplaceAll(port.Sig, "x.", "d.")
	caller := model.Bubble{ID: "orders", Go: "orders", Ports: []boundary.Port{ask}}
	impl := model.Bubble{ID: "provider", Go: "provider", Ports: []boundary.Port{port}, Files: map[string][]byte{
		"price.go": []byte("package provider\nimport native \"example.org/shop/prices\"\nfunc Quote(o native.Order,z []native.Zone)(native.Charge,native.Breakdown,error){panic(0)}"),
	}}
	defs := model.Bubble{ID: "prices", Go: "prices", Files: map[string][]byte{"types.go": []byte("package prices\ntype Order struct{};type Zone string;type Charge int;type Breakdown []Charge")}}
	trial := func() (View, error) {
		return Render(db, db.Put(model.Bubble{ID: "shop", Files: map[string][]byte{"go.mod": []byte("module example.org/shop\n")},
			Slots: []model.Slot{{ID: "prices", Ref: db.Put(defs)}, {ID: "supply", Ref: db.Put(impl)}, {ID: "use", Ref: db.Put(caller)}},
			Links: []model.Link{{Need: "use.Quote", Give: "supply.Quote"}}}))
	}
	v, err := trial()
	if err != nil {
		t.Fatal(err)
	}
	gen := string(v.Files["use/zz_bubble.go"].Data)
	for _, want := range []string{"example.org/shop/prices", "func Quote(", "[]dep", "return dep1.Quote(a0, a1)"} {
		if !strings.Contains(gen, want) {
			t.Fatal(want, gen)
		}
	}
	caller.Ports[0].Imports = map[string]string{"d": "example.org/other/prices"}
	if _, err := trial(); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatal("different named packages", err)
	}
	for _, sig := range []string{"func(d.private) error", "func(T)", "func(map[string]any)", "func(...int)", "func(d.Order) int;func X()", "func(fn func())"} {
		if _, err := (&goFile{}).signature(boundary.Port{Sig: sig, Imports: ask.Imports}); err == nil {
			t.Error("unsupported", sig)
		}
	}
}

func TestDirectForwardPreservesReturnChannels(t *testing.T) {
	for _, sig := range []string{"func([]int) error", "func() bool", "func(string)", "func(int, int) (int, int)"} {
		f := goFile{pkg: "service"}
		err := f.forward(&graph.Position{}, boundary.Port{ID: "Price", Sig: sig}, "price")
		if err != nil {
			t.Fatal(sig, err)
		}
		src, err := f.bytes()
		if err != nil || !strings.Contains(string(src), "price(") {
			t.Fatalf("%s: %s %v", sig, src, err)
		}
	}
}
