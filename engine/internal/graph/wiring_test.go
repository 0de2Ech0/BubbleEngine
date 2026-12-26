package graph

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
)

func TestBadLinksFailAtTheEndpoint(t *testing.T) {
	db, b := fixture.Minimal()
	if _, err := Expand(db, db.Put(b)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ need, give, where, why string }{
		{"", "", "north.Rate", "no provider"},
		{"north.Quote", "rate.Charge", "north.Quote", "direction"},
		{"north.Rate", "north.Rate", "north.Rate", "direction"},
		{"north.Rate", "rate.Free", "north.Rate", "signature"},
		{"north.Rate", "rate.Old", "rate.Old", "unknown"},
		{"north.Rate", "oops.Charge", "oops.Charge", "unknown"},
	} {
		b.Links = nil
		if tc.need != "" {
			b.Links = []model.Link{{Need: tc.need, Give: tc.give}}
		}
		_, err := Expand(db, db.Put(b))
		if err == nil || !strings.Contains(err.Error(), tc.where) || !strings.Contains(err.Error(), tc.why) {
			t.Errorf("want %s %s, got %v", tc.where, tc.why, err)
		}
	}
}

func TestRateResolvesPerOccurrence(t *testing.T) {
	db, b := fixture.Minimal()
	b.Slots = append(b.Slots, model.Slot{ID: "south", Ref: b.Slots[0].Ref}, model.Slot{ID: "alt", Ref: b.Slots[1].Ref})
	b.Links = append(b.Links, model.Link{Need: "south.Rate", Give: "alt.Charge"})
	root, err := Expand(db, db.Put(b))
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"north": "rate", "south": "alt"} {
		p := root.Children[key]
		if p == nil || p.Routes["Rate"].At == nil || p.Routes["Rate"].At.Path != want {
			t.Errorf("%s expected rate provided by %s", key, want)
		}
	}
}
