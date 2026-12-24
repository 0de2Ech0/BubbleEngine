package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/model"
	"example.org/bubbleengine/internal/store"
	"example.org/bubbleengine/internal/tree"
	"example.org/bubbleengine/internal/verify"
)

const banner = "BubbleEngine"

const usage = `BubbleEngine · Go
  be --human COMMAND ...     中文摘要，默认输出 JSON。试试 be --human status --files
  be example DIRECTORY       write a runnable shipping example to a new directory
  be target --snapshot FILE --for OS/ARCH [--before FILE] [--test | --build SLOT --out NEW_DIRECTORY]
  be import SOURCE --id NAME --preview | --expect DIGEST    take in a Go project
  be init RECIPE             create a project in an empty directory
  be derive SLOT NEW_ID      publish a fork at an open position
  be replace SLOT REF        select a provider at an open position
  be mount SLOT SNAPSHOT     pin a standalone Go library in a composite
  be version                 identify the executable and snapshot format
  be inspect [SLOT]          show one position, its connections and checks
  be where FILE              locate a source or generated path
  be releases [ID]           list fixed versions, batches and active positions
  be status [--files]        show root, release count and optional file changes
  be read SLOT               preview the edited files of one position
  be publish SLOT... [--preview] [--tree]   test and release without adoption
  be publish SLOT... [--add SLOT:FILE ...]
  be publish SLOT [--from RECIPE | --snapshot FILE]
  be adopt SLOT=REF... [--preview]    verify and select together
  be graph                   inspect production and test dependencies
  be view [--plan FILE | --from REF --to REF] [--out FILE]
  be view --snapshot FILE [--before FILE] [--out FILE]
  be plan [--from FILE] --slot NAME=SOURCE | --select SLOT=REF | --copy OWNER:ID=TARGET:ID --out FILE
  be plan --bind OWNER=FILE | --update OWNER=FILE | --unbind OWNER=ID --out FILE
  be change FILE [--preview | --confirm DIGEST | --stage DIGEST]
  be change, unbind, adopt and adopt-check accept --withdraw DIGEST for explicit policy changes
  be publish-check RECIPE    certify examples and publish a verifier
  be adopt-check SLOT ID REF update a custom binding owned at SLOT
  be bind SLOT RULE.json     add a guarantee at its owner
  be unbind SLOT ID          withdraw a named guarantee
  be test --draft SLOT --from RECIPE    check one unpublished replacement
  be test [--force] [--at SLOT] [--internal | --external]
          [--draft SLOT ...] [--tree] [--add SLOT:FILE ...] [--timeout 30s]
  publish, adopt, derive, replace, mount, bind, unbind and adopt-check
  also accept --preview, --force and --timeout DURATION
  be export DIRECTORY        deliver native sources to a new directory
  be snapshot FILE [REF]     save the reachable assets for a new workspace
  be open FILE               expand a verified snapshot in an empty directory
  be team init OWNER PROFILE
  be team grant PERSON TASK SLOT PROFILE [--review] [--limit pure|read|report|unknown] [--test-limit pure|read|report|unknown]
  be team narrow PERSON SLOT [--limit KIND] [--test-limit KIND] | be team revoke PERSON
  be draft SLOT DIRECTORY    create a private package draft
  be stage DRAFT             freeze edits for review
  be proposal STAGE          show a staged diff
  be review STAGE [--publish]  independently verify, optionally publish without adoption
  be apply STAGE             finalize a reviewed candidate
  be team                    show members and scopes for BE_IDENTITY
  be recover                 complete an interrupted checkout
  be history                 list successful actions
`

type reply struct {
	Schema int    `json:"schema"`
	OK     bool   `json:"ok"`
	Data   any    `json:"data,omitempty"`
	Error  string `json:"error,omitempty"`
}

type result map[string]any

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
	dir, err := os.Getwd()
	var data any
	if err == nil {
		data, err = Run(dir, args)
	}
	out := reply{Schema: 1, OK: err == nil, Data: data}
	if err != nil {
		out.Error = err.Error()
	}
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
	if cmd == "target" {
		return targetCommand(dir, rest)
	}
	if cmd == "example" {
		if len(rest) != 1 {
			return nil, fmt.Errorf("example DIRECTORY")
		}
		return example(rest[0])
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
	if err := r.Commit(action, root, root, emit.View{}, v); err != nil {
		return nil, err
	}
	return result{"root": root, "verification": report}, nil
}
