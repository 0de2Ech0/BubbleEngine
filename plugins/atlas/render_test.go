package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"example.org/be-atlas/internal/analysis"
)

func TestLocalPageAndExactReceipt(t *testing.T) {
	raw := json.RawMessage(`{"doc":"</script><p>private" }`)
	output, err := render(raw, analysis.Report{})
	if err != nil || bytes.Contains(output, []byte("</script><p>private")) || bytes.Contains(output, []byte("/*DATA*/")) {
		t.Fatal("unsafe embedding", err)
	}
	path := filepath.Join(t.TempDir(), "result.json")
	if err := os.WriteFile(path, []byte(`{"schema":1,"ok":false,"data":{"verification":{"root":"v2","scope":["."],"environment":"e","mode":"all","failed":["t"]}}}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readResult(path, "v1", false); err == nil {
		t.Fatal("accepted different version")
	}
	actual, err := readResult(path, "v2", false)
	if err != nil || actual.Success || len(actual.Failed) != 1 {
		t.Fatal(actual, err)
	}
	if err := save(path, output); err == nil {
		t.Fatal("overwrote receipt")
	}
}
