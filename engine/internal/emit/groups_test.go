package emit_test

import (
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
	"strings"
	"testing"
)

func TestSharedObservationPreservesBothOwners(t *testing.T) {
	db, root := fixture.NativeMinimal()
	b := db[root]
	child := db[b.Slots[0].Ref]
	inside := model.Binding{ID: "author", Target: "self.Quote", Timing: "test", Check: "equal/1", Input: 6, Want: 6, Share: true}
	child.Bindings = []model.Binding{inside}
	b.Slots[0].Ref = db.Put(child)
	for _, tc := range []struct {
		share          bool
		amount, unique int
	}{{true, 6, 1}, {false, 6, 2}, {true, 7, 2}} {
		outside := inside
		outside.ID = "buyer"
		outside.Target = "north.Quote"
		outside.Share = tc.share
		outside.Input = tc.amount
		b.Bindings = []model.Binding{outside}
		v, err := emit.Render(db, db.Put(b))
		if err != nil {
			t.Fatal(err)
		}
		body := string(v.Files["north/zz_bubble_test.go"].Data)
		if strings.Count(body, "got, err := Quote(") != tc.unique || len(v.Claims) != 2 {
			t.Fatal(body, v.Claims)
		}
		if v.Claims[0].Owner == v.Claims[1].Owner || (v.Claims[0].Test == v.Claims[1].Test) != (tc.unique == 1) {
			t.Fatal(v.Claims)
		}
		if tc.unique == 1 && (!strings.Contains(body, "author") || !strings.Contains(body, "buyer")) {
			t.Fatal("lost failure ownership", body)
		}
	}
}

func TestBypassOfCheckedPrivateFunctionIsRejected(t *testing.T) {
	for _, src := range []string{
		"func Unchecked(n int)(int,error){return quote(n)}",
		"var Other=quote",
	} {
		db, root := fixture.NativeMinimal()
		b := db[root]
		child := db[b.Slots[0].Ref]
		child.Bindings = []model.Binding{{ID: "limit", Target: "self.Quote", Timing: "run", Phase: "before", Check: "minimum/1"}}
		child.Files["other.go"] = []byte("package shipping\n" + src)
		b.Slots[0].Ref = db.Put(child)
		if _, err := emit.Render(db, db.Put(b)); err == nil || !strings.Contains(err.Error(), "north.Quote") || !strings.Contains(err.Error(), "bypass") {
			t.Fatal(err)
		}
	}
}

func TestAfterRejectKeepsTheMeasuredAmount(t *testing.T) {
	db, root := fixture.NativeMinimal()
	b := db[root]
	b.Bindings = []model.Binding{
		{ID: "input", Target: "north.Quote", Timing: "run", Phase: "before", Check: "minimum/1"},
		{ID: "fee", Target: "north.Quote", Timing: "run", Phase: "after", Check: "minimum/1"},
	}
	view, err := emit.Render(db, db.Put(b))
	if err != nil {
		t.Fatal(err)
	}
	src := string(view.Files["north/zz_bubble.go"].Data)
	if strings.Count(src, "return 0,") != 1 || !strings.Contains(src, "if value < 0 {\n\t\treturn value,") {
		t.Fatal("only a precondition can substitute zero", src)
	}
}
