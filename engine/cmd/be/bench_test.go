package main

import "testing"

func TestBenchNeedsAnIsolatedOutputAndExpectation(t *testing.T) {
	f := []string{"--bench", "--out", "tmp", "--expect", "[1]", "--func", "x.f"}
	if _, err := parseDebug(f); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"--out", "tmp", "--expect", "[1]", "--func", "x.f"},
		{"--bench", "--out", "tmp", "--func", "x.f"},
		{"--bench", "--expect", "[]", "--func", "x.f", "--run"},
		append(f, "--run"), append(f, "--bench"), append(f, "--expect", "[2]"),
	} {
		if _, err := parseDebug(args); err == nil {
			t.Fatal("accepted", args)
		}
	}
}
