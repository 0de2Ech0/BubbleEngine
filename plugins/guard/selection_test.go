package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func testView(t *testing.T) (view, proposal) {
	t.Helper()
	var v view
	err := json.Unmarshal([]byte(`{"version":1,"root":"outer","positions":[
 {"slot":".","ref":"outer","role":"component"},{"slot":"orders","ref":"orders","role":"component"},
 {"slot":"orders/a","ref":"pricing","role":"component"},{"slot":"orders/b","ref":"pricing","role":"component"},
 {"slot":"other","ref":"pricing","role":"component"},{"slot":"@judge","ref":"pricing","role":"verifier"}],
 "assets":{"outer":{"id":"app"},"orders":{"id":"orders","bindings":[
 {"id":"manual","timing":"test","target":"a.Price","input":1,"want":9,"check":"equal/1"}]},
 "pricing":{"id":"price","effect":"pure","ports":[{"id":"Price","dir":"give"},{"id":"Input","dir":"need"}]}},
 "baseline":{"version":1,"scope":".","base":"outer","head":"123","authority":"local","edits":[]}}`), &v)
	if err != nil {
		t.Fatal(err)
	}
	return v, *v.Baseline
}
func TestGroupsAndManualEdits(t *testing.T) {
	v, p := testView(t)
	o := options{owner: "orders", template: "manual", group: "orders", mode: "ensure", effect: "pure"}
	r, next, l, err := suggest(v, p, o)
	if err != nil || r.Blocked || r.Changes != 1 || len(r.Items) != 2 || r.Items[0].Action != "satisfied" || r.Items[1].Target != "b.Price" || len(next.Edits) != 1 {
		t.Fatal(r, err)
	}
	file := filepath.Join(t.TempDir(), "first.json")
	if err := writeNew(file, l); err != nil {
		t.Fatal(err)
	}
	if err := writeNew(file, l); err == nil {
		t.Fatal("overwrote group file")
	}
	o.state = file
	a := v.Assets["orders"]
	a.Bindings = append(a.Bindings, l.Items["b.Price"])
	v.Assets["orders"] = a
	r, next, _, err = suggest(v, p, o)
	if err != nil || r.Changes != 0 || r.Blocked || len(next.Edits) != 0 {
		t.Fatal(r, err)
	}
	o.want = "10"
	r, next, _, err = suggest(v, p, o)
	if err != nil || !r.Blocked || len(next.Edits) != 0 {
		t.Fatal("must not return partial changes", r, err)
	}
	o.upgrade = true
	o.under = "orders/b"
	r, next, _, err = suggest(v, p, o)
	if err != nil || r.Blocked || r.Changes != 1 || r.Items[0].Action != "upgrade" || r.Items[0].Before.Want != 9 || r.Items[0].After.Want != 10 {
		t.Fatal(r, err)
	}
	o = options{owner: "orders", mode: "remove", group: "orders", port: "Price", state: file}
	r, next, _, err = suggest(v, p, o)
	if err != nil || r.Blocked || r.Changes != 1 || r.Items[0].Action != "keep" || r.Items[1].Action != "remove" || len(next.Edits) != 1 {
		t.Fatal(r, err)
	}
	p.Scope = "other"
	r, next, _, err = suggest(v, p, o)
	if err != nil || !r.Blocked || r.Items[1].Action != "denied" || !reflect.DeepEqual(next, p) {
		t.Fatal(r, err)
	}
	p.Scope = "."
	a.Bindings[1].Want = 11
	r, next, _, err = suggest(v, p, o)
	if err != nil || !r.Blocked || r.Items[1].Action != "conflict" || len(next.Edits) != 0 {
		t.Fatal(r, err)
	}
}
func TestProposalsAndViewsAreNotInterchangeable(t *testing.T) {
	v, p := testView(t)
	v.Root = "candidate"
	v.Previous = &snapshot{Root: p.Base}
	v.Positions[0].Ref = v.Root
	v.Assets[v.Root] = v.Assets[p.Base]
	p.Edits = []json.RawMessage{json.RawMessage(`{"file":{"name":"note","data":"eA=="}}`)}
	dir := t.TempDir()
	file, plan := filepath.Join(dir, "view"), filepath.Join(dir, "plan")
	if err := writeNew(plan, p); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(plan)
	if err != nil {
		t.Fatal(err)
	}
	v.ProposalSHA256 = fmt.Sprintf("%x", sha256.Sum256(src))
	if err := writeNew(file, v); err != nil {
		t.Fatal(err)
	}
	if _, _, err := openView(file, ""); err == nil {
		t.Fatal("dropped existing edits")
	}
	if _, got, err := openView(file, plan); err != nil || len(got.Edits) != 1 {
		t.Fatal(got, err)
	}
	if err := os.WriteFile(plan, append(src, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := openView(file, plan); err == nil {
		t.Fatal("accepted different input")
	}
}
func TestExplicitSeparateGroupAndManualExpectation(t *testing.T) {
	v, p := testView(t)
	o := options{owner: "orders", under: "orders/a", port: "Price", group: "independent", mode: "ensure", separate: true, check: "equal/1", input: "1", want: "9"}
	r, _, l, err := suggest(v, p, o)
	if err != nil || r.Changes != 1 || l.Items["a.Price"].ID == "manual" || l.Items["a.Price"].Group != "independent" {
		t.Fatal(r, err)
	}
	o.effect = "unknown"
	if r, _, _, err := suggest(v, p, o); err != nil || len(r.Items) > 0 {
		t.Fatal(r, err)
	}
	o.effect = "pure"
	v.Limit = "pure"
	if r, _, _, err := suggest(v, p, o); err != nil || !r.Blocked {
		t.Fatal("missing evidence for actor limit", r, err)
	}
}
