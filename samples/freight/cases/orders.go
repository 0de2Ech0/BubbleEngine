// Package cases is pinned by the shop. It is ordinary application code.
// Only the selected integer facts cross the verifier boundary.
package cases

import (
	"errors"
	d "example.org/parcels/domain"
)

func Input(id int) (d.Order, d.Zone) {
	o := d.Order{Parcels: []d.Parcel{{Grams: 120}, {Grams: 230}}}
	z := d.Zone{Base: 500}
	switch id {
	case 2:
		z.Base = 900
	case 3:
		o.Parcels[1].Restricted = true
	case 4:
		o.Refunded = true
	}
	return o, z
}

func Before(o d.Order, z d.Zone) int                           { return len(o.Parcels) }
func After(o d.Order, z d.Zone, c d.Charge, b d.Breakdown) int { return c.Cents }

func Observe(o d.Order, z d.Zone, c d.Charge, b d.Breakdown, failure error) (map[string]int, error) {
	restricted := 0
	if failure != nil {
		if !errors.Is(failure, d.ErrRestricted) {
			return nil, failure
		}
		restricted = 1
	}
	facts := map[string]int{"cents": c.Cents, "grams": b.Grams, "pieces": len(b.Weights), "restricted": restricted}
	for _, w := range b.Weights {
		facts["sum"] += w
	}
	return facts, nil
}
