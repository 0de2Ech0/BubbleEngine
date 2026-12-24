package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestProtocol(t *testing.T) {
	var b bytes.Buffer
	var v struct {
		Name, Version string
		View          int
	}
	if run([]string{"--version"}, &b) != nil || json.Unmarshal(b.Bytes(), &v) != nil || v.Name != name || v.View != 1 || v.Version != version {
		t.Fatal(b.String())
	}
}
