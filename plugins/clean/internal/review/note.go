package review

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
)

// inline keeps user-controlled names, paths and diagnostic text inside one
// code span, even when a view contains Markdown or control characters.
func inline(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.IsSpace(r) {
			return ' '
		}
		if r == '`' {
			return 'ˋ'
		}
		return r
	}, s)
	if s == "" {
		return "—"
	}
	return "`" + s + "`"
}

// Markdown summarizes the same advisory data as JSON without summing
// nested timings or presenting missing inputs as a clean bill of health.
func (r Report) Markdown() []byte {
	var b strings.Builder
	line := func(s string, a ...any) { fmt.Fprintf(&b, s+"\n", a...) }
	line("# Clean · %s\n", inline(r.At))
	line("固定根 %s。只读建议，不作准入判定。\n", inline(r.Root))
	if r.Previous != "" {
		line("比较基线 %s。换版按位置对照，位置变化单独复核。\n", inline(r.Previous))
	}
	r.sites(line)
	if f := r.Forecast; f != nil {
		line("\n## 复用预测\n")
		line("预测范围内 %d 包，%d 包因未追踪依赖需要实跑。仅统计 BE 明示的原因。\n", f.Units, f.Untracked)
		for _, x := range f.Blockers {
			line("- %s · %s · %s", inline(x.Slot), inline(x.Dependency), inline(strings.Join(x.Via, " → ")))
		}
	}
	r.sourcesNote(line)
	r.coverageNote(line)
	r.times(line)
	line("\n## 复核建议 · %d\n", len(r.Findings))
	for _, f := range r.Findings {
		line("- %s · %s · %s · %s", inline(f.Area+"/"+f.Rule), inline(f.Slot), inline(f.Where), inline(f.Detail))
	}
	return []byte(b.String())
}

type lineWriter func(string, ...any)

func (r Report) sites(line lineWriter) {
	line("## 位置与边界\n")
	line("在有静态需求的 %d 个位置中，%d 个含未知需求。静态结果不代表实际执行或测试可复用。\n", r.Effects.Assessed, r.Effects.Unknown)
	for _, s := range r.Positions {
		line("- %s · %s · 调用方 %d · 提供方 %d · 仅按测试导入计 %d", inline(s.Slot), inline(s.Ref), len(s.Callers), len(s.Providers), len(s.TestCallers))
		if s.Previous != "" && s.Previous != s.Ref {
			line("  - 原版本 %s", inline(s.Previous))
		}
		if len(s.SameVersion) > 0 {
			line("  - 同版位置 %s", inline(strings.Join(s.SameVersion, ", ")))
		}
		if len(s.OtherVersions) > 0 {
			line("  - 同名异版 %s", inline(strings.Join(s.OtherVersions, ", ")))
		}
		if len(s.UnknownVia) > 0 {
			line("  - 未知需求路径 %s", inline(strings.Join(s.UnknownVia, " → ")))
		}
	}
}

func (r Report) sourcesNote(line lineWriter) {
	line("\n## 手写源码\n")
	if c := r.Checkout; c != nil {
		line("全树摘要匹配 %d / %d。额外文件 %d，特殊项 %d，排除或漂移 %d。", c.Matched, c.Total, c.Extra, c.Special, len(c.Drift))
		line("解析生产 Go %d / %d，测试 Go %d / %d。识别到 %d 个顶层测试。", c.Parsed, c.Sources, c.ParsedTests, c.TestFiles, c.Tests)
		if c.Public > 0 {
			line("有非空注释的导出函数和方法 %d / %d。", c.Documented, c.Public)
		} else {
			line("缺少可计量的导出函数，文档覆盖未知。")
		}
	} else {
		line("未提供签出，源码质量与测试写法未知。")
	}
}

func (r Report) coverageNote(line lineWriter) {
	if n := r.Negative; n != nil {
		line("\n## 使用方负例\n")
		line("根要求 %s · %s · 当前绑定匹配 %t。架构判定 %d 项。挂载不能证明测试通过。\n", inline(n.Rule), inline(n.Check), n.Bound, len(n.Decisions))
		line("端口 %s · %s → %s · 探针 %s · 判定器 %s\n", inline(n.Offer), inline(n.Input), inline(n.Want), inline(n.Probe), inline(n.Verifier))
		if len(n.Attachments) == 0 {
			line("范围内没有对应提供端口。")
		}
		for _, id := range slices.Sorted(maps.Keys(n.Attachments)) {
			line("- %s · 匹配挂载 %d · %s", inline(id), len(n.Attachments[id]), inline(strings.Join(n.Attachments[id], ", ")))
		}
		for _, d := range n.Decisions {
			line("- BE 判定 %s · %s", inline(d.At), inline(d.Status))
		}
	}
}

func (r Report) times(line lineWriter) {
	line("\n## 测试观测\n")
	if c := r.Cost; c != nil {
		line("回执 ok=%t · 模式 %s · 快筛 %t · 原范围 %s。必验 %d，实跑 %d，复用 %d，未跑 %d，忽略计时 %d。\n", c.OK, inline(c.Mode), c.Quick, inline(strings.Join(c.Scope, ", ")), c.Required, c.Ran, c.Reused, c.NotRun, c.Ignored)
		if !c.OK {
			line("顶层拒绝，不据此评价耗时。")
		} else {
			line("各列最长的五项。包、测试与子测试可能重叠，不能相加。墙钟仅供定位，优化请另用固定基准。\n")
			for i, xs := range [][]Sample{c.Packages, c.Tests} {
				label := []string{"包", "测试"}[i]
				if len(xs) == 0 {
					line("- %s耗时未知", label)
				}
				for _, x := range xs[:min(5, len(xs))] {
					line("- %s %.3f ms · %s · %s", label, x.MS, inline(x.Slot), inline(x.ID))
				}
			}
		}
	} else {
		line("没有实际测试回执，耗时未知。")
	}
}
