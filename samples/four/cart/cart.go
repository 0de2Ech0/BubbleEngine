package cart
import "example.org/four/price"
func Total(count int) int { return count*price.Unit() }
