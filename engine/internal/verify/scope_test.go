package verify

import (
	"slices"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

func TestQuickFollowsAttachedChecksAndObservationImports(t *testing.T) {
	// Both sites select the same version. Only the first inherits this
	// verifier and probe. The verifier has a separate helper package.
	root := &graph.Position{Path: ".", Dir: "."}
	probe := &graph.Position{Path: "@probe", Dir: "probes/one"}
	checker := &graph.Position{Path: "@judge", Dir: "checks/judge"}
	north := &graph.Position{Path: "pair/north", Go: "north", Ref: "rate@shared", Dir: "north", Hooks: []graph.Hook{
		{Owner: root, Checker: checker, ProbeAt: probe},
		{Owner: root, Checker: checker},
	}}
	pair := &graph.Position{Path: "pair", Dir: ".", Children: map[string]*graph.Position{"north": north}}
	pair.Slots = []model.Slot{{ID: "north"}}
	south := &graph.Position{Path: "south", Go: "south", Ref: north.Ref, Dir: "south"}
	root.Children = map[string]*graph.Position{"pair": pair, "south": south}
	root.Slots = []model.Slot{{ID: "pair"}, {ID: "south"}}
	v := emit.View{}
	v.Root = root
	v.Checkers = map[string]*graph.Position{"judge": checker, "other": {Path: "@other", Dir: "checks/other"}}
	v.Probes = map[string]*graph.Position{"probe": probe, "runtime": {Path: "@runtime", Dir: "probes/run"}}
	idx := Index{Build: "whole", Units: map[string]*Unit{
		"north": {Owner: north.Path, Dir: north.Dir, Closure: []string{"north", "south", "run"}},
		"south": {Owner: south.Path, Dir: south.Dir},
		"probe": {Owner: probe.Path, Dir: probe.Dir},
		"judge": {Owner: checker.Path, Dir: checker.Dir, Closure: []string{"part"}},
		"part":  {Owner: "@judge/helper", Dir: "checks/judge/helper", Closure: []string{"judge"}},
		"run":   {Owner: "@runtime", Dir: "probes/run"},
		"other": {Owner: "@other", Dir: "checks/other"},
	}}
	var build string
	for _, tc := range []struct {
		slot  string
		quick bool
		want  string
	}{
		{"pair", false, "judge north other part probe run"},
		{"pair", true, "judge north part probe run"},
		{"pair/north", true, "judge north part probe run"},
		{"south", true, "south"},
		{"south", false, "judge other part probe run south"},
		{".", false, "judge north other part probe run south"},
	} {
		p, err := Prepare(v, idx, Environment{}, Options{Scope: []string{tc.slot}, Quick: tc.quick})
		if err != nil {
			t.Fatal(err)
		}
		p.Decide(nil)
		if !slices.Equal(p.run, strings.Fields(tc.want)) || p.Report.Quick != tc.quick || p.Report.Build != "required" {
			t.Errorf("%+v: got %v build %q", tc, p.run, p.Report.Build)
		}
		if build != "" && build != p.buildKey {
			t.Fatal("quick changed the whole project build")
		}
		build = p.buildKey
	}
	for _, scope := range [][]string{nil, {"."}, {"absent"}, {"south", "pair"}} {
		if _, err := Prepare(v, idx, Environment{}, Options{Scope: scope, Quick: true}); err == nil {
			t.Errorf("accepted invalid scope %v", scope)
		}
	}
}

func TestAssemblyTargetsDoNotIncludePhysicalNeighbors(t *testing.T) {
	db, root := fixture.NativeMinimal()
	shop := db[root]
	group := model.Bubble{ID: "group", Slots: shop.Slots, Links: shop.Links}
	shop.Slots = []model.Slot{{ID: "group", Dir: ".", Ref: db.Put(group)}, {ID: "other", Ref: shop.Slots[1].Ref}}
	shop.Links = nil
	shop.Bindings = nil
	v, err := emit.Render(db, db.Put(shop))
	if err != nil {
		t.Fatal(err)
	}
	got, err := Targets(v, "group")
	if err != nil || !slices.Equal(got, []string{"./north", "./rate"}) {
		t.Fatal("group expanded into unrelated packages", got, err)
	}
}

func TestStandaloneVerifierCanBeTheOnlyRootPackage(t *testing.T) {
	// publish-check runs the verifier in a private root without a consumer.
	v := emit.View{}
	v.Root = &graph.Position{Path: ".", Dir: "."}
	idx := Index{Units: map[string]*Unit{"judge": {Owner: "@judge", Dir: "checks/judge"}}}
	p, err := Prepare(v, idx, Environment{}, Options{Scope: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	p.Decide(nil)
	if !slices.Equal(p.run, []string{"judge"}) {
		t.Fatal("standalone verifier was not selected", p.run)
	}
}

func TestScopeHonorsPositionDirectory(t *testing.T) {
	db, root := fixture.NativeMinimal()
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
	db, root := fixture.NativeMinimal()
	shop := db[root]
	shop.Slots[0].Dir = "."
	v, err := emit.Render(db, db.Put(shop))
	if err != nil {
		t.Fatal(err)
	}
	targets, err := Targets(v, "north")
	if err != nil || !slices.Equal(targets, []string{"."}) {
		t.Fatal("one imported package selected unrelated modules", targets, err)
	}
}

func TestScopedPackagesFollowActiveOwner(t *testing.T) {
	db := model.Catalog{}
	group := model.Bubble{ID: "group"}
	for _, name := range []string{"windows", "linux"} {
		site := model.Bubble{ID: name, Go: name, Files: map[string][]byte{
			"value_" + name + ".go":      []byte("package " + name + "\nconst Value = 7\n"),
			"value_" + name + "_test.go": []byte("package " + name + "\nimport \"testing\"\nfunc TestValue(t *testing.T){if Value!=7 { t.Fatal(Value) }}\n"),
		}}
		group.Slots = append(group.Slots, model.Slot{ID: name, Dir: ".", Ref: db.Put(site)})
	}
	root := db.Put(model.Bubble{ID: "root", Files: map[string][]byte{"go.mod": []byte("module example.org/probe\n\ngo 1.27.5\n")},
		Slots: []model.Slot{{ID: "group", Ref: db.Put(group)}}})
	const pkg = "example.org/probe/group"
	for _, pair := range [][2]string{{"windows", "linux"}, {"linux", "windows"}} {
		target := emit.Target(pair[0] + "/amd64")
		active, inactive := "group/"+pair[0], "group/"+pair[1]
		v, err := emit.RenderFor(db, root, target)
		if err != nil {
			t.Fatal(target, err)
		}
		idx, err := Analyze(v)
		if err != nil {
			t.Fatal(target, err)
		}
		if u := idx.Units[pkg]; len(idx.Units) != 1 || u == nil || u.Owner != active {
			t.Fatal(target, "expected only", active, idx.Units)
		}
		for _, at := range []string{"group", active} {
			if got, err := Targets(v, at); err != nil || !slices.Equal(got, []string{"./group"}) {
				t.Errorf("%s %s: want one directory, got %v, %v", target, at, got, err)
			}
		}
		if got, err := Targets(v, inactive); err == nil || len(got) != 0 {
			t.Errorf("%s %s: selected inactive package %v, %v", target, inactive, got, err)
		}
		for _, scope := range [][]string{{"."}, {"group"}, {active}, {active, inactive}, {"group", active}} {
			p, err := Prepare(v, idx, Environment{}, Options{Scope: scope, Force: true})
			if err != nil {
				t.Fatal(target, scope, err)
			}
			p.Decide(nil)
			if !slices.Equal(p.Report.Required, []string{pkg + "::TestValue"}) || !slices.Equal(p.run, []string{pkg}) || p.Report.Units[pkg].Slot != active {
				t.Fatal(target, scope, p.Report.Required, p.Report.Units, p.run)
			}
		}
		// An unrelated fixed verifier must not make the inactive site testable.
		v.Checkers = map[string]*graph.Position{"judge": {Path: "@judge", Dir: "checks/judge"}}
		idx.Units["judge"] = &Unit{Owner: "@judge", Dir: "checks/judge"}
		for _, quick := range []bool{false, true} {
			_, err := Prepare(v, idx, Environment{}, Options{Scope: []string{inactive}, Quick: quick})
			if err == nil || !strings.Contains(err.Error(), "no verifiable Go package in ["+inactive+"]") {
				t.Errorf("%s quick=%t: expected rejection at %s, got %v", target, quick, inactive, err)
			}
		}
	}
}
