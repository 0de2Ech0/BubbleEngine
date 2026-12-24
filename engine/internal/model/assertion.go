package model

import "bytes"

// Fact is a row in the fixed architecture projection. A rule tests every
// matching row independently. Only these two quantifiers are supported.
type Fact map[string]string
type Assertion struct {
	Version    int  `json:"version"`
	For        Fact `json:"for"`
	Require    Fact `json:"require,omitempty"`
	Forbid     Fact `json:"forbid,omitempty"`
	AllowEmpty bool `json:"allowEmpty,omitempty"`
}

func (b Binding) Equal(other Binding) bool {
	return bytes.Equal(Encode(b), Encode(other))
}
