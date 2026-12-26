package verify

import (
	"context"
	"errors"
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
	"slices"
	"testing"
)

func TestEvidenceChecksInputsAndRawTestEvents(t *testing.T) {
	v := four("6", true)
	v.Files["stock/stock_test.go"] = emit.File{Owner: ".", Data: []byte("package stock\nimport \"testing\"\nfunc TestTotal(t *testing.T){}")}
	idx, err := Analyze(v)
	if err != nil {
		t.Fatal(err)
	}
	pkg := "example.org/four/stock"
	req, err := requirements(v, idx, pkg, "all")
	if err != nil || !slices.Equal(req, []string{pkg + "::TestTotal"}) {
		t.Fatal(req, err)
	}
	key := testKey(idx.Units[pkg], "go-a", "all")
	other := testKey(idx.Units[pkg], "go-b", "all")
	if key == other || key == testKey(idx.Units[pkg], "go-a", "external") {
		t.Fatal("aliased conditions")
	}
	raw := []byte("{\"Package\":\"" + pkg + "\",\"Action\":\"run\",\"Test\":\"TestTotal\"}\n" +
		"{\"Package\":\"" + pkg + "\",\"Action\":\"pass\",\"Test\":\"TestTotal\"}\n" +
		"{\"Package\":\"" + pkg + "\",\"Action\":\"pass\"}\n")
	proof := pack(key, raw)
	if _, ok := replay(proof, key, pkg, req); !ok {
		t.Fatal("missing valid evidence")
	}
	if _, ok := replay(proof, key, "example.org/four", []string{"example.org/four::TestTotal"}); ok {
		t.Fatal("wrong owner")
	}
	if _, ok := replay(proof, other, pkg, req); ok {
		t.Fatal("toolchain drift")
	}
	if _, ok := replay(pack(key, []byte("{\"Package\":\""+pkg+"\",\"Action\":\"pass\"}\n")), key, pkg, req); ok {
		t.Fatal("missing individual event")
	}
	if _, ok := replay(pack(key, raw[:len(raw)/2]), key, pkg, req); ok {
		t.Fatal("truncated")
	}
}

func TestUnknownExternalEffectsPreventReuse(t *testing.T) {
	v := four("6", true)
	v.Files["price/io.go"] = emit.File{Owner: ".", Data: []byte("package price\nimport \"os\"\n")}
	idx, err := Analyze(v)
	if err != nil {
		t.Fatal(err)
	}
	if unstable(idx, "example.org/four") == "" || unstable(idx, "example.org/four/stock") != "" {
		t.Fatal("effect propagation")
	}
}

func TestParserCanReadOutsideTheVerifiedFiles(t *testing.T) {
	v := four("6", true)
	v.Files["price/schema.go"] = emit.File{Owner: ".", Data: []byte("package price\nimport \"go/parser\"\nvar parse = parser.ParseFile\n")}
	idx, err := Analyze(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"example.org/four", "example.org/four/price", "example.org/four/cart"} {
		if unstable(idx, id) == "" {
			t.Errorf("%s may read a file by name through go/parser", id)
		}
	}
	if unstable(idx, "example.org/four/stock") != "" {
		t.Fatal("unrelated stock should stay reusable")
	}
}

func TestHotPlanAndForcedRecheck(t *testing.T) {
	db, root := fixture.NativeMinimal()
	v, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := Analyze(v)
	if err != nil {
		t.Fatal(err)
	}
	e := Environment{ID: "same"}
	makePlan := func(force bool) *Plan {
		p, err := Prepare(v, idx, e, Options{Scope: []string{"."}, Force: force})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := makePlan(false)
	keys := first.Decide(nil)
	if len(keys) != 3 {
		t.Fatal(keys)
	}
	held := map[string][]byte{}
	for id, d := range first.Report.Units {
		held[id] = pack(d.Inputs, []byte("{\"Package\":\""+id+"\",\"Action\":\"skip\"}\n"))
	}
	held[buildID] = pack(first.buildKey, []byte(buildSuccess))
	hit := makePlan(false)
	if got := hit.Decide(held); len(got) != 0 || hit.Report.Build != "reused" || len(hit.Report.Unconfigured) != 2 || len(hit.Report.Passed) > 0 {
		t.Fatal(got, hit.Report)
	}
	forced := makePlan(true)
	if got := forced.Decide(held); len(got) != 3 || forced.Report.Build != "required" {
		t.Fatal(got)
	}
	delete(held, "example.org/shipping/rate")
	if got := makePlan(false).Decide(held); !slices.Equal(got, []string{"example.org/shipping/rate"}) {
		t.Fatal(got)
	}
}

func TestCancelledPlanCannotIssueAnyEvidence(t *testing.T) {
	db, root := fixture.NativeMinimal()
	v, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := Analyze(v)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Prepare(v, idx, Environment{ID: "go"}, Options{Scope: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	p.Decide(nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	proofs, err := p.Execute(ctx)
	if !errors.Is(err, context.Canceled) || len(proofs) > 0 || len(p.Report.Blocked) == 0 || len(p.Report.Processes) != 0 {
		t.Fatal(err, p.Report)
	}
}

func TestExternalOnlyDoesNotApproveInternalClaims(t *testing.T) {
	db, root := fixture.NativeMinimal()
	b := db[root]
	ship := db[b.Slots[0].Ref]
	rule := model.Binding{ID: "price", Timing: "test", Check: "equal/1", Target: "self.Quote", Share: true}
	ship.Bindings = []model.Binding{rule}
	b.Slots[0].Ref = db.Put(ship)
	rule.Target = "north.Quote"
	b.Bindings = []model.Binding{rule}
	v, err := emit.Render(db, db.Put(b))
	if err != nil {
		t.Fatal(err)
	}
	idx, err := Analyze(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"external", "internal", "all"} {
		p, err := Prepare(v, idx, Environment{}, Options{Scope: []string{"."}, Mode: mode})
		if err != nil || len(p.Report.Required) != 1 {
			t.Fatal(err, mode, p.Report.Required)
		}
		p.Report.Passed = slices.Clone(p.Report.Required)
		p.assignClaims()
		if len(p.Report.Claims) != 2 {
			t.Fatal(p.Report.Claims)
		}
		for _, claim := range p.Report.Claims {
			if (claim.Scope == mode || mode == "all") != (claim.Result == "pass") {
				t.Fatal(mode, claim)
			}
		}
	}
}

func TestMainAsOrdinaryTestOrPackageRunner(t *testing.T) {
	const pkg = "example.org/four/stock"
	for _, arg := range []string{"t *testing.T", "*alias.T", "m *testing.M", "*M"} {
		v := four("6", true)
		src := "package stock\nfunc TestMain(" + arg + "){}"
		v.Files["stock/stock_test.go"] = emit.File{Owner: ".", Data: []byte(src)}
		idx, err := Analyze(v)
		if err != nil {
			t.Fatal(err)
		}
		got, err := requirements(v, idx, pkg, "all")
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		if arg[len(arg)-1] == 'T' {
			want = []string{pkg + "::TestMain"}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s produced %v, want %v", arg, got, want)
		}
	}
}
