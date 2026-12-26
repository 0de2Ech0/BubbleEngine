package checkout

import (
	d "example.org/parcels/domain"
	north "example.org/parcels/north"
	south "example.org/parcels/south"
)

// The shop can use either carrier without knowing its internal layout.
func North(o d.Order, z d.Zone) (d.Charge, d.Breakdown, error) { return north.Quote(o, z) }
func South(o d.Order, z d.Zone) (d.Charge, d.Breakdown, error) { return south.Quote(o, z) }
