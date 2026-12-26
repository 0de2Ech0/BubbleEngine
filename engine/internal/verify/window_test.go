package verify

import (
	"slices"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
)

func TestMovingRetainsOneExactReturnPath(t *testing.T) {
	checkMovedEvidence(t, true)
}

// A followed by B, then a return to A. The prior streams are still parsed
// and checked. No failed or forced recheck can fall back to a different key.
func TestTwoSuccessfulVersions(t *testing.T) {
	db, root := fixture.NativeMinimal()
	render := func(val string) emit.View {
		b := db[root]
		rate := db[b.Slots[1].Ref]
		rate.Files = map[string][]byte{"rate.go": append(slices.Clone(rate.Files["rate.go"]), []byte("// "+val+"\n")...)}
		b.Slots = slices.Clone(b.Slots)
		b.Slots[1].Ref = db.Put(rate)
		v, err := emit.Render(db, db.Put(b))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	a, b, c := render("v1"), render("v2"), render("v3")
	held := map[string][]byte{}
	plan := func(v emit.View, env string, force bool) *Plan {
		i, err := Analyze(v)
		if err != nil {
			t.Fatal(err)
		}
		p, err := Prepare(v, i, Environment{ID: env}, Options{Scope: []string{"."}, Force: force})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	accept := func(v emit.View, env string) {
		p := plan(v, env, false)
		for _, id := range p.Decide(held) {
			if id == buildID {
				held[id] = p.record(id, p.buildKey, []byte(buildSuccess))
			} else {
				raw := []byte("{\"Package\":\"" + id + "\",\"Action\":\"skip\"}\n")
				held[id] = p.record(id, p.Report.Units[id].Inputs, raw)
			}
		}
	}
	expect := func(v emit.View, env string, force bool, miss int) {
		p := plan(v, env, force)
		if keys := p.Decide(held); len(keys) != miss {
			t.Fatalf("retired %v want %d", keys, miss)
		}
	}
	accept(a, "one")
	accept(b, "one")
	expect(a, "one", false, 0)
	expect(b, "one", false, 0)
	expect(a, "one", true, 3)
	expect(a, "other", false, 3)
	// A third fresh execution replaces the oldest retained stream.
	accept(c, "one")
	expect(a, "one", false, 3)
	expect(b, "one", false, 0)
	expect(c, "one", false, 0)
	id := "example.org/shipping/rate"
	var data window
	if err := model.Decode(held[id], &data); err != nil || data.Previous == nil {
		t.Fatal(err)
	}
	data.Previous.Raw = []byte("malformed")
	held[id] = model.Encode(data)
	expect(b, "one", false, 1)
	expect(c, "one", false, 0)
	// Entire record is retired in a single reservation. No late success.
	for _, id := range plan(c, "one", true).Decide(held) {
		delete(held, id)
	}
	expect(b, "one", false, 3)
	expect(c, "one", false, 3)
	accept(a, "one")
	accept(b, "other")
	expect(a, "one", false, 3)
}
