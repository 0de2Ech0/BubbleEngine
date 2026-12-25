package analysis

import (
	"strings"
	"testing"
)

func TestReviewNoteStatesUncertainty(t *testing.T) {
	v := view{Previous: &snapshot{Root: "was"}, Changes: []change{{Slot: ".", Kind: "ancestor"}, {Slot: "tab|le", Kind: "edited"}}, Architecture: []finding{{Owner: ".", At: "orders", Port: "Refund", Rule: "cover", Status: "reject", Reason: "missing case\n## bad"}}}
	r := string(Note(v, Report{}))
	for _, x := range []string{"直接变化 **1**", "祖先引用 **1**", "架构受阻", "orders.Refund", "结果未知", "成本未知"} {
		if !strings.Contains(r, x) {
			t.Error(x, r)
		}
	}
	if strings.Contains(r, "tab|le") || strings.Contains(r, "\n## bad") {
		t.Fatal(r)
	}
}

func TestReviewNoteCountsDeclarationsSeparately(t *testing.T) {
	f := &forecast{Required: []string{"a", "b"}, WouldRun: []string{"a"}, Reusable: []string{"b/sub", "b"}}
	a := &receipt{Required: f.Required, Ran: []string{"a", "a/sub"}, Reused: f.Reusable}
	text := string(Note(view{Forecast: f}, Report{Actual: a}))
	for _, s := range []string{"必验声明 2 项，预计实跑 1 项，可复用 1 项", "实跑 1 项，复用 1 项", "含子测试的事件数为实跑 2，复用 2"} {
		if !strings.Contains(text, s) {
			t.Fatal(text)
		}
	}
}
