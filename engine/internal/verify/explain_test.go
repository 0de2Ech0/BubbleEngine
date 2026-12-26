package verify

import (
	"slices"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
)

func TestExplainProductionPathStopsAtDependencyTests(t *testing.T) {
	root := "example.org/four"
	index := func(v emit.View) Index {
		t.Helper()
		idx, err := Analyze(v)
		if err != nil {
			t.Fatal(err)
		}
		return idx
	}
	prior := four("6", true)
	a := index(prior)
	candidate := four("7", true)
	candidate.Files["cart/stock_test.go"] = emit.File{Owner: ".", Data: []byte("package cart\nimport \"os\"\n")}
	b := index(candidate)
	changes := inputChanges(a, b, root)
	want := []string{root, root + "/cart", root + "/price"}
	if len(changes) != 1 || changes[0].Kind != "production" || !slices.Equal(changes[0].Via, want) {
		t.Fatal("root test imports cart, only price.go should propagate", changes)
	}
	file := changes[0].Files[0]
	if file.Name != "price/price.go" || file.Before != model.Digest(prior.Files[file.Name].Data) || file.After != model.Digest(candidate.Files[file.Name].Data) {
		t.Fatal(file)
	}
	if unstable(b, root) != "" || unstable(b, root+"/cart") == "" {
		t.Fatal("cart's test leaked into its caller")
	}
	candidate.Files["price/io.go"] = emit.File{Owner: ".", Data: []byte("package price\nimport \"os\"\n")}
	b = index(candidate)
	pkg, dep := untracked(b, root)
	if dep != "os" || !slices.Equal(importPath(b, root, pkg), want) {
		t.Fatal(pkg, dep)
	}
	removed := inputChanges(a, index(four("6", false)), root)
	if !slices.ContainsFunc(removed, func(d InputDelta) bool {
		return d.Side == "baseline" && d.Kind == "removed dependency" && slices.Equal(d.Via, want)
	}) {
		t.Fatal(removed)
	}
}

func TestExplainProofDoesNotPromoteStaleOrIncompleteEvents(t *testing.T) {
	db, ref := fixture.NativeMinimal()
	v, err := emit.Render(db, ref)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := Analyze(v)
	if err != nil {
		t.Fatal(err)
	}
	plan := func() *Plan {
		t.Helper()
		p, err := Prepare(v, idx, Environment{ID: "host"}, Options{Scope: []string{"."}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	pkg := "example.org/shipping/north"
	key := testKey(idx.Units[pkg], "host", "all")
	for _, tc := range []struct {
		raw  []byte
		why  string
		held bool
	}{
		{nil, "absent", false},
		{[]byte("broken"), "unreadable record", false},
		{pack("older", nil), "different inputs", false},
		{pack(key, []byte("truncated")), "invalid or incomplete events", true},
		{pack(key, []byte("{\"Package\":\""+pkg+"\",\"Action\":\"skip\"}\n")), "reused", true},
	} {
		held := map[string][]byte{pkg: tc.raw}
		old := model.Digest(model.Encode(held))
		e := plan().Explain(held, &idx)
		plain := plan().Forecast(held)
		r := e.Packages[pkg]
		if old != model.Digest(model.Encode(held)) || !slices.Equal(model.Encode(plain), model.Encode(e.Forecast)) ||
			r.Evidence != tc.why || r.PreviousKeyHeld != tc.held || len(r.Changes) != 0 {
			t.Fatal(tc.why, e)
		}
	}
}

func TestExplainIncludesSharedAndEmbeddedBytes(t *testing.T) {
	old, next := four("1", false), four("1", false)
	for _, v := range []emit.View{old, next} {
		v.Files["cart/embed.go"] = emit.File{Owner: ".", Data: []byte("package cart\nimport _ \"embed\"\n")}
	}
	next.Files["cart/a b.txt"] = emit.File{Owner: ".", Data: []byte("value")}
	next.Files["go.sum"] = emit.File{Owner: "."}
	a, err := Analyze(old)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Analyze(next)
	if err != nil {
		t.Fatal(err)
	}
	if got := changedFiles(a.shared, b.shared); len(got) != 1 || got[0].Name != "go.sum" || got[0].Before != "" {
		t.Fatal(got)
	}
	if got := inputChanges(a, b, "example.org/four/cart"); len(got) != 1 || got[0].Files[0].Name != "cart/a b.txt" {
		t.Fatal(got)
	}
}
