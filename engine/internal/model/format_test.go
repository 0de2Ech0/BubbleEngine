package model

import (
	"testing"
)

func TestSupportedFormat(t *testing.T) {
	for _, v := range []int{-1, 0, FormatVersion - 1, FormatVersion, FormatVersion + 1} {
		ok, err := Readable(v)
		if (v < 0) != (err != nil) || ok != (v == FormatVersion) {
			t.Fatalf("format %d: %v %v", v, ok, err)
		}
	}
}
