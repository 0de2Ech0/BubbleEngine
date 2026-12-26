package main

import (
	"encoding/json"
	"example.org/bubbleengine/internal/repository/provenance"
	"fmt"
	"strings"

	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/repository/transfer"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/tree"
	"example.org/bubbleengine/internal/verify"
)

// Summarize the very same reply that automation receives. This projection
// never opens a workspace, authorizes an operation or runs another check.
func human(cmd string, r reply) string {
	var out strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&out, format+"\n", args...) }
	d, _ := r.Data.(result)
	if base, ok := r.Data.(map[string]any); ok {
		d = base
	}
	show := func(title string, list []string) {
		if len(list) > 0 {
			line("%s %d  %s", title, len(list), strings.Join(list, ", "))
		}
	}
	root, _ := d["root"].(string)
	if root != "" {
		line("根  %s", pin(root))
	}
	test, ran := r.verification()
	findings, _ := d["architecture"].([]policy.Finding)
	a, archiveResult := r.Data.(transfer.ArchiveReport)
	base, baselineResult := r.Data.(transfer.BaselineReport)
	tr, transferResult := r.Data.(transfer.TransferReport)
	receipts, ledger := r.Data.([]provenance.Delivery)
	switch {
	case r.OK && cmd == "explain":
		showExplanation(line, d)
	case r.OK && cmd == "debug":
		showDebug(line, d)
	case r.OK && baselineResult:
		line("接收库 %s · 历史位置 %d · %d 个已核对引用", base.Source, base.Position, len(base.Known))
		line("基线 SHA-256  %s", base.SHA256)
	case r.OK && ledger:
		line("外来交付回执 %d 条。采用历史另见 be history。", len(receipts))
		for _, d := range receipts {
			line("  %s · 来源 %s · 目标 %s · 新对象 %d · 来源操作 %d · 分叉 %d", d.ID, d.Source, d.Target, len(d.Added), len(d.History), len(d.Forks))
		}
	case transferResult:
		line("来源 %s → 接收库 %s · 来源核对 %s · 内容一致 %t", tr.Manifest.Source, tr.Manifest.Receiver, tr.Trust, tr.Consistent)
		line("目标 %s · 新增 %d · 复用 %d · 文件 %d · 包 %d 字节", tr.Manifest.Target, len(tr.New), len(tr.Reused), tr.Files, tr.Bytes)
		line("SHA-256  %s", tr.SHA256)
		show("授权缺口", tr.Unauthorized)
		show("缺失对象", tr.Missing)
		show("缺失操作", tr.MissingOperations)
		show("额外对象", tr.Extra)
		show("冲突操作", tr.Conflicts)
		for _, fork := range tr.Forks {
			line("分叉 %s → %s 与 %s", fork.Parent, fork.Existing, fork.Incoming)
		}
		switch {
		case tr.Duplicate:
			line("已持有，无新增。回执 %s", tr.Receipt)
		case tr.Committed:
			line("已入库，选择未改变。回执 %s", tr.Receipt)
		case r.OK && tr.Preview:
			line("预览，未生效。来源操作 %d 条。用 JSON 核对逐项清单。", len(tr.Manifest.History))
			if tr.Confirm != "" {
				line("确认摘要  %s", tr.Confirm)
			} else {
				line("须另行核对来源库和包摘要。")
			}
		case r.OK:
			line("已写出增量包。")
		}
	case r.OK && archiveResult:
		line("私有归档  %s  ·  %d 字节  ·  %s", a.Root, a.Bytes, a.Trust)
		line("来源导出规则  %s", a.Projection)
		line("来源 %s  ·  %d 个对象  ·  %d 条操作  ·  %d 条文件记录", a.Manifest.Source, len(a.Manifest.Objects), len(a.Manifest.History), len(a.Manifest.Files))
		line("SHA-256  %s", a.SHA256)
		show("未完成的工作", a.Manifest.Unfinished)
		show("目标平台导出差异", a.HostDifferences)
		switch {
		case a.Restored:
			line("已按原文件恢复。旧授权与验证缓存未启用。用 be status --files 检查，缺少生成文档时先运行 be repair-docs --preview。核对源码后运行 be test --force。")
		case a.Preview:
			line("只读盘点。未恢复，未执行项目代码。")
		default:
			line("已写入。包含私有内容，请单独保管并另行传递摘要。")
		}
	case !r.OK && d["committed"] == true:
		line("已提交，工作目录待恢复  %v  ·  be recover", d["pending"])
	case cmd == "change" && r.OK && d["stage"] != nil:
		line("已提交复核，尚未采用")
	case cmd == "review" && r.OK:
		line("复核完成，尚未采用")
	case cmd == "repair-docs" && r.OK:
		files, _ := d["generated"].(map[string]tree.GeneratedFile)
		if d["preview"] == true {
			line("预览 · 将补齐 %d 份文档，尚未写入", len(files))
			line("确认摘要  %v", d["digest"])
		} else {
			line("已补齐 %d 份文档，选版未改变", len(files))
		}
		for _, name := range model.Keys(files) {
			line("  %s  ·  %s  ·  %s", name, files[name].Slot, files[name].SHA256)
		}
	case d["preview"] == true:
		line("预览 · 未生效")
	case cmd == "target" && d["state"] != nil:
		state := map[string]string{"planned": "可安排构建 · 尚未验证", "unsupported": "不支持", "failed": "实跑失败", "blocked": "受阻 · 未取得通过", "built": "已构建 · 未运行", "tested": "目标机已实跑"}
		line("宿主 %v → 目标 %v  ·  %s", d["host"], d["target"], state[fmt.Sprint(d["state"])])
		if d["abi"] != nil {
			line("Go 工具链 %v  ·  %v", d["go"], d["abi"])
		}
		if list, ok := d["files"].([]string); ok {
			show("已选源码", list)
		}
		if list, ok := d["required"].([]string); ok {
			show("目标测试", list)
		}
		if d["previous"] != nil {
			line("需要重建 %v  ·  目标源码需重验 %v", d["rebuild"], d["recheckSources"])
			if list, ok := d["affected"].([]string); ok {
				show("按固定版本复核", list)
			}
		}
		if d["artifact"] != nil {
			line("产物 %v  ·  SHA-256 %v", d["artifact"], d["sha256"])
		}
	case !r.OK:
		line("%s · 未完成", cmd)
	case cmd == "version":
		line("%v %v  ·  %v  ·  %v  ·  快照格式 %v", d["name"], d["version"], d["platform"], d["go"], d["format"])
		line("SHA-256  %v", d["sha256"])
	case cmd == "status":
		line("已发布 %v 个版本  ·  成功操作 %v 次", d["published"], d["operations"])
		if f, ok := d["files"].(tree.Delta); ok {
			if len(f.Modified)+len(f.Missing)+len(f.Generated)+len(f.Untracked) == 0 {
				line("工作目录与选中版本一致")
			}
			show("已修改", f.Modified)
			show("缺失", f.Missing)
			show("生成文件差异", f.Generated)
			show("未跟踪", f.Untracked)
		}
	case cmd == "inspect":
		b, _ := d["asset"].(model.Bubble)
		line("位置 %v  ·  %v", d["slot"], d["ref"])
		if b.Doc != "" {
			line("%s", b.Doc)
		}
		if b.Effect != "" {
			line("声明能力  %s", b.Effect)
		}
		for _, s := range b.Slots {
			line("  %-14s %s", s.ID, pin(s.Ref))
		}
		for _, p := range b.Ports {
			line("  %-6s %s  %s", p.Dir, p.ID, p.Sig)
			for _, kind := range p.Failures {
				condition := ""
				if kind.RepeatSafe {
					condition = fmt.Sprintf("  ·  含首次最多 %d 次", kind.MaxAttempts)
				}
				if kind.MayRecover {
					condition += "  ·  允许恢复"
				}
				line("         %s  %s%s", kind.ID, kind.Code, condition)
			}
		}
		routes, _ := d["routes"].([]result)
		for _, e := range routes {
			line("  %v → %v", e["from"], e["to"])
		}
		for _, e := range b.Links {
			if strings.HasPrefix(e.Need, "self.") || strings.HasPrefix(e.Give, "self.") {
				continue
			}
			line("  %s → %s", e.Need, e.Give)
		}
		for _, c := range b.Bindings {
			if c.Timing == "run" {
				continue
			}
			line("  %s %s  ·  %s  ·  %s", c.Timing, c.ID, c.Target, pin(c.Check))
		}
		hooks, _ := d["hooks"].([]result)
		for _, h := range hooks {
			c, _ := h["binding"].(model.Binding)
			if c.Timing == "run" {
				params := ""
				for _, k := range model.Keys(c.With) {
					params += " " + k + "=" + c.With[k]
				}
				if c.Check == "minimum/1" || c.Check == "default/1" {
					params += fmt.Sprintf(" want=%d", c.Want)
				}
				if recovery, ok := h["recovery"].(result); ok {
					params += " " + pin(recovery["version"])
				}
				_, id, _ := strings.Cut(c.Target, ".")
				line("  %v.%s  %s  %s  ·  %s%s  ·  持有者 %v", h["position"], id, c.Phase, c.ID, c.Check, params, h["owner"])
			} else if h["owner"] != d["slot"] {
				line("  %s %s  ·  %s  ·  持有者 %v", c.Timing, c.ID, c.Target, h["owner"])
			}
		}
	case cmd == "releases":
		rows, _ := d["versions"].([]result)
		for _, v := range rows {
			line("%s  %v", v["ref"], v["slots"])
			if receipt, ok := v["receipt"].(string); ok {
				line("  来源回执 %s", receipt)
			}
		}
	case cmd == "where":
		line("%v  →  %v  ·  %v  ·  生成 %v", d["path"], d["slot"], d["ref"], d["generated"])
	case cmd == "plan" && d["file"] != nil:
		line("提案  %s  ·  %v 项编辑，未生效", d["file"], d["edits"])
		line("预览  be --human change \"%s\"", d["file"])
	case cmd == "graph":
		idx, _ := r.Data.(verify.Index)
		summarize := func(needs []verify.Requirement) string {
			set := map[string]bool{}
			for _, n := range needs {
				text := n.Kind
				if n.Read != "" {
					text += " " + n.Read
				}
				set[text] = true
			}
			if len(set) == 0 {
				return "–"
			}
			return strings.Join(model.Keys(set), ", ")
		}
		for _, id := range model.Keys(idx.Units) {
			u := idx.Units[id]
			e := idx.Effects[u.Owner]
			var deps []string
			for _, pkg := range u.Imports {
				if to := idx.Units[pkg]; to != nil {
					deps = append(deps, pin(to.Owner))
				}
			}
			line("  %-14s  生产 %s  ·  测试 %s", pin(u.Owner), summarize(e.Needs), summarize(e.TestNeeds))
			if len(deps) > 0 {
				line("                  → %s", strings.Join(deps, ", "))
			}
		}
		for _, t := range idx.ToolNeeds {
			line("工具  %-8s  %s", t.Kind, strings.Join(t.Via, " → "))
		}
	case cmd == "view":
		if d["file"] != nil {
			line("视图 v%v  ·  %v", d["version"], d["file"])
		} else {
			pos, _ := d["positions"].([]result)
			for _, p := range pos {
				line("  %-14s %s", pin(p["slot"]), pin(p["ref"]))
			}
		}
		surfaces, _ := d["surfaces"].(verify.Surfaces)
		var unknown []string
		for _, at := range model.Keys(surfaces) {
			for _, id := range model.Keys(surfaces[at].Ports) {
				if surfaces[at].Ports[id].Unknown != "" {
					unknown = append(unknown, at+"."+id)
				}
			}
		}
		show("尚未核实的公开类型", unknown)
	case cmd == "snapshot":
		line("固定快照  %v 个对象  ·  SHA-256 %v", d["objects"], d["sha256"])
	case cmd == "export":
		line("已导出 %v 个文件", d["files"])
	case cmd == "publish" || cmd == "derive":
		line("已发布，选择未移动")
		pins, _ := d["selections"].(map[string]string)
		for _, at := range model.Keys(pins) {
			line("  %s=%s", at, pins[at])
		}
	case cmd == "publish-check":
		line("契约版本  %v", d["ref"])
	case cmd == "test":
		line("验证通过  ·  %s", test.Mode)
	case d["candidate"] != nil || ran:
		line("%s · 完成", cmd)
	default:
		raw, _ := json.MarshalIndent(r.Data, "", "  ")
		line("%s", raw)
	}
	if candidate, ok := d["candidate"].(string); ok {
		line("候选  %s", pin(candidate))
		changes, _ := d["changes"].([]result)
		for _, c := range changes {
			tag := c["kind"]
			switch tag {
			case "ancestor":
				tag = "祖先引用"
			case "added":
				tag = "新增"
			case "removed":
				tag = "移除"
			case "edited":
				tag = "编辑"
			case "moved", "renamed":
				line("  %s  %v (%v) → %v (%v)  %s", map[string]string{"moved": "移动", "renamed": "重命名"}[tag.(string)], c["beforeSlot"], c["beforeDir"], c["slot"], c["afterDir"], pin(c["after"]))
				continue
			}
			line("  %v  %s  %s → %s", tag, pin(c["slot"]), pin(c["before"]), pin(c["after"]))
		}
		if writes, ok := d["writes"].([]tree.Write); ok {
			line("涉及工作文件 %d", len(writes))
		}
	}
	if changes, _ := d["publicChanges"].([]verify.PublicChange); len(changes) > 0 {
		titles := map[string]string{"capability": "能力", "new-need": "新增需求", "added": "新增", "removed": "删除", "identity": "类型身份", "shared-type": "共享类型", "direction": "方向", "failures": "失败类别", "unverified": "核实范围"}
		line("公开承诺  %d 项差异", len(changes))
		for _, c := range changes {
			target := c.Slot
			if c.Port != "" {
				target += "." + c.Port
			}
			if len(c.Callers) > 0 {
				target += "  ·  相关方 " + strings.Join(c.Callers, ", ")
			}
			line("  %s  %s  ·  %s", titles[c.Kind], target, c.Migration)
		}
	}
	if stage, ok := d["stage"].(string); ok {
		line("复核单  %s", stage)
	}
	if lost, ok := d["lost"].([]string); ok {
		show("受阻 · 会丢失使用方要求", lost)
		line("保留要求，或由有权者在持有位置明确撤回后重新预览。")
	}
	if lost, ok := d["withdrawals"].([]string); ok {
		show("涉及撤回", lost)
		if digest, ok := d["withdrawDigest"].(string); r.OK && ok && digest != "" {
			line("撤回摘要  %s", digest)
		}
	}
	if ran {
		if test.Root != "" && test.Root != root && test.Root != d["candidate"] {
			line("验证根  %s", pin(test.Root))
		}
		if findings == nil {
			findings = test.Architecture
		}
		show("范围", test.Scope)
		if test.Quick {
			line("局部快筛  ·  仅选关联的观察器和验证器  ·  保留整项目构建要求")
		}
		show("影响", test.Affected)
		explainChoices(line, test.Units)
		line("顶层必验 %d  ·  实跑 %d  ·  复用 %d  ·  进程 %d  ·  构建 %s", len(test.Required), declarations(test.Required, test.Ran), declarations(test.Required, test.Reused), len(test.Processes), test.Build)
		line("含子测试的事件  ·  实跑 %d  ·  复用 %d", len(test.Ran), len(test.Reused))
		if o := r.Observations; o != nil {
			line("本次命令 %d ms  ·  验证执行 %d ms", o.CommandMS, o.ExecuteMS)
			var slowest string
			for _, pkg := range model.Keys(o.PackagesMS) {
				if slowest == "" || o.PackagesMS[pkg] > o.PackagesMS[slowest] {
					slowest = pkg
				}
			}
			if slowest != "" {
				line("实测最慢包 %s  ·  %.3f ms", slowest, o.PackagesMS[slowest])
			}
		}
		if len(test.NotRun) > 0 {
			line("范围外未跑 %d", len(test.NotRun))
		}
		show("未配置", test.Unconfigured)
		show("跳过", test.Skipped)
		show("失败", test.Failed)
		show("受阻", test.Blocked)
	} else if f, ok := d["forecast"].(verify.Forecast); ok {
		impact, _ := d["affected"].([]string)
		show("影响", impact)
		explainChoices(line, f.Units)
		line("预计  ·  顶层必验 %d  ·  需运行 %d  ·  可复用 %d  ·  构建 %s", len(f.Required), len(f.WouldRun), declarations(f.Required, f.Reusable), f.Build)
	}
	missingBinding := false
	for _, f := range findings {
		if f.Status == "pass" {
			continue
		}
		loc := f.At
		if f.Port != "" {
			loc += "." + f.Port
		}
		reason := f.Reason
		if text, ok := strings.CutPrefix(reason, "missing "); ok {
			var need model.Fact
			if json.Unmarshal([]byte(text), &need) == nil {
				switch need["kind"] {
				case "surface":
					reason = fmt.Sprintf("位置 %s 的公开承诺不再匹配。保留旧版，或核对差异后由持有者更新约束。", need["at"])
				case "binding":
					missingBinding = true
					fields := []string{strings.TrimSpace("缺少 " + need["timing"] + " 契约")}
					if check := need["check"]; check != "" {
						fields[0] += " " + pin(check)
					}
					for _, field := range [][2]string{{"owner", "持有者"}, {"id", "名称"}, {"phase", "阶段"}, {"probe", "探针"}, {"input", "输入"}, {"want", "期望"}} {
						if value := need[field[0]]; value != "" {
							fields = append(fields, field[1]+" "+pin(value))
						}
					}
					reason = strings.Join(fields, "，")
				}
			}
		}
		line("受阻  %s  ·  %s/%s  ·  %s", loc, f.Owner, f.Rule, reason)
	}
	if blocked, ok := d["blocked"].(string); ok {
		if len(findings) == 0 {
			line("受阻  %s", blocked)
		}
		if d["proposal"] != nil {
			line("用 be view --plan FILE --out VIEW 定位缺口，修复后重新预览。")
			if missingBinding {
				line("需补挂时，在要求的持有位置用 be plan --from FILE --bind OWNER=RULE.json --out NEW，再用 be change NEW 预览。")
			}
		} else {
			line("先修复候选，再重新预览。")
		}
	} else if digest, ok := d["digest"].(string); ok && r.OK && d["preview"] == true {
		line("请核对完整提案。确认摘要  %s", digest)
	}
	if warning, ok := d["evidenceWarning"].(string); ok {
		line("证据提醒  %s", warning)
	}
	if r.Error != "" && (d["blocked"] == nil || !strings.HasSuffix(r.Error, fmt.Sprint(d["blocked"]))) {
		line("原因  %s", r.Error)
		if strings.Contains(r.Error, "conflicting automatic retries") {
			line("用 be inspect 核对两处持有者。保留一处 retry/1，另一处只声明许可或观察。")
		}
		if strings.Contains(r.Error, "ambiguous order") {
			line("同一持有者在同一阶段有多条规则时，分别指定不同的正整数 with.order。")
		}
	}
	return out.String()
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

func explainChoices(line func(string, ...any), units map[string]verify.Decision) {
	reasons := map[string][]string{}
	for _, id := range model.Keys(units) {
		u := units[id]
		if u.Evidence != "" {
			continue
		}
		reason := u.Reason
		switch {
		case strings.HasPrefix(reason, "untracked effects via "):
			reason = "存在未核实的外部效果"
		case reason == "forced":
			reason = "强制重验"
		case reason == "no evidence":
			reason = "暂无证据"
		case reason == "different inputs or invalid events":
			reason = "输入变化或证据无效"
		}
		reasons[reason] = append(reasons[reason], pin(u.Slot))
	}
	for _, reason := range model.Keys(reasons) {
		line("  %s  ·  %s", reason, strings.Join(reasons[reason], ", "))
	}
}

// Short pins are display labels only. Commands taking a ref require its full value.
func pin(value any) string {
	s, _ := value.(string)
	if s == "" {
		return "–"
	}
	if i := strings.LastIndexByte(s, '@'); i >= 0 && len(s)-i == 65 {
		return s[:i+11] + "…"
	}
	return s
}
