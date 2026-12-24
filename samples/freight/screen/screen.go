package screen

import d "example.org/parcels/domain"

func Dispatchable(items []d.Parcel) bool {
	for _, p := range items {
		if p.Restricted {
			return false
		}
	}
	return true
}
