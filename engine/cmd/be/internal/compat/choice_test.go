package compat

import "example.org/bubbleengine/internal/boundary"

import (
	"strings"
	"testing"
)

func TestReplacementPreservesEveryPort(t *testing.T) {
	quote := boundary.Port{ID: "Quote", Dir: "give", Sig: "func(int) (int, error)"}
	free := boundary.Port{ID: "Eligible", Dir: "give", Sig: "func(int) (bool, error)"}
	rate := boundary.Port{ID: "Rate", Dir: "need", Sig: "func(int) (int, error)"}
	old := []boundary.Port{quote, free, rate}
	if err := Compatible("shop/north", old, []boundary.Port{rate, quote, free}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		ports []boundary.Port
		want  string
	}{
		{"missing", []boundary.Port{quote, rate}, "Eligible"},
		{"direction", []boundary.Port{quote, free, {ID: "Rate", Dir: "give", Sig: rate.Sig}}, "Rate"},
		{"signature", []boundary.Port{quote, {ID: "Eligible", Dir: "give", Sig: quote.Sig}, rate}, "Eligible"},
		{"ambiguous", []boundary.Port{quote, free, rate, quote}, "Quote"},
		{"new demand", []boundary.Port{quote, free, rate, {ID: "Tax", Dir: "need", Sig: rate.Sig}}, "Tax"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := Compatible("shop/north", old, tc.ports)
			if err == nil || !strings.Contains(err.Error(), "shop/north."+tc.want) {
				t.Fatalf("want rejection at shop/north.%s, got %v", tc.want, err)
			}
		})
	}
}

// Both the component picker and the verifier updater should be able to
// explain a batch of missing offers without another publish attempt.
func TestAllMissingPorts(t *testing.T) {
	before := []boundary.Port{{ID: "Price", Dir: "give", Sig: "func() int"}, {ID: "Ready", Dir: "give", Sig: "func() bool"}}
	const missing = "orders.Price: missing port\norders.Ready: missing port"
	err := Compatible("orders", before, nil)
	if err == nil || err.Error() != missing {
		t.Fatalf("need both diagnostics, got %v", err)
	}
	tax := boundary.Port{ID: "Tax", Dir: "need", Sig: "func() int"}
	err = Compatible("orders", before, []boundary.Port{tax})
	if err == nil || err.Error() != missing+"\norders.Tax: new dependency needs a provider" {
		t.Fatalf("need both missing offers and the new dependency, got %v", err)
	}
}
