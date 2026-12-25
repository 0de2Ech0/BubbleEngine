package analysis

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

var inlineEscapes = strings.NewReplacer("\n", " ", "\r", " ", "|", "¦", "`", "′")

// Inline escapes an untrusted value for a Markdown code span in a table.
func Inline(s string) string {
	if s == "" {
		return "—"
	}
	return "`" + inlineEscapes.Replace(s) + "`"
}

// Only exact test IDs represent a top-level obligation. Subtests remain
// visible in event totals, including when a parent does not finish.
func declarations(required, events []string) int {
	seen := make(map[string]bool, len(events))
	for _, id := range events {
		seen[id] = true
	}
	n := 0
	for _, id := range required {
		if seen[id] {
			n++
		}
	}
	return n
}

func short(ref string) string {
	id, hash, ok := strings.Cut(ref, "@")
	if ok && len(hash) > 10 {
		return id + "@" + hash[:10]
	}
	return ref
}
func claims(s snapshot) map[string]string {
	out := map[string]string{}
	for _, p := range s.Positions {
		for _, raw := range s.Assets[p.Ref].Bindings {
			var b struct{ ID string }
			if json.Unmarshal(raw, &b) == nil {
				out[p.Slot+"/"+b.ID] = string(raw)
			}
		}
	}
	return out
}
func claimChanges(prev, next snapshot) []string {
	a, b := claims(prev), claims(next)
	var edits []string
	for key, v := range a {
		if x, ok := b[key]; !ok {
			edits = append(edits, "移除 "+Inline(key))
		} else if x != v {
			edits = append(edits, "调整 "+Inline(key))
		}
	}
	for key := range b {
		if _, ok := a[key]; !ok {
			edits = append(edits, "新增 "+Inline(key))
		}
	}
	slices.Sort(edits)
	return edits
}

// Note formats the review summary. Receipts here inform readers and never populate BE evidence.
func Note(v View, r Report) []byte {
	var buf bytes.Buffer
	line := func(format string, args ...any) { fmt.Fprintf(&buf, format+"\n", args...) }
	line("## BE 架构审阅 · %s\n", Inline(v.Module))
	if v.Previous != nil {
		line("%s → %s\n", Inline(v.Previous.Root), Inline(v.Root))
		ancestors, generated := 0, 0
		for _, c := range v.Changes {
			if c.Kind == "ancestor" {
				ancestors++
			}
		}
		for _, f := range r.Changes {
			if f.Generated {
				generated++
			}
		}
		line("直接变化 **%d** 处，祖先引用 **%d** 处。原生文件变化 **%d** 个，其中生成文件 %d 个。影响 **%d** 个 Go 包。\n", len(v.Changes)-ancestors, ancestors, len(r.Changes), generated, len(r.Impact))
		if len(v.Changes) > 0 {
			line("| 位置 | 变化 | 原引用 | 候选引用 |")
			line("|---|---|---|---|")
			for _, c := range v.Changes {
				line("| %s | %s | %s | %s |", Inline(c.Slot), Inline(c.Kind), Inline(short(c.Before)), Inline(short(c.After)))
			}
			line("")
		}
		if edits := claimChanges(*v.Previous, v.snapshot); len(edits) > 0 {
			line("**挂载变化**　%s\n", strings.Join(edits, "，"))
		}
		if len(r.Impact) > 0 {
			line("### 影响路径\n")
			for i, p := range r.Impact {
				if i == 12 {
					line("- 另有 %d 条路径，详见完整视图。", len(r.Impact)-i)
					break
				}
				line("- %s · %s · %s", Inline(strings.Join(p.Path, " → ")), Inline(p.Kind), Inline(p.Package))
			}
			line("")
		}
	} else {
		line("%s · 单一选择，未作差异比较。\n", Inline(v.Root))
	}
	if c := r.Checkout; c != nil {
		line("### 签出文件核对\n")
		line("受管文件 %d / %d 一致，额外普通文件 %d 个，未读取的额外特殊项 %d 个。附加文件也可能影响构建。\n", c.Matched, c.Total, c.Extra, c.Special)
		for _, d := range c.Drift {
			origin := "源码"
			if d.Generated {
				origin = "生成"
			}
			line("- %s · %s · %s · %s", Inline(d.Path), Inline(d.Owner), origin, Inline(d.Kind))
		}
		if len(c.Drift) > 0 {
			line("")
		}
	}
	line("### 核验\n")
	for _, d := range v.Withdrawals {
		line("- **待显式撤回** %s", Inline(d))
	}
	blocked := 0
	for _, f := range v.Architecture {
		if f.Status == "pass" {
			continue
		}
		blocked++
		at := f.At
		if f.Port != "" {
			at += "." + f.Port
		}
		line("- **架构受阻** %s → %s · %s", Inline(f.Owner+"/"+f.Rule), Inline(at), Inline(f.Reason))
	}
	if len(v.Architecture) == 0 {
		line("- 未配置架构检查。")
	} else {
		line("- 架构结果 %d 条，其中 %d 条受阻。", len(v.Architecture), blocked)
	}
	if f := v.Forecast; f != nil {
		line("- 本地预测按顶层统计。必验声明 %d 项，预计实跑 %d 项，可复用 %d 项。", len(f.Required), len(f.WouldRun), declarations(f.Required, f.Reusable))
	} else {
		line("- 重验成本未知，快照没有本地证据。")
	}
	if a := r.Actual; r.Refused {
		line("- 采用已被拒绝，未附验证结果。")
	} else if a != nil {
		ok := "操作失败"
		if a.Success {
			ok = "操作成功"
		}
		line("- 所附回执显示%s，范围 %s，模式 %s。顶层必验 %d 项，实跑 %d 项，复用 %d 项。", ok, Inline(strings.Join(a.Scope, ",")), Inline(a.Mode), len(a.Required), declarations(a.Required, a.Ran), declarations(a.Required, a.Reused))
		line("- 含子测试的事件数为实跑 %d，复用 %d，失败 %d，跳过 %d。另有 %d 项受阻。", len(a.Ran), len(a.Reused), len(a.Failed), len(a.Skipped), len(a.Blocked))
		e := assess(v, r)
		line("- %s。未运行 %d 项。", outcome[e.Status], len(a.NotRun))
		if e.Status != "environment-unknown" && (e.ViewEnvironment == "" || a.Environment == "") {
			line("- 缺少可比环境。")
		} else if a.Environment != "" && e.ViewEnvironment != "" && a.Environment != e.ViewEnvironment {
			prefix := ""
			if e.Status != "environment-mismatch" {
				prefix = "环境不匹配。"
			}
			line("- %s回执环境 %s，视图环境 %s。", prefix, guideCode(a.Environment), guideCode(e.ViewEnvironment))
		}
		if a.operation != "" && v.head != "" && v.head != a.operation && e.Status != "superseded" {
			line("- 操作已过期。")
		}
		for _, process := range a.Processes {
			if process.Exit != 0 {
				line("- 进程退出码 %d。", process.Exit)
				break
			}
		}
	} else {
		line("- 未附实跑回执，结果未知。")
	}
	line("- 去重维护 %d 行，按位置展开 %d 行，物理交付 %d 行。", r.Size.Unique.Lines, r.Size.Expanded.Lines, r.Size.Physical.Lines)
	return buf.Bytes()
}
