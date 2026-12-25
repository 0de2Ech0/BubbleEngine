package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRefusalHasNoExecutionRecord(t *testing.T) {
	v, _ := guideFixture()
	dir := t.TempDir()
	p := filepath.Join(dir, "receipt.json")
	for _, field := range []string{`"blocked":"missing"`, `"lost":["contract"]`, `"withdrawals":["rule"]`, `"base":"old","scope":["."],"ref":"changed","rules":null`} {
		raw := `{"schema":1,"ok":false,"error":"refused","data":{"candidate":"shop@1","root":"old","preview":false,` + field + `}}`
		if err := os.WriteFile(p, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		a, err := readResult(p, v.Root, true)
		if err != nil {
			t.Error(field, err)
			continue
		}
		r := analyze(v, a)
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(`"actual"`)) || !bytes.Contains(data, []byte(`"refused":true`)) || assess(v, r).Status != "refused" {
			t.Errorf("%s: refusal confused with a failed test: %s", field, data)
		}
		if !strings.Contains(string(note(v, r)), "拒绝") {
			t.Errorf("%s: refused PR note missing", field)
		}
	}
	for _, field := range []string{`"pending":"op","committed":true,"blocked":"later"`, `"preview":true,"blocked":"preview"`, `"lost":[]`, `"verification":{}`, `"blocked":null`} {
		raw := `{"schema":1,"ok":false,"data":{"candidate":"shop@1","root":"old",` + field + `}}`
		if err := os.WriteFile(p, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readResult(p, v.Root, true); err == nil {
			t.Errorf("%s: not a refusal", field)
		}
	}
}

func TestNotesQualifyEvidence(t *testing.T) {
	v, a := guideFixture()
	a.Environment = "other"
	a.NotRun = []string{"x"}
	a.operation = "previous"
	out := string(note(v, report{Actual: a}))
	for _, want := range []string{"环境不匹配", "other", "env", "未运行 1", "操作已过期"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	v.Forecast = nil
	if !strings.Contains(string(note(v, report{Actual: a})), "缺少可比环境") {
		t.Error("no environment to compare")
	}
	v, a = guideFixture()
	a.Unconfigured = []string{"pkg/west"}
	s := string(lookupGuide(t, v, report{Actual: a}, "west.Quote").markdown(guidePaths{}))
	if !strings.Contains(s, "pkg/west") || !strings.Contains(s, "本位置未配置测试") {
		t.Errorf("west's own gap missing: %s", s)
	}
	n := string(lookupGuide(t, v, report{Actual: a}, "north.Quote").markdown(guidePaths{}))
	if strings.Contains(n, "本位置未配置测试") {
		t.Error("another position inherited west's gap")
	}
}

func TestPreviewRejectsAnotherProposalForTheSameRoot(t *testing.T) {
	v, a := guideFixture()
	path := filepath.Join(t.TempDir(), "plan.json")
	p := []byte(`{"version":1,"edits":[{"at":".","binding":{"after":{"id":"zero","input":2,"want":0,"with":{},"share":false},"before":null}}]}`)
	if err := os.WriteFile(path, p, 0600); err != nil {
		t.Fatal(err)
	}
	g := guide{}
	matching := []byte(`{"version":1,"edits":[{"at":".","binding":{"after":{"id":"zero","input":2}}}]}`)
	a.proposal = matching
	if err := g.checkProposal(path, v, a); err != nil {
		t.Error("BE omits explicit default values", err)
	}
	v.ProposalSHA256 = fmt.Sprintf("%x", sha256.Sum256(p))
	a.proposal = bytes.Replace(matching, []byte(`"input":2`), []byte(`"input":3`), 1)
	if g.checkProposal(path, v, a) == nil {
		t.Error("preview and receipt describe different proposals")
	}
	for _, after := range []string{`"want":1`, `"share":true`, `"with":{"when":"busy"}`, `"unknown":0`} {
		if sameDocument(matching, bytes.Replace(matching, []byte(`"input":2`), []byte(`"input":2,`+after), 1)) {
			t.Error("lost", after)
		}
	}
	if sameDocument([]byte(`{"version":1,"edits":[{"file":{"name":"f","data":""}}]}`), []byte(`{"version":1,"edits":[{"file":{"name":"f"}}]}`)) {
		t.Error("empty file content mistaken for absence")
	}
}

func TestGuideKeepsTheGapAfterRedaction(t *testing.T) {
	v, _ := guideFixture()
	v.Architecture[2].Status = "reject"
	v.Architecture[2].Reason = `missing {"kind":"binding","timing":"test","detail":"a\u0026b C:\\private\\note"}`
	g := lookupGuide(t, v, report{}, "west.Quote")
	s := string(g.markdown(guidePaths{}))
	if !strings.Contains(s, "缺少测试挂载") || strings.Contains(s, "private") {
		t.Error("lost the structured gap or exposed a path", s)
	}
}

func TestGuideGroupsOnlyMatchingPasses(t *testing.T) {
	v, _ := guideFixture()
	// A real checker like portable_choice has one finding per assertion.
	// A later part can fail even if earlier parts passed.
	data := `[
	  {"at":"west","owner":".","rule":"one","version":"check@1","part":".#1","status":"pass"},
	  {"at":"west","owner":".","rule":"one","version":"check@1","part":".#2","status":"reject","reason":"missing second"},
	  {"at":"west","owner":".","rule":"one","version":"check@1","part":".#3","status":"pass"},
	  {"at":"west","owner":"west","rule":"one","version":"check@1","part":"west#1","status":"pass"},
	  {"at":"west","owner":".","rule":"one","version":"check@2","part":".#4","status":"pass"},
	  {"at":"west","owner":".","rule":"one","version":"check@1","part":".#5","status":"reject","reason":"missing fifth"},
	  {"at":"west","owner":".","rule":"one","version":"check@1","part":".#6","status":"unknown","reason":"not evaluated"}
	]`
	if err := json.Unmarshal([]byte(data), &v.Architecture); err != nil {
		t.Fatal(err)
	}
	g := lookupGuide(t, v, report{}, "west.Quote")
	before, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	md := string(g.markdown(guidePaths{}))
	after, err := json.Marshal(g)
	if err != nil || !bytes.Equal(before, after) || len(g.Sites[0].Rules) != 7 {
		t.Fatal("markdown changed raw findings", err)
	}
	if strings.Count(md, "架构要求") != 6 || strings.Count(md, "结果 `pass`") != 3 || !strings.Contains(md, "共 2 项") {
		t.Error("wrong grouping", md)
	}
	for _, s := range []string{"missing second", "missing fifth", "not evaluated", "check@2", "west#1", ".#1", ".#2", ".#3", ".#4", ".#5", ".#6"} {
		if !strings.Contains(md, s) || !strings.Contains(string(before), s) {
			t.Errorf("missing part or finding %q", s)
		}
	}
}

func TestGuideUsesBindingParametersByTiming(t *testing.T) {
	v, _ := guideFixture()
	v.Graph.Packages["pkg/west"] = unit{Owner: "west", TestImports: []string{"pkg/west"}}
	root := v.Assets[v.Root]
	root.Bindings = []json.RawMessage{json.RawMessage(`{"id":"recover","target":"west.Quote","timing":"run","phase":"on_failure","check":"retry/1","with":{"when":"busy","maxAttempts":"2"}}`)}
	v.Assets[v.Root] = root
	v.Facts = []map[string]string{{"kind": "binding", "at": "west", "owner": ".", "source": v.Root, "port": "Quote", "timing": "run", "phase": "on_failure", "id": "recover", "check": "retry/1", "input": "0", "want": "0"}}
	g := lookupGuide(t, v, report{}, "west.Quote")
	if len(g.Sites[0].TestImports) != 0 {
		t.Error("self import listed as another consumer")
	}
	if g.Sites[0].Bindings[0].Input != "" || g.Sites[0].Bindings[0].Want != "" {
		t.Error("unused parameters reported as zero")
	}
	s := string(g.markdown(guidePaths{}))
	if strings.Contains(s, "input ") || strings.Contains(s, "want ") || !strings.Contains(s, "maxAttempts") || !strings.Contains(s, "busy") {
		t.Error("retry parameters", s)
	}
	v, _ = guideFixture()
	v.Facts[0]["probe"] = "sample@1"
	s = string(lookupGuide(t, v, report{}, "west.Quote").markdown(guidePaths{}))
	if !strings.Contains(s, "sample@1") || !strings.Contains(s, "want `0`") {
		t.Error("missing probe or legitimate zero", s)
	}
}
