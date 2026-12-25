// Package quality reports Go source and coverage hints from supplied bytes and facts.
package quality

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"strings"

	"example.org/be-atlas/internal/analysis"
)

// Expectation is a consumer-designated negative case from "be bind .".
// Keep the v1 wire type name in diagnostics. Atlas never interprets a verifier.
type Expectation = expectation

type expectation struct {
	ID, Target, Timing, Check string
	With                      map[string]string
}

// DecodeExpectation checks the consumer's negative-case binding.
func DecodeExpectation(data []byte) (*Expectation, error) {
	var e expectation
	if err := json.Unmarshal(data, &e); err != nil {
		return nil, err
	}
	w := e.With
	if e.ID == "" || e.Target != "self" || e.Timing != "architecture" || e.Check == "" ||
		len(w) != 5 || w["offer"] == "" || w["check"] == "" || w["probe"] == "" || w["case"] == "" || w["want"] == "" {
		return nil, fmt.Errorf("expected a root coverage binding with offer, check, probe, case and want")
	}
	return &e, nil
}

type function struct {
	at, name string
	score    int
}

// Survey collects optional hints from verified source bytes.
type Survey struct {
	parsed, public, docs int
	functions            []function
	invalid              []string
}

// Observe parses the very bytes the walker hashed. Never reopen paths from a
// view or parse modified files. Include all build targets in the tree.
func (q *Survey) Observe(name string, body []byte) {
	set := token.NewFileSet()
	f, err := parser.ParseFile(set, name, body, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		q.invalid = append(q.invalid, name)
		return
	}
	q.parsed++
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		if fn.Name.IsExported() {
			q.public++
			if fn.Doc != nil && strings.TrimSpace(fn.Doc.Text()) != "" {
				q.docs++
			}
		}
		score := 1
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch a := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
				score++
			case *ast.CaseClause:
				if a.List != nil {
					score++
				}
			case *ast.CommClause:
				if a.Comm != nil {
					score++
				}
			case *ast.BinaryExpr:
				if a.Op == token.LAND || a.Op == token.LOR {
					score++
				}
			}
			return true
		})
		at := fmt.Sprintf("%s:%d", name, set.PositionFor(fn.Pos(), false).Line)
		q.functions = append(q.functions, function{at, fn.Name.Name, score})
	}
}

func (e *expectation) describe(v analysis.View, line func(string, ...any)) {
	n := 0
	for _, f := range v.Facts {
		if f["kind"] == "binding" && f["timing"] == "test" {
			n++
		}
	}
	line("视图有 %d 项行为测试挂载。仅按使用方指定的完整用例核对根持有的挂载，无法据此推断测试通过或全部异常已覆盖。\n", n)
	if e == nil {
		line("未指定负例，覆盖情况未知。")
		return
	}
	w := e.With
	line("根 %s · 架构要求 %s · 版本 %s。\n", analysis.Inline("."), analysis.Inline(e.ID), analysis.Inline(e.Check))
	line("提供端口 %s · 输入 %s → 预期 %s · 探针 %s · 判定器 %s。\n",
		analysis.Inline(w["offer"]), analysis.Inline(w["case"]), analysis.Inline(w["want"]), analysis.Inline(w["probe"]), analysis.Inline(w["check"]))
	matches := map[string][]string{}
	for _, f := range v.Facts {
		if f["kind"] == "binding" && f["owner"] == "." && f["timing"] == "test" && f["port"] == w["offer"] &&
			f["input"] == w["case"] && f["want"] == w["want"] && f["probe"] == w["probe"] && f["check"] == w["check"] && f["id"] != "" {
			matches[f["at"]] = append(matches[f["at"]], analysis.Inline(f["id"]))
		}
	}
	targets := 0
	for _, p := range v.Facts {
		if p["kind"] != "port" || p["direction"] != "give" || p["port"] != w["offer"] {
			continue
		}
		targets++
		detail := "缺少指定挂载"
		if ids := matches[p["at"]]; len(ids) != 0 {
			detail = "匹配挂载 " + strings.Join(ids, "、")
		}
		line("- %s · %s", analysis.Inline(p["at"]+"."+p["port"]), detail)
	}
	if targets == 0 {
		line("未找到指定的提供端口。")
	}
	// A rule with different arguments can give a different answer even
	// when the owner, ID and verifier version have not changed.
	for _, raw := range v.Assets[v.Root].Bindings {
		var a expectation
		if json.Unmarshal(raw, &a) != nil || a.ID != e.ID || a.Target != e.Target || a.Timing != e.Timing || a.Check != e.Check || !maps.Equal(a.With, w) {
			continue
		}
		seen := false
		for _, f := range v.Architecture {
			if f.Owner == "." && f.Rule == e.ID && f.Version == e.Check {
				line("- BE 架构判定 · %s · %s · %s", analysis.Inline(f.At), analysis.Inline(f.Status), analysis.Inline(f.Reason))
				seen = true
			}
		}
		if seen {
			return
		}
	}
	line("未找到对应架构判定。")
}

// Markdown describes evidence and explicitly labels unknown measurements.
func (q *Survey) Markdown(v analysis.View, r analysis.Report, limit int, e *Expectation) []byte {
	var buf bytes.Buffer
	line := func(format string, args ...any) { fmt.Fprintf(&buf, format+"\n", args...) }
	line("# Atlas 质量观察 · %s\n", analysis.Inline(v.Module))
	line("固定根 %s。以下为只读建议，无准入权。\n", analysis.Inline(v.Root))
	s := r.Size
	line("## 规模与签出\n")
	line("按资产版本去重 %d 行，按位置展开 %d 行，原生目录 %d 个文件、%d 字节。行数取视图的文本摘要，含空行和注释。\n", s.Unique.Lines, s.Expanded.Lines, s.Physical.Files, s.Physical.Bytes)
	line("手写 Go %d 行，手写测试 %d 行，生成 %d 行，Markdown %d 行。样本目录、二进制及其他资源单列在完整 JSON。\n", s.Categories["go"][2].Lines, s.Categories["test"][2].Lines, s.Categories["generated"][2].Lines, s.Categories["doc"][2].Lines)
	if c := r.Checkout; c != nil {
		line("签出匹配 %d / %d，漂移 %d 项，额外文件 %d 个，跳过非普通项 %d 个。\n", c.Matched, c.Total, len(c.Drift), c.Extra, c.Special)
		for _, d := range c.Drift {
			line("- %s · %s · %s", analysis.Inline(d.Path), analysis.Inline(d.Owner), analysis.Inline(d.Kind))
		}
		for _, bad := range q.invalid {
			line("- %s · 无法解析，已排除", analysis.Inline(bad))
		}
		line("\n## 函数与文档\n")
		line("仅统计摘要吻合、可解析的手写 Go 源码，含各构建目标，排除测试、生成物和样本目录。已读 %d / %d 个文件。", q.parsed, s.Categories["go"][2].Files)
		if q.parsed != 0 {
			line("有函数体的声明共 %d 个。导出函数与方法有非空文档注释 %d / %d，未评估内容。\n", len(q.functions), q.docs, q.public)
			line("复杂度从 1 起，每个 if、for、非默认 case、&&、|| 加 1，排除匿名函数。建议复核超过 %d 的声明。\n", limit)
			hits := 0
			for _, fn := range q.functions {
				if fn.score > limit {
					line("- %s · %s · 复杂度 %d", analysis.Inline(fn.at), analysis.Inline(fn.name), fn.score)
					hits++
				}
			}
			line("\n共 %d 项建议。", hits)
		} else {
			line("缺少可分析源码，复杂度与文档覆盖未知。")
		}
	} else {
		line("未提供签出目录，文件漂移、复杂度与文档覆盖未知。")
	}
	line("\n## 负例依据\n")
	e.describe(v, line)
	line("\n## 公开承诺\n")
	var changes []struct {
		Slot, Port, Kind, Migration string
		Before, After               json.RawMessage
		Callers                     []string
	}
	switch {
	case v.Previous == nil:
		line("未提供比较基线。")
	case len(v.PublicChanges) == 0 || json.Unmarshal(v.PublicChanges, &changes) != nil:
		line("视图缺少公开承诺差异或格式无法识别。")
	default:
		line("相对 %s，BE 报告公开承诺变化 %d 项。\n", analysis.Inline(v.Previous.Root), len(changes))
		for _, c := range changes {
			line("- %s · %s · %s · 直接调用方 %s", analysis.Inline(c.Slot), analysis.Inline(c.Port), analysis.Inline(c.Kind), analysis.Inline(strings.Join(c.Callers, ", ")))
			line("  - %s → %s", analysis.Inline(string(c.Before)), analysis.Inline(string(c.After)))
			line("  - %s", analysis.Inline(c.Migration))
		}
	}
	return buf.Bytes()
}
