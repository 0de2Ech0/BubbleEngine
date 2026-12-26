package main

import (
	"example.org/releases/domain"
	"fmt"
	"os"
)

func main() {
	n, err := Count(4, "1.2.0,11.0.1,1.0.0")
	if n != 2 || err != domain.TooOld {
		fmt.Fprintln(os.Stderr, n, err)
		os.Exit(1)
	}
	fmt.Println("2 old")
}
