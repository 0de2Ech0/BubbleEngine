package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/repository/transfer"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/tree"
	"example.org/bubbleengine/internal/verify"
)

const banner = "BubbleEngine"
const release = "0.7.0-beta"

const usage = `BubbleEngine · Go
  be --human COMMAND ...     中文摘要，默认输出 JSON。试试 be --human status --files

Start · 任选一个入口
  be open FILE               expand a verified snapshot in an empty directory
  be import SOURCE --id NAME [--portable] --preview | --expect DIGEST
  be init RECIPE             create a project in an empty directory

Daily · 核对工作树，验证草稿，预览后发布和采用
  be status [--files]        show root, release count and optional file changes
  be test [--force] [--at SLOT [--quick]] [--internal | --external]
          [--draft SLOT ...] [--tree] [--add SLOT:FILE ...] [--timeout 30s]
          --quick selects related helpers only at a non-root site. Build remains project-wide.
  be publish SLOT... [--preview] [--tree]   test and release without adoption
  be adopt SLOT=REF... [--preview]    verify and select together
  be export DIRECTORY        deliver native sources to a new directory
  be snapshot FILE [REF]     save the reachable assets for a new workspace
  Replace REF with the full reference returned by publication. Repeat without --preview to apply.

Inspect · 查看位置和来源
  be version                 identify the executable and snapshot format
  be inspect [SLOT]          show one position, its connections and checks
  be where FILE              locate a source or generated path
  be releases [ID]           list fixed versions, batches and active positions
  be read SLOT               preview the edited files of one position
  be graph                   inspect production and test dependencies
  be view [--plan FILE | --from REF --to REF] [--out FILE]
  be view --snapshot FILE [--before FILE] [--out FILE]
  be history                 list successful actions

Changes · 更改组件、要求与布局
  be publish SLOT... [--add SLOT:FILE ...]
  be publish SLOT [--from RECIPE | --snapshot FILE]
  be publish . --portable [--preview]   package the selected project without drafts
  be test --draft SLOT --from RECIPE    check one unpublished replacement
  be test --draft . --portable          check packing of the whole selected root
  be derive SLOT NEW_ID      publish a fork at an open position
  be replace SLOT REF        select a provider at an open position
  be mount SLOT SNAPSHOT     pin a standalone Go library in a composite
  publish, adopt, derive, replace, mount, bind, unbind and adopt-check
  also accept --preview, --force and --timeout DURATION
  be plan [--from FILE] --slot NAME=SOURCE | --select SLOT=REF | --copy OWNER:ID=TARGET:ID --out FILE
  be plan --bind OWNER=FILE | --update OWNER=FILE | --unbind OWNER=ID --out FILE
  be plan --move SLOT=DIR | --relocate OLD=NEW[:DIR] --out FILE
  be plan --portable REF --out FILE     review a published migration or reversal
  be plan --target OWNER:NAME=SLOT | --untarget OWNER:NAME --out FILE
  be plan --link OWNER:NEED=GIVE | --unlink OWNER:NEED --out FILE
  be change FILE [--preview | --confirm DIGEST | --stage DIGEST]
  be change, unbind, adopt and adopt-check accept --withdraw DIGEST for explicit policy changes
  be publish-check RECIPE    certify examples and publish a verifier
  be adopt-check SLOT ID REF update a custom binding owned at SLOT
  be bind SLOT RULE.json     add a guarantee at its owner
  be unbind SLOT ID          withdraw a named guarantee

Diagnostics · 解释、隔离调试与跨平台检查
  be explain [--at SLOT [--quick]] [--draft SLOT | --from REF | --plan FILE]
             [--limit KIND] [--test-limit KIND]   read-only forecast, input deltas and rule owners
  be debug (--at SLOT.GIVE | --func SLOT.NAME) [--raw] [--draft SLOT]
           [--args JSON_ARRAY] [--stub NAME=JSON ...] [--out NEW_DIR] [--run [--timeout 45s]]
           [--bench --expect JSON --out NEW_DIR]   native Go benchmark, incompatible with --run
           Native diagnostic only. Use --run only with trusted code. No test evidence.
  be target --snapshot FILE --for OS/ARCH [--before FILE] [--test | --build SLOT --out NEW_DIRECTORY]

Team · 授权与独立审阅
  be team                    show members and scopes for BE_IDENTITY
  be team init OWNER PROFILE
  be team grant PERSON TASK SLOT PROFILE [--review] [--limit pure|read|report|unknown] [--test-limit pure|read|report|unknown]
  be team narrow PERSON SLOT [--limit KIND] [--test-limit KIND] | be team revoke PERSON
  be draft SLOT DIRECTORY    create a private package draft
  be stage DRAFT             freeze edits for review
  be proposal STAGE          show a staged diff
  be review STAGE [--publish]  independently verify, optionally publish without adoption
  be apply STAGE             finalize a reviewed candidate

Offline · 备份、交换与恢复
  be backup FILE | --preview    full private history, work files and records
  be archive FILE [--sha256 DIGEST]   inspect without running project code
  be restore FILE NEW_DIR --sha256 DIGEST [--owner NAME NEW_PROFILE]
  be baseline OUT (--all | --empty | --have REF ...)   list verified releases
  be bundle BASE --target REF (--all | --allow REF ...) [--history FIRST:LAST]
            [--out NEW_FILE --confirm DIGEST]   preview by default
  be receive BASE FILE [--from SOURCE --sha256 SHA256 [--confirm DIGEST]]
  be deliveries              list local receipts and separate source branches
  be recover                 complete an interrupted checkout
  be repair-docs --preview | --expect DIGEST   create only missing generated documents
`

type reply struct {
	Schema       int           `json:"schema"`
	OK           bool          `json:"ok"`
	Data         any           `json:"data,omitempty"`
	Error        string        `json:"error,omitempty"`
	Observations *measurements `json:"observations,omitempty"`
}

type result map[string]any

// A final check or write can fail after verification has finished. Keep
// the report, but only return the operation's success fields on success.
func (success result) afterCommit(report verify.Verification, err error) (any, error) {
	if err != nil {
		return report, err
	}
	success["verification"] = report
	return success, nil
}

type measurements struct {
	CommandMS int64 `json:"commandMs"`
	verify.Observations
}

func (r reply) verification() (verify.Verification, bool) {
	switch d := r.Data.(type) {
	case verify.Verification:
		return d, true
	case result:
		v, ok := d["verification"].(verify.Verification)
		return v, ok
	case map[string]any:
		v, ok := d["verification"].(verify.Verification)
		return v, ok
	}
	return verify.Verification{}, false
}

func response(data any, err error, duration time.Duration) reply {
	out := reply{Schema: 1, OK: err == nil, Data: data}
	if err != nil {
		out.Error = err.Error()
	}
	if v, ok := out.verification(); ok && v.Observations != nil {
		out.Observations = &measurements{CommandMS: duration.Milliseconds(), Observations: *v.Observations}
	}
	return out
}

func main() {
	args := os.Args[1:]
	brief := len(args) > 0 && args[0] == "--human"
	if brief {
		args = args[1:]
	}
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Print(usage)
		return
	}
	start := time.Now()
	dir, err := os.Getwd()
	var data any
	if err == nil {
		data, err = Run(dir, args)
	}
	out := response(data, err, time.Since(start))
	if brief {
		_, err = fmt.Print(human(args[0], out))
	} else {
		err = json.NewEncoder(os.Stdout).Encode(out)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if !out.OK {
		os.Exit(3)
	}
}

func Run(dir string, args []string) (any, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("missing command")
	}
	cmd, rest := args[0], args[1:]
	if cmd == "archive" || cmd == "restore" {
		return archiveCommand(cmd, rest)
	}
	if cmd == "target" {
		return targetCommand(dir, rest)
	}
	if cmd == "version" && len(rest) == 0 {
		return version()
	}
	if cmd == "view" {
		return projectView(dir, rest)
	}
	if cmd == "import" {
		return importGo(dir, rest)
	}
	if cmd == "recover" && len(rest) == 0 {
		return store.Recover(dir)
	}
	if (cmd == "init" || cmd == "open") && len(rest) == 1 {
		return initialize(dir, cmd, rest[0])
	}
	r, err := store.OpenRepo(dir)
	if err != nil {
		return nil, err
	}
	if err := enter(r, cmd, rest); err != nil {
		return nil, err
	}
	state := r.State
	switch cmd {
	case "repair-docs":
		return repairDocs(r, rest)
	case "baseline", "bundle", "receive", "deliveries":
		return exchangeCommand(r, cmd, rest)
	case "backup":
		if len(rest) != 1 || rest[0] == "" {
			return nil, fmt.Errorf("backup FILE | --preview")
		}
		if rest[0] == "--preview" {
			return transfer.Backup(r, "", release)
		}
		if strings.HasPrefix(rest[0], "--") {
			return nil, fmt.Errorf("unknown backup option %q", rest[0])
		}
		return transfer.Backup(r, rest[0], release)
	case "snapshot":
		if len(rest) == 1 {
			return r.SaveSnapshot(rest[0], state.Root)
		}
		if len(rest) == 2 {
			return r.SaveSnapshot(rest[0], rest[1])
		}
		return nil, fmt.Errorf("snapshot FILE [REF]")
	case "status":
		out := result{"root": state.Root, "published": len(state.Published), "operations": len(state.History)}
		if len(rest) == 0 {
			return out, nil
		}
		if len(rest) != 1 || rest[0] != "--files" {
			return nil, fmt.Errorf("status [--files]")
		}
		v, err := emit.Render(r.DB, state.Root)
		if err != nil {
			return nil, err
		}
		out["files"], err = tree.Changes(dir, v)
		return out, err
	case "history":
		if len(rest) != 0 {
			return nil, fmt.Errorf("history takes no arguments")
		}
		return state.History, nil
	case "inspect", "where", "releases":
		return navigate(r, cmd, rest)
	}
	v, err := emit.Render(r.DB, state.Root)
	if err != nil {
		return nil, err
	}
	if state.Team != nil {
		switch {
		case cmd == "draft" && len(rest) == 2:
			return newDraft(r, v, rest[0], rest[1])
		case cmd == "stage" && len(rest) == 1:
			return stage(r, v, rest[0])
		case (cmd == "proposal" || cmd == "review" || cmd == "apply") && len(rest) == 1:
			return candidate(r, v, cmd, rest[0], false)
		case cmd == "review" && len(rest) == 3 && rest[1] == "--withdraw":
			return candidate(r, v, cmd, rest[0], false, rest[2])
		case cmd == "review" && len(rest) == 2 && rest[1] == "--publish":
			return candidate(r, v, cmd, rest[0], true)
		}
	}
	if cmd == "plan" {
		return makePlan(r, v, rest)
	}
	if cmd == "change" {
		return changePlan(r, v, rest)
	}
	if cmd == "team" {
		return membership(r, v, rest)
	}
	if cmd == "derive" || cmd == "replace" {
		return provider(r, v, cmd, rest)
	}
	if cmd == "publish-check" && len(rest) == 1 {
		return publishCheck(r, v, rest[0])
	}
	switch cmd {
	case "mount", "adopt-check", "bind", "unbind":
		c, pos, err := changeFlags(cmd, rest)
		if err != nil {
			return nil, err
		}
		switch {
		case cmd == "mount" && len(pos) == 2:
			return mount(r, v, c, pos[0], pos[1])
		case cmd == "adopt-check" && len(pos) == 3:
			return adoptCheck(r, v, c, pos[0], pos[1], pos[2])
		case (cmd == "bind" || cmd == "unbind") && len(pos) == 2:
			return changeBinding(r, v, c, pos[0], pos[1])
		}
		return nil, fmt.Errorf("%s: see be help", cmd)
	}
	if cmd == "test" {
		return testCommand(r, v, rest)
	}
	if cmd == "explain" {
		return explainCommand(r, v, rest)
	}
	if cmd == "debug" {
		return debugCommand(r, v, rest)
	}
	if cmd == "graph" && len(rest) == 0 {
		return verify.Analyze(v)
	}
	if cmd == "publish" || cmd == "adopt" {
		return selectVersions(r, v, cmd, rest)
	}
	if len(rest) != 1 {
		return nil, fmt.Errorf("%s: see be help", cmd)
	}
	arg := rest[0]
	switch cmd {
	case "read":
		return tree.ReadDraft(dir, v, arg)
	case "export":
		if err := Export(arg, v); err != nil {
			return nil, err
		}
		return result{"root": state.Root, "files": len(v.Files)}, nil
	}
	return nil, fmt.Errorf("unknown command %q", cmd)
}

func Export(target string, v emit.View) error {
	name, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	if err := os.Mkdir(name, 0755); err != nil {
		return err
	}
	return tree.WriteTree(name, v)
}

func newTarget(dir string, inPlace bool) (*store.Repo, error) {
	r := store.NewRepo(dir)
	if err := r.CanStart(); err != nil {
		return nil, err
	}
	if !inPlace {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.Name() != ".bubble" {
				return nil, fmt.Errorf("new project needs an empty directory")
			}
		}
	}
	return r, nil
}

func initialize(dir, action, file string) (any, error) {
	r, err := newTarget(dir, false)
	if err != nil {
		return nil, err
	}
	var root string
	if action == "open" {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		s, err := store.DecodeSnapshot(data)
		if err != nil {
			return nil, err
		}
		protectDocument(r, file, "snapshot", data)
		r.DB = s.Objects
		root = s.Root
	} else {
		root, err = tree.LoadRecipe(file, r.DB)
		guard(r, func() error {
			current, err := tree.LoadRecipe(file, model.Catalog{})
			if err != nil {
				return fmt.Errorf("initial source changed: %w", err)
			}
			if current != root {
				return fmt.Errorf("initial source changed during verification")
			}
			return nil
		})
	}
	if err != nil {
		return nil, err
	}
	return startProject(r, action, root)
}

func startProject(r *store.Repo, action, root string) (any, error) {
	v, err := emit.Render(r.DB, root)
	if err != nil {
		return nil, err
	}
	if err := protectFiles(r, emit.View{}); err != nil {
		return nil, err
	}
	report, done, err := checkInitial(r, v)
	defer done()
	if err != nil {
		return report, err
	}
	err = r.Commit(action, root, root, emit.View{}, v)
	return result{"root": root}.afterCommit(report, err)
}
