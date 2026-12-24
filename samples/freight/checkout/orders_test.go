package checkout

import (
	"errors"
	d "example.org/parcels/domain"
	north "example.org/parcels/north"
	south "example.org/parcels/south"
	"strings"
	"testing"
)

func TestPhases(t *testing.T) {
	for _, call := range []func(d.Order, d.Zone) (d.Charge, d.Breakdown, error){North, South} {
		count := 0
		z := d.Zone{Base: 500, OnQuote: func() { count++ }}
		if _, _, err := call(d.Order{}, z); err == nil || !strings.Contains(err.Error(), "minimum") || count != 0 {
			t.Fatalf("before count %d: %v", count, err)
		}
		o := d.Order{Parcels: []d.Parcel{{Grams: 210}, {Grams: 160}}}
		amount, b, err := call(o, z)
		if err != nil || amount.Cents != 537 || b.Grams != 370 || len(b.Weights) != 2 || b.Weights[1] != 160 || count != 1 {
			t.Fatal(amount, b, count, err)
		}
		o.Parcels[0].Restricted = true
		amount, b, err = call(o, z)
		if !errors.Is(err, d.ErrRestricted) || !strings.Contains(err.Error(), "cause/1") || amount.Cents != 537 || b.Grams != 370 || count != 2 {
			t.Fatal("partial failure", amount, b, count, err)
		}
		if north.Dispatchable(o.Parcels) || south.Dispatchable(o.Parcels) {
			t.Fatal("restricted goods")
		}
		o.Parcels[0].Restricted = false
		z.Base = -500
		amount, _, err = call(o, z)
		if err == nil || !strings.Contains(err.Error(), "minimum 0") || amount.Cents != -463 || count != 3 {
			t.Fatal("after", amount, count, err)
		}
	}
}
