package carrier

import (
	ship "example.org/parcels/domain"
	"fmt"
)

func quote(o ship.Order, zone ship.Zone) (ship.Charge, ship.Breakdown, error) {
	if zone.OnQuote != nil {
		zone.OnQuote()
	}
	details := o.Weights()
	fee := ship.Charge{Cents: zone.Base + details.Grams/10}
	if o.Refunded {
		fee.Cents = 0
	}
	if !Dispatchable(o.Parcels) {
		return fee, details, fmt.Errorf("manual review: %w", ship.ErrRestricted)
	}
	return fee, details, nil
}

func Dispatchable(items []ship.Parcel) bool {
	for _, p := range items {
		if p.Restricted {
			return false
		}
	}
	return true
}
