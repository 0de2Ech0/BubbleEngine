// Package delta compares two fee amounts.
package delta

func Matches(observed, wanted int) (bool, error) {
	return observed == wanted, nil
}
