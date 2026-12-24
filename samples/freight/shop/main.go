package main

import (
	"example.org/parcels/checkout"
	"example.org/parcels/domain"
	"fmt"
)

func main() {
	order := domain.Order{Parcels: []domain.Parcel{{Grams: 120}, {Grams: 230}}}
	a, b, err := checkout.North(order, domain.Zone{Base: 500})
	if err != nil {
		panic(err)
	}
	c, _, err := checkout.South(order, domain.Zone{Base: 900})
	if err != nil {
		panic(err)
	}
	fmt.Printf("%d g / north %d / south %d\n", b.Grams, a.Cents, c.Cents)
}
