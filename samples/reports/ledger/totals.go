// Package ledger computes the amount before asking for any file access.
package ledger

func Total(cents, parcels int) int {
	return cents * parcels
}
