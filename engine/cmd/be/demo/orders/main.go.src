package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
)

func order(n int) (map[string]any, error) {
	nq, err := NorthQuote(n)
	if err != nil {
		return nil, err
	}
	sq, err := SouthQuote(n)
	if err != nil {
		return nil, err
	}
	nf, err := NorthFree(n)
	if err != nil {
		return nil, err
	}
	sf, err := SouthFree(n)
	if err != nil {
		return nil, err
	}
	return map[string]any{"north": nq, "south": sq, "northFree": nf, "southFree": sf}, nil
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "pass an integer amount in cents")
		os.Exit(2)
	}
	n, err := strconv.Atoi(os.Args[1])
	if err == nil {
		var value map[string]any
		value, err = order(n)
		if err == nil {
			err = json.NewEncoder(os.Stdout).Encode(value)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
