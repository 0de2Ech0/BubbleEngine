package verify

import (
	"slices"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/model"
)

func TestQuickFollowsAttachedChecksAndObservationImports(t *testing.T) {
	// Both sites select the same version. Only the first inherits this
	// verifier and probe. The verifier has a separate helper package.
	root := &graph.Position{Path: ".", Dir: "."}
	probe := &graph.Position{Path: "@probe", Dir: "probes/one"}
	checker := &graph.Position{Path: "@judge", Dir: "checks/judge"}
	north := &graph.Position{Path: "pair/north", Ref: "rate@shared", Dir: "north", Hooks: []graph.Hook{
		{Owner: root, Checker: checker, ProbeAt: probe},
		{Owner: root, Checker: checker},
	}}
	pair := &graph.Position{Path: "pair", Dir: ".", Children: map[string]*graph.Position{"north": north}}
	pair.Slots = []model.Slot{{ID: "north"}}
	south := &graph.Position{Path: "south", Ref: north.Ref, Dir: "south"}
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
