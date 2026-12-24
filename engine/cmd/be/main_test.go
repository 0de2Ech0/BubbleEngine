package main

import (
	"slices"
	"testing"
)

func TestBanner(t *testing.T) {
	if banner != "BubbleEngine" {
		t.Fatalf("unexpected banner %q", banner)
	}
}

func TestBatchFileOwners(t *testing.T) {
	owners := []string{"entry", "policy"}
	args := []string{"--add", "policy:rule.go", "--add", "entry:README.md", "--add", "policy:rule_test.go"}
	got, err := publicationOptions(owners, args)
	if err != nil || !slices.Equal(got["policy"], []string{"--add", "policy:rule.go", "--add", "policy:rule_test.go"}) || !slices.Equal(got["entry"], args[2:4]) {
		t.Fatal(got, err)
	}
	for _, opts := range [][]string{{"--tree"}, {"--from", "a.json"}, {"--add", "else:new.go"}, {"--add"}} {
		if _, err := publicationOptions(owners, opts); err == nil {
			t.Errorf("unexpected acceptance %v", opts)
		}
	}
}
