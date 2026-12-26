package emit

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
)

func TestGoAliasAndSpacing(t *testing.T) {
	db := model.Catalog{}
	module := "example.org/parcels"
	orig := boundary.Port{ID: "Price", Dir: "give", Sig: "func(d.Order, d.Zone) int", Imports: map[string]string{"d": module + "/domain"}}
	use := orig
	use.Dir = "need"
	shared := db.Put(model.Bubble{ID: "domain", Go: "domain", Files: map[string][]byte{"type.go": []byte("package domain\ntype Order struct{N int};type Zone int;type Cart = Order;type Fresh Order")}})
	app := db.Put(model.Bubble{ID: "app", Go: "app", Ports: []boundary.Port{use}})
	makeOffer := func(port boundary.Port) string {
		return db.Put(model.Bubble{ID: "quote", Go: "quote", Ports: []boundary.Port{port}, Files: map[string][]byte{"price.go": []byte("package quote\nimport x \"example.org/parcels/domain\"\nfunc Price(order x.Order,zone x.Zone)int{return order.N}")}})
	}
	root := db.Put(model.Bubble{ID: "shop", Files: map[string][]byte{"go.mod": []byte("module " + module + "\n")}, Slots: []model.Slot{{ID: "domain", Ref: shared}, {ID: "shop", Ref: app}, {ID: "quote", Ref: makeOffer(orig)}}, Links: []model.Link{{Need: "shop.Price", Give: "quote.Price"}}})
	for _, tc := range []struct {
		arg string
		ok  bool
	}{{"d.Order,d.Zone", true}, {"d.Cart, d.Zone", true}, {"d.Fresh,d.Zone", false}} {
		port := orig
		port.Sig = "func(" + tc.arg + ") int"
		trial, err := db.Select(root, "quote", makeOffer(port))
		if err == nil {
			_, err = Render(db, trial)
		}
		if (err == nil) != tc.ok {
			t.Errorf("%s expected %t got %v", tc.arg, tc.ok, err)
		}
	}
}

func TestOnlyReferencesToThePrivateFunctionBypass(t *testing.T) {
	db, root := fixture.NativeMinimal()
	b := db[root]
	b.Bindings = []model.Binding{{ID: "guard", Target: "north.Quote", Timing: "run", Phase: "before", Check: "minimum/1"}}
	fee := db[b.Slots[0].Ref]
	fee.Ports[0].Impl = "price"
	fee.Files = map[string][]byte{"quote.go": []byte("package shipping\nfunc price(n int)(int,error){return Rate(n)}")}
	for _, tc := range []struct {
		text string
		ok   bool
	}{
		{"func F()int{price:=3;return price}", true},
		{"type item struct{price int};func F()int{return item{price:3}.price}", true},
		{"func F(price int) int{return price}", true},
		{"func F(n int)(int,error){return price(n)}", false},
		{"var another=price", false},
	} {
		fee.Files["other.go"] = []byte("package shipping\n" + tc.text)
		b.Slots[0].Ref = db.Put(fee)
		_, err := Render(db, db.Put(b))
		if (err == nil) != tc.ok || err != nil && !strings.Contains(err.Error(), "bypass") {
			t.Error(tc.text, err)
		}
	}
}

func TestDistinctOwnersWithSameName(t *testing.T) {
	p := &graph.Position{Path: "north"}
	v := View{}
	seen := map[string]bool{}
	for _, at := range []string{".", "regions", "channels"} {
		h := graph.Hook{Owner: &graph.Position{Path: at}, Binding: model.Binding{ID: "receipt", Target: "north.Quote"}}
		name, _ := v.attribute([]graph.Hook{h}, p, "example.org/shop/north", "Quote")
		if seen[name] || !strings.HasPrefix(name, "TestBEExternal_") {
			t.Fatal(name)
		}
		seen[name] = true
	}
}

func TestUnwiredTypeChangeNeedsHostProof(t *testing.T) {
	module := "sample.test"
	port := boundary.Port{ID: "Accept", Dir: "give", Sig: "func(d.Cart) error", Imports: map[string]string{"d": module + "/domain"}}
	idx := func(p boundary.Port) View {
		return View{Plan: policy.Plan{Root: &graph.Position{Bubble: model.Bubble{Ports: []boundary.Port{p}}, Path: "."}}, Module: module,
			Files: map[string]File{"domain/a.go": {Data: []byte("package domain\ntype Order int\ntype Cart = Order\ntype Different Order")}}}
	}
	for _, name := range []string{"Order", "Different", "Absent"} {
		next := port
		next.Sig = "func(d." + name + ") error"
		err := CheckTransition(idx(port), idx(next), map[string]string{".": "test"})
		if (err == nil) != (name == "Order") {
			t.Error(name, err)
		}
	}
}

func TestAliasTargetsRetainGoIdentity(t *testing.T) {
	db := model.Catalog{}
	module := "example.org/aliases"
	domain := db.Put(model.Bubble{ID: "domain", Go: "domain", Files: map[string][]byte{
		"types.go": []byte("package domain\ntype Count = int\ntype List = []int\ntype New int\n"),
	}})
	for _, tc := range []struct {
		old, new string
		ok       bool
	}{
		{"int", "d.Count", true}, {"d.Count", "int", true}, {"[]int", "d.List", true},
		{"d.New", "int", false}, {"[]d.New", "d.List", false}, {"[]byte", "[]uint8", true},
		{"rune", "int32", true}, {"d.Count", "int,int", false},
	} {
		port := func(x string) boundary.Port {
			p := boundary.Port{ID: "Price", Dir: "give", Sig: "func(" + x + ") int"}
			if strings.Contains(x, "d.") {
				p.Imports = map[string]string{"d": module + "/domain"}
			}
			return p
		}
		consumer := port(tc.old)
		consumer.Dir = "need"
		app := db.Put(model.Bubble{ID: "app", Go: "app", Ports: []boundary.Port{consumer}})
		offer := func(x string) string {
			source := "package lib\n"
			if strings.Contains(x, "d.") {
				source += "import d \"" + module + "/domain\"\n"
			}
			source += "func Price(" + x + ") int{return 1}"
			return db.Put(model.Bubble{ID: "lib", Go: "lib", Ports: []boundary.Port{port(x)}, Files: map[string][]byte{"calc.go": []byte(source)}})
		}
		root := db.Put(model.Bubble{ID: "start", Files: map[string][]byte{"go.mod": []byte("module " + module + "\n")},
			Slots: []model.Slot{{ID: "domain", Ref: domain}, {ID: "app", Ref: app}, {ID: "lib", Ref: offer(tc.old)}},
			Links: []model.Link{{Need: "app.Price", Give: "lib.Price"}}})
		old, err := Render(db, root)
		if err != nil {
			t.Fatal(err)
		}
		fresh := offer(tc.new)
		next, err := db.Select(root, "lib", fresh)
		if err == nil {
			var v View
			v, err = Render(db, next)
			if err == nil {
				err = CheckTransition(old, v, map[string]string{"lib": fresh})
			}
		}
		if (err == nil) != tc.ok {
			t.Errorf("%s → %s: want %t, got %v", tc.old, tc.new, tc.ok, err)
		}
	}
}

func TestUnresolvedAliasesCannotProveAnUnwiredTransition(t *testing.T) {
	module := "example.org/aliases"
	v := View{Module: module, Files: map[string]File{"domain/type.go": {Data: []byte(
		"package domain\nimport (\"time\";\"bytes\")\ntype Start = time.Time\ntype End = bytes.Buffer\n")}}}
	u := universe{view: v}
	for _, prefix := range []string{"", "[]", "*"} {
		a := boundary.Port{Sig: "func(" + prefix + "d.Start)", Imports: map[string]string{"d": module + "/domain"}}
		b := a
		b.Sig = "func(" + prefix + "d.End)"
		if err := u.same("unwired", a, b, nil); err == nil {
			t.Error("accepted unknown alias pair", prefix)
		}
	}
}

func TestTransitionUsesBothOriginalAndIncomingTypes(t *testing.T) {
	const module = "example.org/transition"
	port := boundary.Port{ID: "Pay", Dir: "give", Sig: "func(d.Invoice) error", Imports: map[string]string{"d": module + "/domain"}}
	makeView := func(aliases string, p boundary.Port) View {
		return View{Plan: policy.Plan{Root: &graph.Position{Bubble: model.Bubble{Ports: []boundary.Port{p}}, Path: "."}}, Module: module,
			Files: map[string]File{"domain/types.go": {Data: []byte("package domain\ntype Order struct{N int}\ntype New Order\n" + aliases)}}}
	}
	original := makeView("type Invoice = Order", port)
	changed := makeView("type Invoice = New", port)
	selected := map[string]string{".": "candidate"}
	if err := CheckTransition(original, changed, selected); err == nil || !strings.Contains(err.Error(), "Order") || !strings.Contains(err.Error(), "New") {
		t.Errorf("same spelling but changed alias target: %v", err)
	}
	port.Sig = "func(d.Order) error"
	if err := CheckTransition(original, makeView("", port), selected); err != nil {
		t.Errorf("old alias belongs to old module: %v", err)
	}
}

func TestOfferMayReturnItsOwnNamedType(t *testing.T) {
	db := model.Catalog{}
	offer := boundary.Port{ID: "Parse", Dir: "give", Sig: "func() Report"}
	src := []byte("package parse\ntype Report struct{ N int }\ntype Other Report\nfunc Parse() Report { return Report{} }\n")
	parser := db.Put(model.Bubble{ID: "parse", Go: "parse", Ports: []boundary.Port{offer}, Files: map[string][]byte{"parse.go": src}})
	for _, tc := range []struct {
		name string
		ok   bool
	}{{"Report", true}, {"Other", false}, {"Absent", false}} {
		need := boundary.Port{ID: "Parse", Dir: "need", Sig: "func() p." + tc.name, Imports: map[string]string{"p": "example.org/test/parse"}}
		use := db.Put(model.Bubble{ID: "use", Go: "use", Ports: []boundary.Port{need}})
		ref := db.Put(model.Bubble{ID: "app", Files: map[string][]byte{"go.mod": []byte("module example.org/test\n")}, Slots: []model.Slot{{ID: "parse", Ref: parser}, {ID: "use", Ref: use}}, Links: []model.Link{{Need: "use.Parse", Give: "parse.Parse"}}})
		if _, err := Render(db, ref); (err == nil) != tc.ok || err != nil && !strings.Contains(err.Error(), "use.Parse -> parse.Parse") {
			t.Errorf("%s: expected accepted=%t, got %v", tc.name, tc.ok, err)
		}
	}
}
