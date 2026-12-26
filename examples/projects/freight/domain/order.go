// Package domain is the single shared vocabulary of the shop and its carriers.
package domain

import "errors"

type Parcel struct {
	Grams      int
	Restricted bool
}
type Order struct {
	Parcels  []Parcel
	Refunded bool
}
type Zone struct {
	Base    int
	OnQuote func()
}
type Charge struct{ Cents int }
type Breakdown struct {
	Weights []int
	Grams   int
}

var ErrRestricted = errors.New("restricted parcel")

func (o Order) Weights() Breakdown {
	var b Breakdown
	for _, item := range o.Parcels {
		b.Weights = append(b.Weights, item.Grams)
		b.Grams += item.Grams
	}
	return b
}
