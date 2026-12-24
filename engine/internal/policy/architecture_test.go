package policy

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/model"
)

func TestIndependentCoverageAndMissingFacts(t *testing.T) {
	db := model.Catalog{}
	assertion := model.Assertion{Version: 1, For: model.Fact{"kind": "port", "port": "$name"},
		Require: model.Fact{"kind": "binding", "owner": "@owner", "at": "=at", "port": "=port", "check": "$check", "timing": "test", "want": "0"}}
	rule := db.Put(model.Bubble{ID: "assertion", Assertions: []model.Assertion{assertion}})
	group := db.Put(model.Bubble{ID: "suite", Slots: []model.Slot{{ID: "one", Ref: rule}}})
	binding := model.Binding{ID: "cover", Timing: "architecture", Target: "self", Check: group, With: map[string]string{"name": "Quote", "check": "refund@version"}}
	owner := &graph.Position{Path: ".", Bubble: model.Bubble{ID: "store"}}
	tests, err := Architecture(db, owner, binding)
	if err != nil {
		t.Fatal(err)
	}
	north := model.Fact{"kind": "port", "at": "north", "port": "Quote"}
	south := model.Fact{"kind": "port", "at": "south", "port": "Quote"}
	correct := model.Fact{"kind": "binding", "at": "north", "port": "Quote", "owner": ".", "check": "refund@version", "timing": "test", "want": "0"}
	for _, k := range []string{"at", "owner", "port", "check", "timing", "want"} {
		variant := model.Fact{"kind": "binding", "at": "south", "port": "Quote", "owner": ".", "check": "refund@version", "timing": "test", "want": "0"}
		variant[k] = "other"
		findings := Judge(tests, []model.Fact{north, south, correct, variant})
		if len(findings) != 2 || findings[0].Status != "pass" || findings[1].At != "south" || findings[1].Status != "reject" {
			t.Error(k, findings)
		}
	}
	if findings := Judge(tests, nil); len(findings) != 1 || findings[0].Status != "empty" {
		t.Fatal(findings)
	}
	if findings := Judge(tests, []model.Fact{{"kind": "port", "at": "unknown"}}); len(findings) != 1 || findings[0].Status != "unknown" {
		t.Fatal(findings)
	}
	binding.With = map[string]string{"name": "Quote"}
	if _, err := Architecture(db, owner, binding); err == nil || !strings.Contains(err.Error(), "check") {
		t.Fatal(err)
	}
}

func TestClosedArchitectureInputs(t *testing.T) {
	db := model.Catalog{}
	rule := model.Assertion{Version: 1, For: model.Fact{"kind": "position"}, Forbid: model.Fact{"kind": "dependency", "at": "=at", "path": "os"}}
	for _, mutate := range []func(*model.Bubble){
		func(b *model.Bubble) { b.Read = "outside.txt" },
		func(b *model.Bubble) { b.Go = "payload" },
		func(b *model.Bubble) { b.Files = map[string][]byte{"run.go": []byte("package payload")} },
		func(b *model.Bubble) { b.Assertions[0].Version++ },
		func(b *model.Bubble) { b.Assertions[0].For = model.Fact{"kind": "secret"} },
		func(b *model.Bubble) { b.Assertions[0].Forbid = model.Fact{"kind": "dependency", "at": "=private"} },
		func(b *model.Bubble) { b.Bindings = []model.Binding{{Timing: "architecture"}} },
	} {
		b := model.Bubble{ID: "closed", Assertions: []model.Assertion{rule}}
		mutate(&b)
		if _, err := Compile(db, db.Put(b)); err == nil {
			t.Fatalf("invalid architecture rule %+v", b)
		}
	}
}

func TestSupervisorIsBoundToItsOccurrenceAndFilter(t *testing.T) {
	db := model.Catalog{}
	rule := db.Put(model.Bubble{ID: "policy", Assertions: []model.Assertion{{Version: 1, For: model.Fact{"kind": "position", "asset": "$name"}, Forbid: model.Fact{"kind": "dependency", "at": "=at", "path": "os"}}}})
	plan := func(slot, asset, filter string) Plan {
		ref := db.Put(model.Bubble{ID: asset, Bindings: []model.Binding{{ID: "local", Timing: "architecture", Target: "self", Check: rule, With: map[string]string{"name": filter}}}})
		root, err := graph.Expand(db, db.Put(model.Bubble{ID: "app", Slots: []model.Slot{{ID: slot, Ref: ref}}}))
		if err != nil {
			t.Fatal(err)
		}
		p, err := Attach(db, root)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	old := plan("api", "service", "order")
	if loss := Withdrawals(old, old); len(loss) > 0 {
		t.Fatal(loss)
	}
	for _, next := range []Plan{plan("new", "service", "order"), plan("api", "different", "order"), plan("api", "service", "quieter")} {
		if loss := Withdrawals(old, next); len(loss) != 1 || loss[0] != "api/local "+rule {
			t.Fatal(loss)
		}
	}
}
