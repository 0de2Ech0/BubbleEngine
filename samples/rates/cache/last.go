// Package cache is an independently selectable source of replacement rates.
package cache

import "example.org/rates/domain"

func Last(region, grams int) (int, error) {
	switch region {
	case 3:
		return 23, nil
	case 4:
		return -4, nil // a corrupt cached value must trip the result check
	case 5:
		return 0, domain.NoRoute
	}
	return 0, domain.Expired
}
