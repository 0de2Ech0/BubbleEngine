package main

import (
	"strings"
	"testing"

	"example.org/be-atlas/internal/analysis"
	"example.org/be-atlas/internal/quality"
)

func TestDecoderDiagnosticsKeepWireNames(t *testing.T) {
	for raw, want := range map[string]string{
		`[]`:                             "main.view",
		`{"positions":{}}`:               "[]main.position",
		`{"files":{"analysis.user":17}}`: "main.file",
	} {
		_, _, err := analysis.DecodeView([]byte(raw), false)
		if err == nil || !strings.HasSuffix(diagnostic(err), "of type "+want) {
			t.Fatalf("%s: expected %s in CLI diagnostic for %v", raw, want, err)
		}
		if strings.Contains(err.Error(), "analysis.user") && !strings.Contains(diagnostic(err), "analysis.user") {
			t.Fatalf("rewrote input path in %q", diagnostic(err))
		}
	}
	if _, err := quality.DecodeExpectation([]byte("[]")); err == nil || !strings.HasSuffix(diagnostic(err), "of type main.expectation") {
		t.Fatalf("unexpected binding diagnostic for %v", err)
	}
}
