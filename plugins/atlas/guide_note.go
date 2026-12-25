package main

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

type guidePaths struct{ view, receipt, proposal, checkout, out string }

func resolved(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(absolute)
}

func (p guidePaths) checkOutputs(other ...string) error {
	root := ""
	if p.checkout != "" {
		real, err := resolved(p.checkout)
		if err != nil {
			return err
		}
		root = real
	}
	for _, name := range append(other, p.out) {
		if name == "" {
			continue
		}
		dir, err := resolved(filepath.Dir(name))
		if err != nil {
			return err
		}
		for {
			if root != "" && strings.EqualFold(root, dir) {
				return fmt.Errorf("write guide outputs outside the checkout")
			}
			if _, err := os.Lstat(filepath.Join(dir, ".bubble")); !os.IsNotExist(err) {
				return fmt.Errorf("write guide outputs outside BE workspaces")
			}
			next := filepath.Dir(dir)
			if next == dir {
				break
			}
			dir = next
		}
	}
	return nil
}

// Do not render control characters, bidi overrides or absolute paths from
// diagnostics. Identifiers are also escaped inside Markdown code spans.
func display(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, s)
	if strings.Contains(s, `\`) {
		return "（省略含路径的文本）"
	}
	for i, c := range s {
		if c == '/' && (i == 0 || strings.ContainsRune(" \t:=\"'([{<", rune(s[i-1]))) {
			return "（省略含路径的文本）"
		}
	}
	return strings.TrimSpace(s)
}
func guideCode(s string) string { return inline(display(s)) }
func names(items []string) string {
	if len(items) == 0 {
		return "未见"
	}
	words := make([]string, 0, len(items))
	for _, s := range items {
		words = append(words, guideCode(s))
	}
	return strings.Join(words, "、")
}

// Only link to inputs below the note's directory. Avoid disclosing any
// host parent directory or interpreting user data as Markdown or a URL.
func (p guidePaths) link(label, destination string) string {
	if destination == "" {
		return label
	}
	base, err := filepath.Abs(filepath.Dir(p.out))
	if err != nil {
		return label
	}
	target, err := filepath.Abs(destination)
	if err != nil {
		return label
	}
	rel, err := filepath.Rel(base, target)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return label
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i, segment := range parts {
		if segment == "." || segment == ".." || metadata(segment) || strings.ContainsAny(segment, "\\:") || display(segment) != segment {
			return label
		}
		parts[i] = url.PathEscape(segment)
	}
	return "[" + label + "](" + strings.Join(parts, "/") + ")"
}
func (p guidePaths) file(name string, checked bool) string {
	if checked && p.checkout != "" && filepath.IsLocal(name) && !strings.ContainsAny(name, ":\\[]") {
		return p.link(guideCode(name), filepath.Join(p.checkout, filepath.FromSlash(name)))
	}
	return guideCode(name)
}

var outcome = map[string]string{
	"unknown": "未附回执，结果未知", "passed": "所附回执的全范围必验项通过", "failed": "执行失败", "refused": "采用被拒，未取得验证结果", "blocked": "架构检查受阻",
	"preview": "候选预览，不能据此确认采用", "wrong-root": "根不匹配", "superseded": "操作已过期", "environment-unknown": "视图缺少可比环境", "environment-mismatch": "环境不匹配",
	"scope-mismatch": "验证范围或模式不匹配", "checkout-mismatch": "签出与视图不一致", "unconfigured": "没有已配置的必验项", "incomplete": "验证记录不完整",
}

type ruleGroup struct {
	rule
	count int
	parts []string
}

// Group plain passes at this site in input order. Keep diagnostics separate
// even if redaction made two reasons look identical. JSON stays per finding.
func groupRules(rules []rule) []ruleGroup {
	var groups []ruleGroup
	passes := map[rule]int{}
	for _, d := range rules {
		part := d.Part
		d.Part = ""
		i, seen := passes[d]
		if !seen {
			i = len(groups)
			groups = append(groups, ruleGroup{rule: d})
			if d.Status == "pass" && d.Reason == "" {
				passes[d] = i
			}
		}
		groups[i].count++
		if part != "" {
			groups[i].parts = append(groups[i].parts, part)
		}
	}
	return groups
}

func (g guide) markdown(p guidePaths) []byte {
	var buf bytes.Buffer
	line := func(format string, args ...any) { fmt.Fprintf(&buf, format+"\n", args...) }
	e := g.Evidence
	stage := map[string]string{"selected": "视图当前选版", "preview": "候选预览", "reference": "指定引用"}[g.Stage]
	line("## %s · %s\n", guideCode(g.Query), stage)
	if g.Ambiguous {
		line("**有 %d 个候选。** 文件归属不能确定具体端口。请按端口复查。\n", len(g.Sites))
	}
	rules := make([][]ruleGroup, len(g.Sites))
	for i, s := range g.Sites {
		line("### %s · %s\n", guideCode(endpoint(s.Owner, s.Port)), guideCode(s.Ref))
		line("- 直接使用方　声明接线 %s。包级生产导入 %s，测试导入 %s。实际调用未知。", names(s.Wires), names(s.Imports), names(s.TestImports))
		if len(s.Unconfigured) > 0 {
			line("- **回执中本位置未配置测试的包**　%s。其他必验项通过无法证明这里已有测试。", names(s.Unconfigured))
		}
		rules[i] = groupRules(s.Rules)
		for _, d := range rules[i] {
			count := ""
			if d.count > 1 {
				count = fmt.Sprintf("，共 %d 项", d.count)
			}
			if d.Status != "pass" && len(d.parts) > 0 {
				count = "，断言 " + names(d.parts)
			}
			line("- 架构要求　%s 持有 %s，结果 %s%s。", guideCode(d.Owner), guideCode(d.ID), guideCode(d.Status), count)
			if d.Status != "pass" {
				issue := "核对架构拒绝原因"
				switch d.Missing {
				case "binding":
					issue = "缺少规则要求的挂载"
				case "test":
					issue = "缺少测试挂载。现有测试通过也不能说明已覆盖此处"
				}
				line("- **%s**", issue)
			}
		}
		for _, b := range s.Bindings {
			line("- %s 持有 %s → %s，%s，分组 %s。", guideCode(b.Owner), guideCode(b.ID), guideCode(b.Target), guideCode(strings.TrimSpace(b.When+" "+b.Phase)), guideCode(b.Group))
		}
		if len(s.Rules)+len(s.Bindings) == 0 {
			line("- 视图未列出适用于此处的规则或挂载。")
		}
		if len(s.SameVersion) > 0 {
			line("- 同版位置 %s。各位置独立选版、单独核对要求。", names(s.SameVersion))
		}
		if len(s.Providers) > 0 {
			line("- 声明提供方　%s。", names(s.Providers))
		}
		line("")
	}
	source := p.link("查看视图", p.view)
	if p.proposal != "" {
		source += "、" + p.link("对照提案", p.proposal)
	}
	if p.receipt != "" {
		source += "、" + p.link("核对回执", p.receipt)
	}
	line("**下一步**　%s。先查持有者资产的 `bindings`，再按目标查 `architecture` 与 `claims`。\n", source)
	line("### 验证与来源\n")
	confirmation := "确认状态未知"
	if e.Confirmed {
		confirmation = "采用回执与视图操作一致"
	} else if e.Status == "refused" {
		confirmation = "本次未采用"
	}
	line("- %s。%s。签出 %s。", confirmation, outcome[e.Status], guideCode(e.Checkout))
	if e.Mode != "" {
		line("- 本次回执　必验 %d 项，实跑 %d 项，复用 %d 项，失败事件 %d 个。范围 %s，模式 %s。", e.Required, e.Ran, e.Reused, e.Failed, names(e.Scope), guideCode(e.Mode))
		line("- 回执环境 %s，视图环境 %s。", guideCode(e.Environment), guideCode(e.ViewEnvironment))
		if len(e.Unconfigured) > 0 {
			line("- 回执列为未配置测试的包　%s。", names(e.Unconfigured))
		}
	}
	if f := e.Forecast; f != nil {
		line("- 下次预测　必验 %d 项，预计实跑 %d 项，可复用 %d 项。", f.Required, f.WouldRun, f.Reusable)
	}
	line("- 根 %s。接线见 `facts.wire`，直接导入见 `graph.packages`。", guideCode(g.Root))
	if g.ProposalSHA256 != "" {
		line("- 提案 SHA-256 %s。", guideCode(g.ProposalSHA256))
	}
	for i, s := range g.Sites {
		line("\n#### %s · %s %s\n", guideCode(endpoint(s.Owner, s.Port)), guideCode(s.Direction), guideCode(s.Signature))
		for _, d := range rules[i] {
			parts := ""
			if len(d.parts) > 0 {
				parts = "，断言 " + names(d.parts)
			}
			line("- `architecture` → %s 的 %s，检查器 %s%s。", guideCode(d.Ref), guideCode(d.ID), guideCode(d.Check), parts)
			if d.Reason != "" {
				line("- BE 诊断　%s", guideCode(d.Reason))
			}
		}
		for _, b := range s.Bindings {
			line("- %s 的 %s，%s。", guideCode(b.Ref), guideCode(b.ID), b.parameters())
		}
		for _, path := range s.Sources {
			line("- 手写文件　%s", p.file(path, e.Checkout == "matched"))
		}
		for _, path := range s.Generated {
			line("- 生成文件，仅追溯　%s", p.file(path, e.Checkout == "matched"))
		}
	}
	line("\n结果限于所给材料。Atlas 不执行代码，不授权采用。")
	return buf.Bytes()
}

func (b requirement) parameters() string {
	fields := []string{"检查 " + guideCode(b.Check)}
	add := func(key, value string) {
		if value != "" {
			fields = append(fields, key+" "+guideCode(value))
		}
	}
	add("phase", b.Phase)
	add("input", b.Input)
	add("want", b.Want)
	add("probe", b.Probe)
	var keys []string
	for key := range b.With {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		add(guideCode("with."+key), b.With[key])
	}
	if b.When == "test" {
		fields = append(fields, "测试 "+guideCode(b.Test))
	}
	return strings.Join(fields, "，")
}
