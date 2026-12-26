// Package validate rejects a malformed expectation before comparing the fee.
package validate

import "errors"

func Check(amount, observed, wanted int) (bool, error) {
	if amount < 0 || wanted < 0 {
		return false, errors.New("invalid example")
	}
	return Matches(observed, wanted)
}
