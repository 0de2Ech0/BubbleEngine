package gosyntax

import (
	"example.org/bubbleengine/internal/boundary"
	"testing"
)

func TestExtractFactsBeforeMatching(t *testing.T) {
	a := boundary.Port{Sig: "func(left.Box) error", Imports: map[string]string{"left": "example.org/data"}}
	b := boundary.Port{Sig: "func(right.Box)error", Imports: map[string]string{"right": "example.org/data"}}
	if !Fits(a, b) {
		t.Fatal("an import rename must not force an interface change")
	}
	b.Sig = "func(map[string]func(int,int) int) error"
	if !Fits(a, b) {
		t.Fatal("nested commas are not parameters")
	}
	b.Sig = "func(right.Box, int) error"
	if Fits(a, b) {
		t.Fatal("wrong arity")
	}
	in := []boundary.Port{{Sig: "func(int,int,int)(bool,error)"}}
	if Signatures(in)[0].Sig != VerificationSignature || in[0].Sig == VerificationSignature {
		t.Fatal("do not mutate inputs")
	}
	if !Public("Price") || Public("price") || !Private("price") || Private("") || Package("func") {
		t.Fatal("visibility")
	}
}
