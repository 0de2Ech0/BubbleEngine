package policy_test

import (
	"slices"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
)

func TestOwnerSurvivesImplementationChange(t *testing.T) {
	db, root := fixture.NativeMinimal()
	b := db[root]
	b.Bindings = []model.Binding{{ID: "north_case", Target: "north.Quote", Timing: "test", Check: "equal/1", Input: 6, Want: 6}}
	fee := db[b.Slots[0].Ref]
	fee.Bindings = []model.Binding{{ID: "cost", Target: "self.Quote", Timing: "run", Phase: "before", Check: "minimum/1"}}
	b.Slots = append([]model.Slot{}, b.Slots...)
	b.Slots[0].Ref = db.Put(fee)
	v, err := emit.Render(db, db.Put(b))
	if err != nil {
		t.Fatal(err)
	}
	hooks := v.Root.Children["north"].Hooks
	if len(hooks) != 2 || hooks[0].Owner.Path != "." || hooks[1].Owner.Path != "north" {
		t.Fatalf("need separate owner records for shop and north: %+v", hooks)
	}
	for name, need := range map[string]string{"north/zz_bubble.go": "minimum", "north/zz_bubble_test.go": "north_case"} {
		if !strings.Contains(string(v.Files[name].Data), need) {
			t.Errorf("%s: missing %s", name, need)
		}
	}
}

func TestUnsupportedChecksFailClosed(t *testing.T) {
	db, root := fixture.NativeMinimal()
	for _, tc := range []struct{ target, when, phase, check, why string }{
		{"north.Quote", "build", "before", "minimum/1", "timing"},
		{"north.Quote", "run", "after", "equal/9", "unsupported"},
		{"north.Quote", "run", "on_failure", "minimum/1", "phase"},
		{"north.Rate", "run", "before", "minimum/1", "target"},
		{"north.Gone", "test", "", "equal/1", "unknown"},
		{"rate.Charge", "run", "before", "minimum/1", "private"},
	} {
		b := db[root]
		b.Bindings = []model.Binding{{ID: "policy", Target: tc.target, Timing: tc.when, Phase: tc.phase, Check: tc.check}}
		_, err := emit.Render(db, db.Put(b))
		if err == nil || !strings.Contains(err.Error(), tc.why) || !strings.Contains(err.Error(), "policy") {
			t.Errorf("wanted %s at policy, got %v", tc.why, err)
		}
	}
}

func TestRuntimeRuleCannotDisappearBehindPublicImplementation(t *testing.T) {
	db, root := fixture.NativeMinimal()
	b := db[root]
	rate := db[b.Slots[1].Ref]
	b.Slots = slices.Clone(b.Slots)
	rate.Ports = slices.Clone(rate.Ports)
	rate.Ports[0].Impl = rate.Ports[0].ID
	b.Slots[1].Ref = db.Put(rate)
	b.Bindings = []model.Binding{{ID: "must_run", Target: "rate.Charge", Timing: "run", Phase: "before", Check: "minimum/1"}}
	if _, err := emit.Render(db, db.Put(b)); err == nil || !strings.Contains(err.Error(), "private") || !strings.Contains(err.Error(), "must_run") {
		t.Fatalf("explicit public name omitted the mandatory wrapper: %v", err)
	}
}

func TestMeaninglessRuntimeParametersAreRejected(t *testing.T) {
	db, root := fixture.NativeMinimal()
	for _, rule := range []model.Binding{
		{ID: "ignored", Target: "north.Quote", Timing: "run", Phase: "before", Check: "minimum/1", Input: 30},
		{ID: "ignored", Target: "north.Quote", Timing: "run", Phase: "on_failure", Check: "cause/1", Want: 20},
	} {
		b := db[root]
		b.Bindings = []model.Binding{rule}
		if _, err := emit.Render(db, db.Put(b)); err == nil || !strings.Contains(err.Error(), "ignored") {
			t.Errorf("unused parameter accepted: %v %v", rule, err)
		}
	}
}
