// Package watch is optional. Diagnostics disclose rule names and
// attempts, not order contents. The business implementation never logs.
package watch

import "log"

func Observe(attempt int, rule, outcome string) {
	log.Printf("%d %s %s", attempt, rule, outcome)
}

// Before returns one if the weight is inside the carrier's range.
func Before(region, grams int) int {
	if grams > 0 && grams <= 50000 {
		return 1
	}
	return 0
}
