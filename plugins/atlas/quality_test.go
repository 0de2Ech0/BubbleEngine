package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.org/be-atlas/internal/analysis"
	"example.org/be-atlas/internal/quality"
)

func TestQualityUsesOnlyTheMeasuredBytes(t *testing.T) {
	dir := t.TempDir()
	src := `package p
// Quote checks a boundary.
func Quote(n int) int {
    if n<0 || n>500 { return 0 }
    return func() int { if n==1 { return 10 }; return n } ()
}
func Other(){}
`
	expected := analysis.Files{}
	for _, p := range []string{"ok.go", "drift.go", "missing.go", "ok_test.go", "gen.go", "bad.go"} {
		body := src
		if p == "bad.go" {
			body = "package ???"
		}
		f := analysis.File{SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(body))), Owner: ".", Bytes: len(body), Generated: p == "gen.go"}
		lines := strings.Count(body, "\n")
		f.Lines = &lines
		expected[p] = f
		if p == "missing.go" {
			continue
		}
		if p == "drift.go" {
			body = strings.Replace(body, "Quote", "Stale", 1)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var q quality.Survey
	c, err := Inspect(dir, expected, q.Observe)
	if err != nil {
		t.Fatal(err)
	}
	data := string(legacyNote(&q, analysis.View{}, analysis.Report{Checkout: c}, 2, nil))
	for _, s := range []string{"1 / 2", "ok.go:3", "Quote", "复杂度 3", "missing.go", "drift.go", "bad.go", "无法解析", "未指定负例", "未提供比较基线"} {
		if !strings.Contains(data, s) {
			t.Error(s, data)
		}
	}
	if strings.Contains(data, "Stale") || strings.Count(data, "复杂度 3") != 1 {
		t.Fatal(data)
	}
	if strings.Contains(string(legacyNote(&q, analysis.View{}, analysis.Report{Checkout: c}, 3, nil)), "ok.go:3") {
		t.Fatal("threshold ignored")
	}
}

func TestQualityUsesFactsNotNames(t *testing.T) {
	dir := t.TempDir()
	put := func(name string, value any) string {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	rule := put("rule", map[string]any{"id": "returns", "check": "sup@v1", "target": "self", "timing": "architecture", "with": map[string]string{"offer": "Quote", "case": "4", "want": "0", "check": "check@v1", "probe": "probe@v1"}})
	fact := map[string]string{"kind": "binding", "owner": ".", "at": "north", "port": "Quote", "id": "negative", "timing": "test", "input": "4", "want": "0", "check": "check@v1", "probe": "probe@v1"}
	state := map[string]any{
		"root": "app", "assets": map[string]any{"app": map[string]string{"id": "app"}},
		"sources":   map[string]any{"app": map[string]any{}},
		"positions": []map[string]string{{"slot": ".", "ref": "app", "role": "component"}},
		"files":     map[string]any{}, "graph": map[string]any{"packages": map[string]any{}},
		"facts": []map[string]string{{"kind": "port", "at": "north", "direction": "give", "port": "Quote"}, fact},
	}
	v := maps.Clone(state)
	v["version"], v["previous"] = 1, state
	runReport := func(name string) string {
		file := filepath.Join(dir, name+".md")
		args := []string{put(name, v), "--quality", file, "--negative", rule}
		var out bytes.Buffer
		if err := run(args, &out); err != nil {
			t.Fatal(err)
		}
		if err := run(args, &out); err == nil {
			t.Fatal("overwrote report")
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	text := runReport("exact")
	for _, s := range []string{"匹配挂载", "negative", "未提供签出目录", "视图缺少公开承诺差异", "未找到对应架构判定"} {
		if !strings.Contains(text, s) {
			t.Error(s, text)
		}
	}
	for key, bad := range map[string]string{"owner": "north", "timing": "run", "input": "5", "want": "1", "check": "check@v2", "probe": "probe@v2", "at": "south", "port": "Rate"} {
		original := fact[key]
		fact[key] = bad
		if got := runReport("changed-" + key); !strings.Contains(got, "缺少指定挂载") || strings.Contains(got, "匹配挂载") {
			t.Fatal(key, got)
		}
		fact[key] = original
	}
	v["publicChanges"] = json.RawMessage(`null`)
	if got := runReport("same"); !strings.Contains(got, "公开承诺变化 0 项") {
		t.Fatal(got)
	}
	v["publicChanges"] = json.RawMessage(`[{"kind":"identity","slot":"north","port":"Quote","before":"a","after":"b","migration":"keep\n## unsafe"}]`)
	if got := runReport("diff"); !strings.Contains(got, "identity") || strings.Contains(got, "\n## unsafe") {
		t.Fatal(got)
	}
	for _, bad := range [][]string{{"--max-complexity", "2"}, {"--negative", rule}, {"--quality", filepath.Join(dir, "bad"), "--negative", put("incomplete", map[string]string{"id": "negative"})}} {
		if run(append([]string{put("input", v)}, bad...), new(bytes.Buffer)) == nil {
			t.Error(bad)
		}
	}
}
