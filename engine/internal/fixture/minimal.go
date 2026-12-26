package fixture

import (
	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/selection/model"
)

const IntFunc = "func(int) (int, error)"

func Minimal() (model.Catalog, model.Bubble) {
	db := model.Catalog{}
	shipping := db.Put(model.Bubble{ID: "shipping", Go: "shipping", Ports: []boundary.Port{
		{ID: "Quote", Dir: "give", Sig: IntFunc}, {ID: "Rate", Dir: "need", Sig: IntFunc},
	}})
	rates := db.Put(model.Bubble{ID: "rate", Go: "rate", Ports: []boundary.Port{
		{ID: "Charge", Dir: "give", Sig: IntFunc},
		{ID: "Free", Dir: "give", Sig: "func(int) (bool, error)"},
	}})
	return db, model.Bubble{ID: "shop", Slots: []model.Slot{{ID: "north", Ref: shipping}, {ID: "rate", Ref: rates}},
		Links: []model.Link{{Need: "north.Rate", Give: "rate.Charge"}}}
}

func NativeMinimal() (model.Catalog, string) {
	db, shop := Minimal()
	shop.Files = map[string][]byte{"go.mod": []byte("module example.org/shipping\n\ngo 1.27.5\n")}
	fee := db[shop.Slots[0].Ref]
	fee.Ports = append([]boundary.Port(nil), fee.Ports...)
	fee.Ports[0].Impl = "quote"
	fee.Files = map[string][]byte{"fee.go": []byte("package shipping\nfunc quote(n int)(int,error){ return Rate(n) }\n")}
	shop.Slots[0].Ref = db.Put(fee)
	rate := db[shop.Slots[1].Ref]
	rate.Files = map[string][]byte{"rate.go": []byte("package rate\nfunc Charge(n int)(int,error){return n,nil}\nfunc Free(n int)(bool,error){return n>0,nil}\n")}
	shop.Slots[1].Ref = db.Put(rate)
	return db, db.Put(shop)
}
