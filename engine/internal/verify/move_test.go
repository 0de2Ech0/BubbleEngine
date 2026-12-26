package verify

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
)

func TestWiringRechecksRealizedPackageUnderGrant(t *testing.T) {
	db := model.Catalog{}
	offer := boundary.Port{ID: "Rate", Dir: "give", Sig: "func() int"}
	need := offer
	need.Dir = "need"
	consumer := db.Put(model.Bubble{ID: "bill", Go: "bill", Effect: "pure", Ports: []boundary.Port{need}, Files: map[string][]byte{"bill.go": []byte("package bill\nfunc Base()int{return 17}\n")}})
	cheap := db.Put(model.Bubble{ID: "flat", Go: "flat", Effect: "pure", Ports: []boundary.Port{offer}, Files: map[string][]byte{"flat.go": []byte("package flat\nfunc Rate()int{return 7}\n")}})
	reading := db.Put(model.Bubble{ID: "other", Go: "other", Ports: []boundary.Port{offer}, Files: map[string][]byte{"other.go": []byte("package other\nimport \"os\"\nfunc Rate()int{return len(os.Args)}\n")}})
	render := func(give string) emit.View {
		root := db.Put(model.Bubble{ID: "shop", Files: map[string][]byte{"go.mod": []byte("module example.org/test\n")},
			Slots:   []model.Slot{{ID: "bill", Ref: consumer}, {ID: "flat", Ref: cheap}, {ID: "other", Ref: reading}},
			Targets: []model.Target{{Name: "flat", Slot: "flat"}, {Name: "other", Slot: "other"}}, Links: []model.Link{{Need: "bill.Rate", Give: give}}})
		v, err := emit.Render(db, root)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	old, next := render("flat.Rate"), render("other.Rate")
	back, err := Analyze(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := Limit(next, old, back, policy.Grant{Limit: "pure"}); err != nil {
		t.Fatal("pure wire refused", err)
	}
	idx, err := Analyze(next)
	if err != nil {
		t.Fatal(err)
	}
	if err := Limit(old, next, idx, policy.Grant{Limit: "pure"}); err == nil || !strings.Contains(err.Error(), "via bill -> other") {
		t.Fatal("new effect via unchanged source", err)
	}
	if err := Limit(next, next, idx, policy.Grant{Limit: "pure"}); err != nil {
		t.Fatal("unrelated unchanged dependency", err)
	}
	if err := Limit(old, next, idx, policy.Grant{}); err != nil {
		t.Fatal(err)
	}
}

// Both policies must isolate the two physical packages. Their only
// difference here is whether an exact return can skip fresh execution.
func checkMovedEvidence(t *testing.T, keepPrevious bool) {
	t.Helper()
	db := model.Catalog{}
	leaf := db.Put(model.Bubble{ID: "leaf", Go: "leaf", Files: map[string][]byte{
		"x.go":      []byte("package leaf\nconst X=3\n"),
		"x_test.go": []byte("package leaf\nimport \"testing\"\nfunc TestX(t *testing.T){if X!=3{t.Fatal(X)}}\n")}})
	const module = "example.org/app/"
	plan := func(dir, env string, force bool) *Plan {
		root := db.Put(model.Bubble{ID: "host", Targets: []model.Target{{Name: "values", Slot: "stable"}},
			Files: map[string][]byte{"go.mod": []byte("module example.org/app\n")}, Slots: []model.Slot{{ID: "stable", Dir: dir, Ref: leaf}}})
		v, err := emit.Render(db, root)
		if err != nil {
			t.Fatal(err)
		}
		idx, err := Analyze(v)
		if err != nil {
			t.Fatal(err)
		}
		p, err := Prepare(v, idx, Environment{ID: env}, Options{Scope: []string{"."}, Force: force})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	held := map[string][]byte{}
	accept := func(dir string) {
		p := plan(dir, "same", false)
		pkg := module + dir
		for _, key := range p.Decide(held) {
			delete(held, key)
		}
		if len(p.Report.Reused) != 0 || !slices.Equal(p.run, []string{pkg}) {
			t.Fatalf("evidence crossed into %s", dir)
		}
		raw := fmt.Sprintf("{\"Package\":%q,\"Action\":\"run\",\"Test\":\"TestX\"}\n{\"Package\":%q,\"Action\":\"pass\",\"Test\":\"TestX\"}\n{\"Package\":%q,\"Action\":\"pass\"}\n", pkg, pkg, pkg)
		held[pkg] = p.record(pkg, p.Report.Units[pkg].Inputs, []byte(raw))
		held[buildID] = p.record(buildID, p.buildKey, []byte(buildSuccess))
	}
	accept("a")
	accept("b")
	checkHeld := func(prior, current string) {
		t.Helper()
		count := 2 // current build and package
		if keepPrevious {
			count++
		}
		if len(held) != count || held[buildID] == nil || held[module+current] == nil || (held[module+prior] != nil) != keepPrevious {
			t.Fatal("unexpected relocation history", model.Keys(held))
		}
	}
	checkHeld("a", "b")
	p := plan("a", "same", false)
	retired := p.Decide(held)
	if keepPrevious {
		if len(retired) != 0 || p.Report.Build != "reused" || !slices.Equal(p.Report.Reused, []string{module + "a::TestX"}) {
			t.Fatal("exact return", retired, p.Report)
		}
	} else if len(retired) != 3 || p.Report.Build != "required" || len(p.Report.Reused) != 0 || !slices.Equal(p.run, []string{module + "a"}) {
		t.Fatal("expected fresh execution on return", retired, p.Report)
	}
	wrong := maps.Clone(held)
	wrong[module+"a"] = held[module+"b"]
	p = plan("a", "same", false)
	if keys := p.Decide(wrong); !slices.Contains(keys, module+"a") || len(p.Report.Reused) != 0 {
		t.Fatal("accepted other package events", keys)
	}
	for _, p = range []*Plan{plan("a", "different", false), plan("a", "same", true)} {
		keys := p.Decide(held)
		if len(keys) != 3 || len(p.Report.Reused) > 0 {
			t.Fatal("stale placement survived mandatory retirement", keys)
		}
	}
	accept("c")
	checkHeld("b", "c")
}

func TestParentRebindingCannotBypassCollaboratorLimits(t *testing.T) {
	db := model.Catalog{}
	dependency := func(id string) string {
		return db.Put(model.Bubble{ID: id, Go: "dep", Effect: "pure", Files: map[string][]byte{"d.go": []byte("package dep\nfunc Value() int{return 1}\n")}})
	}
	good := dependency("one")
	bad := db.Put(model.Bubble{ID: "two", Go: "dep", Files: map[string][]byte{"d.go": []byte("package dep\nimport \"os\"\nfunc Value() int{return os.Getpid()}\n")}})
	for _, tc := range []struct{ name, source, kind string }{
		{"app.go", "package app\nimport \"be:service\"\nfunc Read()int{return dep.Value()}\n", "production"},
		{"app_test.go", "package app\nimport (\"testing\"; \"be:service\")\nfunc TestRead(t *testing.T){if dep.Value()<0{t.Fatal()}}\n", "test"},
	} {
		consumer := db.Put(model.Bubble{ID: "app", Go: "app", Effect: "pure", Files: map[string][]byte{"base.go": []byte("package app\nfunc Base()int{return 5}\n"), tc.name: []byte(tc.source)}})
		render := func(to string) emit.View {
			ref := db.Put(model.Bubble{ID: "host", Files: map[string][]byte{"go.mod": []byte("module example.org/test\n")}, Targets: []model.Target{{Name: "service", Slot: to}},
				Slots: []model.Slot{{ID: "one", Ref: good}, {ID: "two", Ref: bad}, {ID: "app", Ref: consumer}}})
			v, err := emit.Render(db, ref)
			if err != nil {
				t.Fatal(err)
			}
			return v
		}
		old, next := render("one"), render("two")
		idx, err := Analyze(next)
		if err != nil {
			t.Fatal(err)
		}
		if err := Limit(old, next, idx, policy.Grant{Limit: "pure"}); err == nil || !strings.Contains(err.Error(), tc.kind+" effect limit") || !strings.Contains(err.Error(), "via app") {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}
