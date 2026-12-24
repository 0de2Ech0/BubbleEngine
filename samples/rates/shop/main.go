package main

import (
	"example.org/rates/counter"
	"fmt"
)

func main() {
	for _, region := range []int{0, 1, 3, 4, 5} {
		n, a, s, b := counter.Pair(region, 300)
		fmt.Printf("region %d  north %d (%v)  south %d (%v)\n", region, n, a, s, b)
	}
}
