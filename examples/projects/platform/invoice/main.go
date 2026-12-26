package main

import (
	"fmt"
	"runtime"

	"example.org/dispatch/price"
	"example.org/dispatch/zone"
)

func main() {
	n, err := price.Quote(3)
	if err != nil {
		panic(err)
	}
	if _, err = price.Quote(-1); err == nil {
		panic("missing policy")
	}
	fmt.Println(price.Print(zone.Ticket{Label: runtime.GOOS}), n, "rejected")
}
