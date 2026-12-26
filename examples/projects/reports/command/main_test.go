package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettlementCreatesOneNewStatement(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "结算单")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	name := "北区-12.txt"
	if err := writeStatement(dir, name); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if data, err := os.ReadFile(path); err != nil || string(data) != "parcels=3 total=51 cents\n" {
		t.Fatalf("first report = %q, %v", data, err)
	}
	// A second write of the identical statement would hide an overwrite.
	if err := os.WriteFile(path, []byte("already reconciled"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{name, "../other.txt"} {
		if err := writeStatement(dir, invalid); err == nil {
			t.Fatalf("accepted %q", invalid)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "already reconciled" {
			t.Fatalf("after %q original = %q, %v", invalid, data, err)
		}
		if _, err := os.Lstat(filepath.Join(parent, "other.txt")); !os.IsNotExist(err) {
			t.Fatalf("outside report after %q: %v", invalid, err)
		}
	}
}
