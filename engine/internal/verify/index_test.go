package verify

import (
	"example.org/bubbleengine/internal/emit"
	"slices"
	"testing"
)

func four(unit string, rootImport bool) emit.View {
	v := emit.View{Module: "example.org/four", Files: map[string]emit.File{}}
	data := map[string]string{
		"go.mod":         "module example.org/four\n\ngo 1.27.5\n",
		"root.go":        "package root",
		"root_test.go":   "package root\n",
		"cart/cart.go":   "package cart\nimport \"example.org/four/price\"\n",
		"price/price.go": "package price\nconst Unit=" + unit + "\n",
		"stock/stock.go": "package stock",
	}
	if rootImport {
		data["root_test.go"] += "import \"example.org/four/cart\"\n"
	}
	for name, src := range data {
		v.Files[name] = emit.File{Name: name, Owner: ".", Data: []byte(src)}
	}
	return v
}
func TestImpactIncludesAddedAndRemovedTestEdges(t *testing.T) {
	root := "example.org/four"
	before, err := Analyze(four("6", true))
	if err != nil {
		t.Fatal(err)
	}
	changed, err := Analyze(four("7", true))
	if err != nil {
		t.Fatal(err)
	}
	without, err := Analyze(four("7", false))
	if err != nil {
		t.Fatal(err)
	}
	if got := Impact(before, changed); !slices.Equal(got, []string{root, root + "/cart", root + "/price"}) {
		t.Fatal(got)
	}
	for _, got := range [][]string{Impact(changed, without), Impact(without, changed)} {
		if !slices.Equal(got, []string{root}) {
			t.Fatal("test import", got)
		}
	}
	if !slices.Contains(changed.Units[root].Closure, root+"/price") {
		t.Fatal(changed)
	}
	extra := four("7", true)
	extra.Files["price/price_test.go"] = emit.File{Owner: ".", Data: []byte("package price\n")}
	testOnly, err := Analyze(extra)
	if err != nil {
		t.Fatal(err)
	}
	if got := Impact(changed, testOnly); !slices.Equal(got, []string{root + "/price"}) {
		t.Fatal("tests are not exported", got)
	}
}

func TestEmbedAcrossNestedPackage(t *testing.T) {
	root := "example.org/four"
	for _, mode := range []string{"live", "test"} {
		makeIndex := func(value string) Index {
			v := four("6", false)
			source := "root.go"
			if mode == "test" {
				source = "root_test.go"
			}
			v.Files[source] = emit.File{Owner: ".", Data: []byte("package root\nimport _ \"embed\"\n//go:embed stock/stock_test.go\nvar note string\n")}
			v.Files["stock/stock_test.go"] = emit.File{Owner: ".", Data: []byte("package stock\n// " + value + "\n")}
			v.Files["cart/cart.go"] = emit.File{Owner: ".", Data: []byte("package cart\nimport _ \"example.org/four\"\n")}
			idx, err := Analyze(v)
			if err != nil {
				t.Fatal(err)
			}
			return idx
		}
		a, b := makeIndex("a"), makeIndex("b")
		want := []string{root, root + "/stock"}
		if mode == "live" {
			want = []string{root, root + "/cart", root + "/stock"}
		}
		if got := Impact(a, b); !slices.Equal(got, want) || (a.Build != b.Build) != (mode == "live") {
			t.Errorf("%s: affected %v, build changed %v", mode, got, a.Build != b.Build)
		}
	}
}

func TestPlatformSpecificTestIsNotAnObligationOnOtherTargets(t *testing.T) {
	v := four("7", false)
	v.Files["root_js_test.go"] = emit.File{Owner: ".", Data: []byte("package root\nimport (\n\"testing\"\n\"example.org/four/cart\"\n)\nfunc TestOther(t *testing.T){t.Fatal()}\n")}
	index, err := Analyze(v)
	if err != nil {
		t.Fatal(err)
	}
	u := index.Units[v.Module]
	if len(u.TestImports) != 0 || len(u.TestFiles) != 1 || len(u.Closure) != 1 {
		t.Fatalf("inactive input changed obligations: %+v", u)
	}
}
