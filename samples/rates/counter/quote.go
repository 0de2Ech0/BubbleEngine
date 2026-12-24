// Package counter uses the same asset in two places.
package counter

func Pair(region, grams int) (int, error, int, error) {
	north, left := North(region, grams)
	south, right := South(region, grams)
	return north, left, south, right
}
