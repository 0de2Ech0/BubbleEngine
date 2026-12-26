package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/tree"
	"example.org/bubbleengine/internal/verify"
)

func TestObservationsStayOutsideVerification(t *testing.T) {
	v := verify.Verification{Observations: &verify.Observations{ExecuteMS: 20, PackagesMS: map[string]float64{"slow": 4, "fast": 2}}}
	changed := errors.New("source changed during verification")
	data, err := result{"root": "selected", "ref": "published"}.afterCommit(v, changed)
	report, ok := data.(verify.Verification)
	if !errors.Is(err, changed) || !ok || report.Observations != v.Observations {
		t.Fatalf("commit refusal should return only the completed verification: %T, %v", data, err)
	}
	for _, data := range []any{v, result{"verification": v}} {
		out := response(data, errors.New("failed test"), 37*time.Millisecond)
		if out.OK || out.Observations == nil || out.Observations.CommandMS != 37 {
			t.Fatalf("lost failure measurements: %+v", out)
		}
		text := human("test", out)
		if !strings.Contains(text, "实测最慢包 slow") || !strings.Contains(text, "failed test") {
			t.Fatal(text)
		}
		encoded, err := json.Marshal(out)
		var doc struct {
			Schema       int
			Observations *measurements
			Data         json.RawMessage
		}
		if err != nil || json.Unmarshal(encoded, &doc) != nil || doc.Schema != 1 || doc.Observations == nil || doc.Observations.ExecuteMS != 20 || strings.Contains(string(doc.Data), "packagesMs") {
			t.Fatalf("unexpected wire format: %s %v", encoded, err)
		}
	}
	if response(result{"forecast": verify.Forecast{}}, nil, time.Second).Observations != nil {
		t.Fatal("forecast reported measurements")
	}
}

func TestHumanPresentationPreservesReviewBoundaries(t *testing.T) {
	ref := "shop@" + strings.Repeat("a", 64)
	draft := result{
		"root": ref, "candidate": "shop@new", "digest": "confirmation",
		"preview": true, "affected": []string{"orders", "lib"}, "changes": []result{
			{"slot": ".", "kind": "ancestor", "before": ref, "after": "shop@new"},
			{"slot": "west", "kind": "added", "after": "carrier@new"}},
		"forecast":     verify.Forecast{Required: []string{"a"}, WouldRun: []string{"a"}},
		"architecture": []policy.Finding{{Owner: ".", Rule: "covered", Status: "reject", At: "west", Port: "Quote", Reason: "missing test"}},
		"blocked":      "architecture reject",
	}
	expect := func(h string, parts ...string) {
		t.Helper()
		for _, term := range parts {
			if !strings.Contains(h, term) {
				t.Errorf("missing %q from %s", term, h)
			}
		}
	}
	shown := human("change", reply{OK: true, Data: draft})
	expect(shown, "预览", "受阻", "west.Quote", "covered", "missing test", "预计", "祖先", "影响 2")
	if strings.Contains(shown, "confirmation") || strings.Contains(shown, "实跑 1") {
		t.Error(shown)
	}
	delete(draft, "blocked")
	delete(draft, "architecture")
	expect(human("change", reply{OK: true, Data: draft}), "confirmation", "未生效")
	actual := verify.Verification{Required: []string{"a"}, Ran: []string{"a"}, Failed: []string{"a"}, Root: ref}
	expect(human("test", reply{Data: actual, Error: "rejected"}), "实跑 1", "失败 1", "rejected")
	draft["pending"] = "checkout-op"
	draft["committed"] = true
	expect(human("apply", reply{Data: draft, Error: "interrupted"}), "已提交", "be recover")
}

func TestHumanFirstUseAndPins(t *testing.T) {
	ref := "bubble@" + strings.Repeat("e", 64)
	for _, x := range []struct {
		cmd  string
		data any
		term string
	}{
		{"snapshot", map[string]any{"objects": 2, "sha256": "digest", "root": ref}, "digest"},
		{"status", result{"root": ref, "published": 2, "operations": 1, "files": tree.Delta{Generated: []string{"foo/zz_bubble.go"}}}, "foo/zz_bubble.go"},
		{"publish", result{"root": "old", "candidate": "new", "selections": map[string]string{"item": ref}}, "item=" + ref},
		{"inspect", result{"asset": model.Bubble{Slots: []model.Slot{{ID: "north", Ref: ref}}}, "ref": ref, "slot": "."}, "north"},
		{"inspect", result{"asset": model.Bubble{Bindings: []model.Binding{{ID: "covered", Timing: "architecture", Target: "self"}}}}, "covered"},
		{"plan", result{"file": "../channel.json", "edits": 1}, "../channel.json"},
	} {
		if h := human(x.cmd, reply{OK: true, Data: x.data}); !strings.Contains(h, x.term) || strings.Contains(h, "%!") {
			t.Error(x.cmd, h)
		}
	}
}

func TestHumanCountsDeclarationsSeparately(t *testing.T) {
	f := verify.Forecast{Required: []string{"a", "b"}, WouldRun: []string{"a"}, Reusable: []string{"b/sub", "b"}}
	a := verify.Verification{Required: f.Required, Ran: []string{"a", "a/sub"}, Reused: f.Reusable}
	forecast := human("change", reply{OK: true, Data: result{"forecast": f}})
	actual := human("test", reply{OK: true, Data: a})
	if !strings.Contains(forecast, "需运行 1  ·  可复用 1") || !strings.Contains(actual, "实跑 1  ·  复用 1") || !strings.Contains(actual, "含子测试的事件  ·  实跑 2  ·  复用 2") {
		t.Fatal(forecast, actual)
	}
}

func TestHumanExplainsMissingContract(t *testing.T) {
	for _, tc := range []struct {
		fact string
		want []string
	}{
		{`{"kind":"binding","owner":".","check":"minimum/1","timing":"run","phase":"after","want":"25"}`,
			[]string{"缺少 run 契约 minimum/1", "持有者 .", "阶段 after", "期望 25"}},
		{`{"kind":"binding","owner":".","check":"verifier@abc","timing":"test","probe":"dates@abc","input":"2","want":"0"}`,
			[]string{"缺少 test 契约 verifier@abc", "探针 dates@abc", "输入 2", "期望 0"}},
	} {
		data := result{"proposal": model.Proposal{Version: 1}, "blocked": "missing", "preview": true,
			"architecture": []policy.Finding{{Owner: ".", Rule: "floor", Status: "reject", At: "south", Port: "Rate", Reason: "missing " + tc.fact}}}
		for _, ok := range []bool{true, false} {
			text := human("change", reply{OK: ok, Data: data})
			for _, s := range append(tc.want, "south.Rate", "./floor", "be plan --from FILE --bind", "be change") {
				if !strings.Contains(text, s) {
					t.Errorf("need %s in %s", s, text)
				}
			}
			if strings.Contains(text, "输入 ，") || strings.Contains(text, "确认摘要") {
				t.Fatal(text)
			}
		}
	}
}
