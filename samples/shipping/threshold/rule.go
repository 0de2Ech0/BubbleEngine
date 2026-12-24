package threshold

import "errors"

func Eligible(amount int) (bool, error) {
	if amount < 0 {
		return false, errors.New("invalid amount")
	}
	return amount >= 3000, nil
}
