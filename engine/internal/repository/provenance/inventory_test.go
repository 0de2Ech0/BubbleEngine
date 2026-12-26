package provenance

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/selection/model"
)

func TestExpansionBudget(t *testing.T) {
	db := model.Catalog{}
	ref := db.Put(model.Bubble{ID: "p"})
	for i := 0; i < 18; i++ {
		ref = db.Put(model.Bubble{ID: "pair", Slots: []model.Slot{{ID: "left", Ref: ref}, {ID: "right", Ref: ref}}})
	}
	if _, err := ValidateCatalog(db); err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatal("unbounded expansion", err)
	}
}
