package store

import (
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"testing"
)

func TestPublishAgainAsOneBatch(t *testing.T) {
	db, root := fixture.NativeMinimal()
	v, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	r := NewRepo(t.TempDir())
	r.DB = db
	if err := r.Commit("init", root, root, emit.View{}, v); err != nil {
		t.Fatal(err)
	}
	set := map[string]string{}
	for _, at := range []string{"rate", "north"} {
		b := v.Root.Children[at].Bubble
		b.Doc = "new"
		set[at] = db.Put(b)
		if err := r.Commit("publish", root, set[at], v, v); err != nil {
			t.Fatal(err)
		}
	}
	refs := []string{set["rate"], set["north"]}
	if r.State.SameBatch(refs) {
		t.Fatal("separate publications")
	}
	if err := r.Apply(Event{Action: "publish", Root: root, Ref: set["rate"], Selections: set}, v, v); err != nil {
		t.Fatal(err)
	}
	again, err := OpenRepo(r.Dir)
	if err != nil || !again.State.SameBatch(refs) || again.State.Root != root {
		t.Fatal(err)
	}
	if again.State.SameBatch([]string{refs[0], "missing"}) {
		t.Fatal("missing ref")
	}
}
