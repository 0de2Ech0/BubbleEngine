package emit

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
)

func TestPackageBindingsAreLocalToEachMount(t *testing.T) {
	db := model.Catalog{}
	domain := db.Put(model.Bubble{ID: "unit", Go: "unit", Files: map[string][]byte{"u.go": []byte("package unit\ntype Price int\n")}})
	api := boundary.Port{ID: "Price", Dir: "give", Sig: "func() d.Price", Imports: map[string]string{"d": "be:currency"}}
	src := []byte("package bill\nimport d \"be:currency\"\nfunc Price() d.Price{return 7}\n")
	tests := []byte("package bill_test\nimport b `be:self`\nvar _ = b.Price\n")
	bill := db.Put(model.Bubble{ID: "bill", Go: "bill", Ports: []boundary.Port{api}, Files: map[string][]byte{"f.go": src, "f_test.go": tests}})
	sales := model.Bubble{ID: "sales", Files: map[string][]byte{"go.mod": []byte("module old.org/sales\n")},
		Targets: []model.Target{{Name: "currency", Slot: "money"}, {Name: "invoice", Slot: "bill"}},
		Slots:   []model.Slot{{ID: "money", Dir: "money/v1", Ref: domain}, {ID: "bill", Ref: bill}},
		Ports:   []boundary.Port{api}, Links: []model.Link{{Need: "self.Price", Give: "bill.Price"}}}
	salesRef := db.Put(sales)
	root := db.Put(model.Bubble{ID: "host", Files: map[string][]byte{"go.mod": []byte("module new.org/host\n")},
		Slots: []model.Slot{{ID: "east", Ref: salesRef}, {ID: "west", Ref: salesRef}}})
	v, err := Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, side := range []string{"east", "west"} {
		to := "new.org/host/" + side + "/money/v1"
		pos, _ := v.Root.Find(side + "/bill")
		if pos.Ref != bill || pos.Interface()[0].Imports["d"] != to || pos.Ports[0].Imports["d"] != "be:currency" {
			t.Fatal(side, pos.Interface(), pos.Ports)
		}
		for _, name := range []string{"f.go", "f_test.go", "zz_bubble.go", "../zz_bubble.go"} {
			file := name
			at := side + "/bill/"
			if strings.HasPrefix(file, "../") {
				at = side + "/"
				file = strings.TrimPrefix(file, "../")
			}
			got := v.Files[at+file]
			want := to
			if name == "f_test.go" {
				want = "new.org/host/" + side + "/bill"
			}
			if !bytes.Contains(got.Data, []byte(want)) || bytes.Contains(got.Data, []byte("be:")) {
				t.Fatalf("%s%s: %s", at, file, got.Data)
			}
			if !got.Generated {
				stored, err := v.StoreFile(pos, name, got.Data)
				if err != nil || !bytes.Equal(stored, db[bill].Files[name]) {
					t.Fatal(side, name, err, string(stored))
				}
			}
		}
	}
	if _, ok := v.Files["east/go.mod"]; ok {
		t.Fatal("nested module escaped")
	}
	if _, err := v.StoreFile(v.Root.Children["west"].Children["bill"], "x.go", []byte("package bill\nimport _ \"new.org/host/east/money/v1\"")); err == nil || !strings.Contains(err.Error(), "undeclared") {
		t.Fatal("sibling scope capture", err)
	}
	for ref, b := range db {
		if model.Reference(b) != ref {
			t.Fatalf("changed stored object %s", ref)
		}
	}
	sales.Slots = slices.Clone(sales.Slots)
	sales.Slots[0].Dir = "currency"
	next := db.Put(sales)
	before, err := Render(db, salesRef)
	if err != nil {
		t.Fatal(err)
	}
	after, err := Render(db, next)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckTransition(before, after, map[string]string{".": next}); err != nil {
		t.Fatal("same logical type after movement", err)
	}
	if Interfaces(before)["."]["Price"].Identity == Interfaces(after)["."]["Price"].Identity {
		t.Fatal("must disclose native Go type relocation")
	}
	renamed := sales
	renamed.Slots = slices.Clone(sales.Slots)
	renamed.Targets = slices.Clone(sales.Targets)
	renamed.Slots[0].ID = "units"
	renamed.Slots[0].Dir = "amounts"
	renamed.Targets[0].Slot = "units"
	relabel, err := Render(db, db.Put(renamed))
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckTransition(after, relabel, map[string]string{".": relabel.Root.Ref}); err != nil {
		t.Fatal("same unique logical target after rename", err)
	}
	sales.Slots = append(slices.Clone(sales.Slots), model.Slot{ID: "peer", Ref: domain})
	sales.Targets = slices.Clone(sales.Targets)
	sales.Targets[0].Slot = "peer"
	changed, err := Render(db, db.Put(sales))
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckTransition(after, changed, map[string]string{".": changed.Root.Ref}); err == nil {
		t.Fatal("different use of same provider collapsed")
	}
}

func TestPackProjectsSelectorsAndFailureConstants(t *testing.T) {
	db := model.Catalog{}
	mod := "example.org/pay"
	code := db.Put(model.Bubble{ID: "code", Go: "code", Files: map[string][]byte{"code.go": []byte("package code\ntype Kind string\nfunc(k Kind) Error()string{return string(k)}\nconst Busy Kind=\"busy\"\n")}})
	offer := db.Put(model.Bubble{ID: "offer", Go: "offer", Files: map[string][]byte{"offer.go": []byte("package offer\nimport \"example.org/pay/errors\"\nfunc Pay(n int)(int,error){return n,code.Busy}\n")},
		Ports: []boundary.Port{{ID: "Pay", Dir: "give", Sig: "func(int) (int, error)", Failures: []boundary.Failure{{ID: "busy", Code: mod + "/errors.Busy"}}}}})
	rule := model.Assertion{Version: 1, For: model.Fact{"kind": "position", "at": "offer"}, Forbid: model.Fact{"kind": "dependency", "at": "=at", "mode": "test", "path": mod + "/errors"}}
	param := rule
	param.Forbid = maps.Clone(rule.Forbid)
	param.Forbid["path"] = "$blocked"
	check := db.Put(model.Bubble{ID: "rule", Assertions: []model.Assertion{rule, param}})
	root := db.Put(model.Bubble{ID: "pay", Files: map[string][]byte{"go.mod": []byte("module " + mod + "\n")},
		Slots:    []model.Slot{{ID: "codes", Dir: "errors", Ref: code}, {ID: "offer", Ref: offer}},
		Bindings: []model.Binding{{ID: "fixed", Timing: "architecture", Target: "self", Check: check, With: map[string]string{"blocked": mod + "/errors"}}}})
	original, err := Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	packed, err := Pack(db, original)
	if err != nil {
		t.Fatal(err)
	}
	b := db[packed]
	h := b.Bindings[0]
	if db[h.Check].Assertions[0].Forbid["path"] != "be:code" || h.With["blocked"] != "be:code" || db[b.Slots[1].Ref].Ports[0].Failures[0].Code != "be:code.Busy" {
		t.Fatal("unmapped", h, db[h.Check])
	}
	originalPacked, err := Render(db, packed)
	if err != nil {
		t.Fatal(err)
	}
	for path, f := range original.Files {
		if !f.Generated && !bytes.Equal(f.Data, originalPacked.Files[path].Data) {
			t.Fatal("round trip", path)
		}
	}
	b.Slots = slices.Clone(b.Slots)
	b.Slots[0].Dir = "result"
	moved, err := Render(db, db.Put(b))
	if err != nil {
		t.Fatal(err)
	}
	if len(moved.Duties) != 2 || len(policy.Withdrawals(originalPacked.Plan, moved.Plan)) != 0 {
		t.Fatal("directory edit withdrew a selector")
	}
	for _, d := range moved.Duties {
		if d.Forbid["path"] != mod+"/result" {
			t.Fatalf("stale path in %+v", d)
		}
	}
	if f := moved.Root.Children["offer"].Interface()[0].Failures[0]; f.Code != mod+"/result.Busy" {
		t.Fatal(f)
	}
	b.Slots = append(slices.Clone(b.Slots), model.Slot{ID: "other", Ref: code})
	b.Targets = slices.Clone(b.Targets)
	b.Targets[0].Slot = "other"
	remapped, err := Render(db, db.Put(b))
	if err != nil {
		t.Fatal(err)
	}
	if lost := policy.Withdrawals(moved.Plan, remapped.Plan); len(lost) != 1 || !strings.Contains(lost[0], "fixed") {
		t.Fatal("retarget without review", lost)
	}
	for ref, b := range db {
		if model.Reference(b) != ref {
			t.Fatalf("modified rule or package: %s", ref)
		}
	}
}
