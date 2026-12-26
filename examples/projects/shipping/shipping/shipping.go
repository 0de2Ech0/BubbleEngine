// Package shipping charges the local flat rate below the threshold.
package shipping

import "errors"

func eligible(amount int) (bool, error) {
	if amount < 0 {
		return false, errors.New("invalid amount")
	}
	return amount >= 3000, nil
}

func quote(amount int) (int, error) {
	free, err := Eligible(amount)
	if err != nil || free {
		return 0, err
	}
	return Rate(amount)
}
