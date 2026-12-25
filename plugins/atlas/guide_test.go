package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"example.org/be-atlas/internal/analysis"
)

func TestGuideOutputIsLocalDeterministicAndReadOnly(t *testing.T) {
	dir := t.TempDir()
	args := guidePaths{view: filepath.Join(dir, "view.json"), out: filepath.Join(dir, "answer.md")}
	raw := []byte(`{
		"version":1, "root":"shop@1",
		"assets":{"shop@1":{"id":"shop"},"carrier@1":{"id":"carrier","ports":[{"id":"Quote","dir":"give"}]}},
		"positions":[{"slot":".","ref":"shop@1","role":"component"},{"slot":"west","ref":"carrier@1","role":"component"}],
		"facts":[{"kind":"position","at":"west"}], "files":{}, "graph":{"packages":{}},
		"sources":{"shop@1":{},"carrier@1":{}}
	}`)
	if err := os.WriteFile(args.view, raw, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := []string{args.view, "--at", "west.Quote", "--guide", args.out}
	var out bytes.Buffer
	if err := run(cmd, &out); err != nil {
		t.Fatal(err)
	}
	var result struct{ Guide *analysis.Guide }
	if json.Unmarshal(out.Bytes(), &result) != nil || result.Guide == nil || len(result.Guide.Sites) != 1 || result.Guide.Sites[0].Owner != "west" {
		t.Fatal(out.String())
	}
	first, err := os.ReadFile(args.out)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(first, []byte(dir)) || !bytes.Contains(first, []byte("[查看视图](view.json)")) {
		t.Fatalf("unsafe or missing local link: %s", first)
	}
	if err := run(cmd, &out); err == nil {
		t.Fatal("overwrote a guide")
	}
	for _, c := range [][]string{{args.view, "--guide", args.out + "-invalid"}, {args.view, "--at", "../west"}, {args.view, "--at", "west", "--guide", filepath.Join(dir, "missing", "never.md")}} {
		if run(c, &out) == nil {
			t.Fatal("unexpected success", c)
		}
	}
	original, e := os.ReadFile(args.view)
	second, f := os.ReadFile(args.out)
	if e != nil || f != nil || !bytes.Equal(raw, original) || !bytes.Equal(first, second) {
		t.Fatal("modified input or output after refusal")
	}
}

func TestGuideChecksProposalReceiptAndOutputBoundary(t *testing.T) {
	dir := t.TempDir()
	plan := filepath.Join(dir, "p (1).json")
	raw := []byte(`{"n":9007199254740993,"id":"plan"}`)
	if err := os.WriteFile(plan, raw, 0600); err != nil {
		t.Fatal(err)
	}
	g := &analysis.Guide{}
	if err := checkProposal(plan, g, analysis.View{}, nil); err == nil {
		t.Fatal("accepted unconfirmed proposal")
	}
	paths := guidePaths{out: filepath.Join(dir, "out.md"), checkout: dir}
	if paths.checkOutputs() == nil {
		t.Fatal("output in checkout")
	}
	if paths.target(plan) != "p%20%281%29.json" || paths.target(filepath.Join(dir, "..", "outsider")) != "" {
		t.Fatal("unsafe links")
	}
	paths.checkout = ""
	if err := os.Mkdir(filepath.Join(dir, ".bubble"), 0700); err != nil {
		t.Fatal(err)
	}
	if paths.checkOutputs() == nil {
		t.Fatal("output in model workspace")
	}
	denied := filepath.Join(dir, "deny.json")
	if err := os.WriteFile(denied, []byte(`{"ok":false,"schema":1,"data":{"root":"other","candidate":"shop@1","blocked":"gap"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readResult(denied, "shop@2", true); err == nil {
		t.Fatal("accepted refusal of other proposal")
	}
	if _, err := readResult(denied, "shop@1", false); err == nil {
		t.Fatal("refusal treated as test receipt")
	}
	proof, err := readResult(denied, "shop@1", true)
	if err != nil || !analysis.Analyze(analysis.View{}, proof).Refused {
		t.Fatal(err)
	}
}
