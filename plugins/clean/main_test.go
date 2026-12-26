package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.org/be-clean/internal/review"
)

func TestAdvisoriesNeverTurnIntoAdmission(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	v := filepath.Join(dir, "view.json")
	ref := "root@" + strings.Repeat("1", 64)
	data := strings.ReplaceAll(`{"version":1,"module":"site","root":"R","assets":{"R":{"id":"root"}},
 "positions":[{"slot":".","ref":"R"}],"files":{"absent.go":{"owner":".","sha256":"H","bytes":2,"lines":1}},
 "graph":{"packages":{}}}`, "R", ref)
	if err := os.WriteFile(v, []byte(strings.ReplaceAll(data, "H", strings.Repeat("a", 64))), 0600); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := run([]string{v, "--checkout", src}, &b); err != nil {
		t.Fatal(err)
	}
	var got review.Report
	if err := json.Unmarshal(b.Bytes(), &got); err != nil || !got.Advisory || len(got.Findings) != 1 || got.Findings[0].Rule != "excluded-file" {
		t.Fatal(err, b.String())
	}
	first := filepath.Join(dir, "note.md")
	for _, args := range [][]string{
		{"--at", ".", "--at", "."}, {"--json", first, "--md", first}, {"--json", first, "--md", v}, {"--checkout", src, "--md", filepath.Join(src, "note.md")},
		{"--receipt", v}, {"--negative", v}, {"--at", "absent"}, {"--md", "-", "--json", "-"}, {"--slow-ms", "0"}, {"--gate", "1"}, {"--md", first, "--json", filepath.Join(dir, ".git", "report.json")},
	} {
		b.Reset()
		if err := run(append([]string{v}, args...), &b); err == nil || b.Len() != 0 {
			t.Errorf("accepted %v", args)
		}
		if _, err := os.Lstat(first); !os.IsNotExist(err) {
			t.Fatal("partial output", args)
		}
	}
	report := filepath.Join(dir, "report.json")
	if err := run([]string{v, "--md", first, "--json", report}, &b); err != nil || b.Len() != 0 {
		t.Fatal(err, b.String())
	}
	if jsonBody, err := os.ReadFile(report); err != nil || !json.Valid(jsonBody) {
		t.Fatal(err)
	}
	md, err := os.ReadFile(first)
	if err != nil || !bytes.Contains(md, []byte(ref)) {
		t.Fatal(err)
	}
	if err := run([]string{v, "--md", first}, &b); err == nil {
		t.Fatal("overwrote a note")
	}
	if err := run([]string{v, "--md", "-"}, &b); err != nil || !bytes.Equal(b.Bytes(), md) {
		t.Fatal("inconsistent stdout", err)
	}
}
