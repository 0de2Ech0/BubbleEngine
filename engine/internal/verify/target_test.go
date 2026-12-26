package verify

import (
	"context"
	"slices"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
)

func TestTargetFollowsFilesDeclarationsTestsAndExecution(t *testing.T) {
	db, root := fixture.NativeMinimal()
	shop := db[root]
	price := db[shop.Slots[1].Ref]
	price.Files = map[string][]byte{
		"common.go":         []byte("package rate\nfunc Free(n int)(bool,error){return n>0,nil}\n"),
		"price_windows.go":  []byte("package rate\nfunc Charge(n int)(int,error){return n+7,nil}\n"),
		"price_linux.go":    []byte("package rate\nfunc Charge(n int)(int,error){return n+5,nil}\n"),
		"a_linux_test.go":   []byte("package rate\nimport \"testing\"\nfunc TestLinux(t *testing.T){}\n"),
		"a_windows_test.go": []byte("package rate\nimport \"testing\"\nfunc TestWindows(t *testing.T){}\n"),
	}
	shop.Slots[1].Ref = db.Put(price)
	ref := db.Put(shop)
	win, lin := emit.Target("windows/amd64"), emit.Target("linux/amd64")
	winView, err := emit.RenderFor(db, ref, win)
	if err != nil {
		t.Fatal(err)
	}
	linView, err := emit.RenderFor(db, ref, lin)
	if err != nil {
		t.Fatal(err)
	}
	wi, err := Analyze(winView)
	if err != nil {
		t.Fatal(err)
	}
	li, err := Analyze(linView)
	if err != nil {
		t.Fatal(err)
	}
	if wi.Build == li.Build {
		t.Fatal("different production files shared a build")
	}
	opts := Options{Scope: []string{"."}}
	if _, err := Prepare(winView, li, Environment{Platform: string(win)}, opts); err == nil {
		t.Fatal("mixed index")
	}
	if _, err := Prepare(winView, wi, Environment{Platform: string(lin)}, opts); err == nil {
		t.Fatal("mixed tools")
	}
	for _, tc := range []struct {
		v    emit.View
		i    Index
		want string
	}{{winView, wi, "TestWindows"}, {linView, li, "TestLinux"}} {
		p, err := Prepare(tc.v, tc.i, Environment{Platform: string(tc.v.Target)}, opts)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(p.Report.Required, []string{"example.org/shipping/rate::" + tc.want}) {
			t.Fatal(p.Report.Required)
		}
		if tc.v.Target != emit.Host {
			p.Decide(nil)
			proofs, err := p.Execute(context.Background())
			if err == nil || !strings.Contains(err.Error(), "execution host") || len(proofs)+len(p.Report.Processes) > 0 {
				t.Fatal(err, p.Report)
			}
		}
	}
	price.Files["price_linux.go"] = []byte("package rate\nfunc Charge(n int)(int,error){return n+6,nil}\n")
	shop.Slots[1].Ref = db.Put(price)
	changed := db.Put(shop)
	for _, tc := range []struct {
		target  emit.Target
		prior   Index
		rebuild bool
	}{{win, wi, false}, {lin, li, true}} {
		v, err := emit.RenderFor(db, changed, tc.target)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Analyze(v)
		if err != nil || (got.Build != tc.prior.Build) != tc.rebuild {
			t.Fatal(tc.target, got.Build, tc.prior.Build, err)
		}
	}
	price.Files["price_linux.go"] = []byte("package rate\nfunc Charge(n bool)(int,error){return 5,nil}\n")
	shop.Slots[1].Ref = db.Put(price)
	bad := db.Put(shop)
	if _, err := emit.RenderFor(db, bad, win); err != nil {
		t.Fatal(err)
	}
	if _, err := emit.RenderFor(db, bad, lin); err == nil || !strings.Contains(err.Error(), "Charge signature") {
		t.Fatal(err)
	}
	if _, err := emit.RenderFor(db, ref, "linux/amd64/other"); err == nil {
		t.Fatal("unrecognized ABI")
	}
}

func TestToolchainBoundToSelectedTarget(t *testing.T) {
	other := emit.Target("linux/amd64")
	if other == emit.Host {
		other = "windows/amd64"
	}
	a, err := Conditions("trial")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ConditionsFor("trial", other)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == b.ID || a.Driver != b.Driver || a.Host != b.Host || b.Platform != string(other) || a.Tools["compile"] != b.Tools["compile"] {
		t.Fatal(a, b)
	}
	if err = b.Recheck(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOAMD64", "v9")
	if _, err = Conditions("trial"); err == nil {
		t.Fatal("unknown feature level")
	}
	if err = b.Recheck(); err == nil {
		t.Fatal("changed features")
	}
}
