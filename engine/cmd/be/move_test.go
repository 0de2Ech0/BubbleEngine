package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/selection/model"
)

func TestPortableProposalPreservesTypedOwnerAndObserver(t *testing.T) {
	db, ref := fixture.NativeMinimal()
	s := db[ref]
	observe := db.Put(model.Bubble{ID: "audit", Go: "audit", Files: map[string][]byte{
		"a.go": []byte("package audit\nimport d \"example.org/shipping/data\"\nfunc Observe(int,string,string){_ = d.Price(1)}\n"),
	}})
	p := boundary.Port{ID: "Value", Dir: "give", Sig: "func() d.Price", Imports: map[string]string{"d": "example.org/shipping/data"}}
	domain := db.Put(model.Bubble{ID: "data", Go: "data", Files: map[string][]byte{"d.go": []byte("package data\ntype Price int\n")}})
	impl := db.Put(model.Bubble{ID: "value", Go: "value", Ports: []boundary.Port{p}, Files: map[string][]byte{
		"v.go": []byte("package value\nimport d \"example.org/shipping/data\"\nfunc Value() d.Price {return 42}\n"),
	}})
	s.Slots = append(s.Slots, model.Slot{ID: "data", Ref: domain}, model.Slot{ID: "value", Ref: impl})
	s.Ports = []boundary.Port{p}
	s.Links = append(s.Links, model.Link{Need: "self.Value", Give: "value.Value"})
	s.Bindings = []model.Binding{{ID: "audit", Target: "north.Quote", Timing: "run", Phase: "before", Check: "observe/1", Probe: observe}}
	r, old := initShop(t, db, db.Put(s))
	packed, err := emit.Pack(db, old)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Commit("publish", old.Root.Ref, packed, old, old); err != nil {
		t.Fatal(err)
	}
	out, err := makePlan(r, old, []string{"--portable", packed})
	if err != nil {
		t.Fatal(err)
	}
	request := out.(model.Proposal)
	ref, selected, err := r.Rebuild(request, r.Actor)
	if err != nil || ref != packed {
		t.Fatal(ref, err)
	}
	v, err := emit.Render(db, ref)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(model.Encode(v.Root.Interface()), model.Encode(old.Root.Interface())) {
		t.Fatal("changed emitted port")
	}
	if err := emit.CheckTransition(old, v, selected, request.Edits...); err != nil {
		t.Fatal(err)
	}
	if err := emit.CheckTransition(old, emit.View{Plan: policy.Plan{Root: old.Root.Children["north"]}}, selected, request.Edits...); err == nil || !strings.Contains(err.Error(), "portPaths") {
		t.Fatal("port change disguised as packing", err)
	}
	if len(policy.NewAdmission(old.Plan, v.Root, selected).Lost) != 1 || len(policy.NewAdmission(old.Plan, v.Root, selected, request.Edits...).Lost) != 0 {
		t.Fatal("observer did not require explicit update")
	}
	if _, err := makePlan(r, old, []string{"--portable", old.Root.Ref}); err == nil {
		t.Fatal("accepted unrelated selection")
	}
}

func TestMoveTracksWiresAndKeepsConsumerDecisionsExplicit(t *testing.T) {
	db, ref := fixture.NativeMinimal()
	shop := db[ref]
	shop.Bindings = []model.Binding{{ID: "contract", Target: "north.Quote", Timing: "test", Check: "equal/1", Input: 3, Want: 3}}
	raw, err := emit.Render(db, db.Put(shop))
	if err != nil {
		t.Fatal(err)
	}
	if err := planMove(&model.Proposal{}, raw.Root, "--move", "rate=other"); err == nil || !strings.Contains(err.Error(), "--portable") {
		t.Fatalf("legacy physical imports could be redirected: %v", err)
	}
	root, err := emit.Pack(db, raw)
	if err != nil {
		t.Fatal(err)
	}
	r, v := initShop(t, db, root)
	makeView := func(args ...string) (model.Proposal, emit.View) {
		t.Helper()
		out, err := makePlan(r, v, args)
		if err != nil {
			t.Fatal(args, err)
		}
		p := out.(model.Proposal)
		next, _, err := r.Rebuild(p, r.Actor)
		if err != nil {
			t.Fatal(err)
		}
		after, err := emit.Render(db, next)
		if err != nil {
			t.Fatal(err)
		}
		return p, after
	}
	p, after := makeView("--relocate", "rate=tariff:pricing")
	if after.Root.Links[0].Give != "tariff.Charge" || v.Root.Links[0].Give != "rate.Charge" ||
		after.Root.Children["tariff"].Ref != v.Root.Children["rate"].Ref ||
		!strings.Contains(string(after.Files["north/zz_bubble.go"].Data), `"example.org/shipping/pricing"`) {
		t.Fatal("rename changed a selection or lost the wire", after.Root.Links)
	}
	rows := changedPositions(v.Plan, after.Plan)
	if len(rows) != 2 || rows[1]["kind"] != "renamed" || rows[1]["beforeSlot"] != "rate" || rows[1]["afterDir"] != "pricing" {
		t.Fatal("rename not disclosed", rows)
	}
	if lost := policy.NewAdmission(v.Plan, after.Root, nil, p.Edits...).Lost; len(lost) != 0 {
		t.Fatal(lost)
	}
	// Renaming the target of a consumer check needs an explicit binding
	// update. It must not vanish or be quietly retargeted by the editor.
	out, err := makePlan(r, v, []string{"--relocate", "north=south"})
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := r.Rebuild(out.(model.Proposal), r.Actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = emit.Render(db, next); err == nil || !strings.Contains(err.Error(), "contract") {
		t.Fatal("lost caller check", err)
	}
	for _, args := range [][]string{
		{"--move", "rate=../hidden"}, {"--move", ".=root"}, {"--relocate", "rate=north"},
		{"--relocate", "rate=rate/loop"}, {"--relocate", "rate=north/inside"},
		{"--move", "rate=a", "--move", "rate=b"}, {"--scope", "north", "--move", "rate=b"},
		{"--untarget", ".:missing"}, {"--target", ".:self=rate"}, {"--unlink", ".:unknown.Name"},
	} {
		if _, err := makePlan(r, v, args); err == nil {
			t.Errorf("unexpected plan: %s", args)
		}
	}
	if r.State.Root != root {
		t.Fatal("planning adopted a candidate")
	}
}

func TestRelocateCanonicalDirectoryAndSharedWire(t *testing.T) {
	db, base := fixture.NativeMinimal()
	raw, err := emit.Render(db, base)
	if err != nil {
		t.Fatal(err)
	}
	root, err := emit.Pack(db, raw)
	if err != nil {
		t.Fatal(err)
	}
	r, v := initShop(t, db, root)
	rename := func(dest string) (model.Proposal, string) {
		t.Helper()
		out, err := makePlan(r, v, []string{"--relocate", "rate=" + dest})
		if err != nil {
			t.Fatal(err)
		}
		p := out.(model.Proposal)
		ref, _, err := r.Rebuild(p, r.Actor)
		if err != nil {
			t.Fatal(err)
		}
		return p, ref
	}
	implicit, a := rename("tariff")
	explicit, b := rename("tariff:tariff")
	_, custom := rename("tariff:prices")
	if a != b || !bytes.Equal(model.Encode(implicit), model.Encode(explicit)) || a == custom {
		t.Errorf("rate relocation: implicit %s, explicit default %s, custom %s", a, b, custom)
	}
	// Both ends would edit north.Rate. Neither order may silently win.
	for _, pair := range [][2]string{{"north=shop", "rate=tariff"}, {"rate=tariff", "north=shop"}} {
		_, err := makePlan(r, v, []string{"--relocate", pair[0], "--relocate", pair[1]})
		if err == nil || !strings.Contains(err.Error(), "duplicate link edit at ./north.Rate") {
			t.Errorf("relocating %v: expected a conflict on north.Rate, got %v", pair, err)
		}
	}
	if r.State.Root != root {
		t.Fatal("relocation planning changed the selection")
	}
	// Renaming to a previously customized directory also restores the default.
	v, err = emit.Render(db, custom)
	if err != nil {
		t.Fatal(err)
	}
	var x, y model.Proposal
	for dest, p := range map[string]*model.Proposal{"prices": &x, "prices:prices": &y} {
		if err := planMove(p, v.Root, "--relocate", "tariff="+dest); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(model.Encode(x), model.Encode(y)) || x.Edits[1].Slot.After.Dir != "" {
		t.Errorf("tariff=prices must omit the inherited default directory, got %q", x.Edits[1].Slot.After.Dir)
	}
}

func TestRewireAndAmbiguousMoveRetainDistinctUses(t *testing.T) {
	db, ref := fixture.NativeMinimal()
	old := db[ref]
	old.Slots = append(old.Slots, model.Slot{ID: "second", Ref: old.Slots[1].Ref})
	v, err := emit.Render(db, db.Put(old))
	if err != nil {
		t.Fatal(err)
	}
	root, err := emit.Pack(db, v)
	if err != nil {
		t.Fatal(err)
	}
	r, original := initShop(t, db, root)
	for _, args := range [][]string{{"--link", ".:north.Rate=second.Charge"}, {"--relocate", "second=other:pricing"}} {
		result, err := makePlan(r, original, args)
		if err != nil {
			t.Fatal(err)
		}
		next, _, err := r.Rebuild(result.(model.Proposal), r.Actor)
		if err != nil {
			t.Fatal(err)
		}
		candidate, err := emit.Render(db, next)
		if err != nil {
			t.Fatal(err)
		}
		rows := changedPositions(original.Plan, candidate.Plan)
		if candidate.Root.Children["north"].Ref != original.Root.Children["north"].Ref || candidate.Root.Children["rate"].Ref != original.Root.Children["rate"].Ref {
			t.Fatal("changed provider", rows)
		}
		if args[0] == "--link" {
			if len(rows) != 1 || !strings.Contains(string(candidate.Files["north/zz_bubble.go"].Data), `"example.org/shipping/second"`) {
				t.Fatal(rows)
			}
		} else if len(rows) != 3 || rows[1]["kind"] != "added" || rows[2]["kind"] != "removed" {
			t.Fatal("ambiguous occurrence paired", rows)
		}
	}
}

func TestNativeProposalUsesTheProposedPlacement(t *testing.T) {
	db, base := fixture.NativeMinimal()
	original, err := emit.Render(db, base)
	if err != nil {
		t.Fatal(err)
	}
	root, err := emit.Pack(db, original)
	if err != nil {
		t.Fatal(err)
	}
	repo, v := initShop(t, db, root)
	source := filepath.Join(t.TempDir(), "extra.go")
	content := []byte("package shipping\nimport r \"example.org/shipping/pricing\"\nvar _=r.Charge\n")
	if err := os.WriteFile(source, content, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--file", "north:extra.go=" + source, "--move", "rate=pricing", "--untarget", ".:rate", "--target", ".:tariff=rate"}
	for _, order := range [][]string{args, append(append([]string{}, args[2:]...), args[:2]...)} {
		out, err := makePlan(repo, v, order)
		if err != nil {
			t.Fatal(err)
		}
		ref, _, err := repo.Rebuild(out.(model.Proposal), repo.Actor)
		if err != nil {
			t.Fatal(err)
		}
		updated, err := emit.Render(db, ref)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(updated.Files["north/extra.go"].Data, content) ||
			!bytes.Contains(updated.Root.Children["north"].Files["extra.go"], []byte(`"be:tariff"`)) ||
			updated.Root.Children["rate"].Ref != v.Root.Children["rate"].Ref || repo.State.Root != root {
			t.Fatalf("not an atomic import projection: %v", order)
		}
	}
}
