package tariff

import (
	d "example.org/parcels/domain"
	"fmt"
)

func Calculate(o d.Order, z d.Zone) (d.Charge, d.Breakdown, error) {
	if z.OnQuote != nil {
		z.OnQuote()
	}
	details := o.Weights()
	cents := z.Base + details.Grams/10
	if o.Refunded {
		cents = 0
	}
	amount := d.Charge{Cents: cents}
	if !Allowed(o.Parcels) {
		return amount, details, fmt.Errorf("route held: %w", d.ErrRestricted)
	}
	return amount, details, nil
}
