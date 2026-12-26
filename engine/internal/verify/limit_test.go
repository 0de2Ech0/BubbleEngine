package verify

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
)

func TestCollaboratorCannotBroadenEffects(t *testing.T) {
	db, root := fixture.NativeMinimal()
	old, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	app := db[root]
	leaf := db[app.Slots[1].Ref]
	leaf.Effect = "pure"
	app.Slots[1].Ref = db.Put(leaf)
	check := func(b model.Bubble, limit, reason string) {
		t.Helper()
		v, err := emit.Render(db, db.Put(b))
		if err != nil {
			t.Fatal(err)
		}
		idx, err := Analyze(v)
		if err != nil {
			t.Fatal(err)
		}
		err = Limit(old, v, idx, policy.Grant{Limit: limit})
		if reason == "" && err != nil || reason != "" && (err == nil || !strings.Contains(err.Error(), reason)) {
			t.Fatalf("limit %q want %q got %v", limit, reason, err)
		}
	}
	check(app, "pure", "")
	judge := model.Bubble{ID: "judge", Go: "judge",
		Ports:    []boundary.Port{{ID: "Verify", Dir: "verify", Sig: "func(int, int, int) (bool, error)"}},
		Examples: []model.Example{{Seen: 1, Want: 1, Verdict: "pass"}, {Seen: 0, Want: 1, Verdict: "reject"}, {Input: -1, Verdict: "error"}},
		Files:    map[string][]byte{"test.go": []byte("package judge\nimport \"errors\"\nfunc Verify(n,got,want int)(bool,error){if n<0{return false,errors.New(\"negative\")};return got==want,nil}")}}
	binding := model.Binding{ID: "exact", Timing: "test", Target: "rate.Charge", Check: db.Put(judge)}
	app.Bindings = []model.Binding{binding}
	check(app, "pure", "")
	judge.Read = "rule.txt"
	judge.Files = map[string][]byte{"rule.txt": []byte("yes"), "test.go": []byte(strings.Replace(string(judge.Files["test.go"]), "return got", `_,_=ReadRule("rule.txt");return got`, 1))}
	app.Bindings[0].Read, app.Bindings[0].Check = judge.Read, db.Put(judge)
	check(app, "pure", "test effect limit pure: read via rate -> @judge@")
	check(app, "read", "")
	app.Bindings = nil
	leaf.Files = map[string][]byte{"rate.go": []byte("package rate\nimport _ \"os\"\nfunc Charge(n int)(int,error){return n,nil}\nfunc Free(n int)(bool,error){return n>0,nil}")}
	group := model.Bubble{ID: "rate", Effect: "pure", Slots: []model.Slot{{ID: "inner", Ref: db.Put(leaf)}}, Ports: leaf.Ports, Links: []model.Link{{Need: "self.Charge", Give: "inner.Charge"}, {Need: "self.Free", Give: "inner.Free"}}}
	app.Slots[1].Ref = db.Put(group)
	check(app, "read", "unknown via rate -> rate/inner")
	check(app, "unknown", "")
	v, err := emit.Render(db, db.Put(app))
	if err != nil {
		t.Fatal(err)
	}
	idx, err := Analyze(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range Facts(v, idx) {
		if f["kind"] == "effect" && f["at"] == "rate" && f["source"] == "rate/inner" && f["need"] == "unknown" && f["static"] == "unverified Go" {
			return
		}
	}
	t.Fatal("project policy must see the same unknown requirement", idx.Effects["rate"])
}
