package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"example.org/bubbleengine/cmd/be/internal/bed"
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/tree"
)

type debugOptions struct {
	bed.Request
	draft, run bool
	out        string
	timeout    time.Duration
}

func parseDebug(args []string) (debugOptions, error) {
	o := debugOptions{timeout: 45 * time.Second}
	o.Stubs = map[string]string{}
	flags := map[string]string{}
	for len(args) > 0 {
		k := args[0]
		args = args[1:]
		if flags[k] != "" {
			return o, fmt.Errorf("duplicate %s", k)
		}
		switch k {
		case "--run", "--raw", "--bench":
			flags[k] = "yes"
		case "--args", "--expect", "--stub", "--at", "--func", "--out", "--draft", "--timeout":
			if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "--") {
				return o, fmt.Errorf("missing %s value", k)
			}
			if k == "--stub" {
				if err := o.addStub(args[0]); err != nil {
					return o, err
				}
			} else {
				flags[k] = args[0]
			}
			args = args[1:]
		default:
			return o, fmt.Errorf("debug: unknown option %q", k)
		}
	}
	if err := o.target(flags); err != nil {
		return o, err
	}
	return o.execution(flags)
}

func (o *debugOptions) addStub(arg string) error {
	name, data, ok := strings.Cut(arg, "=")
	if !ok || name == "" || data == "" || o.Stubs[name] != "" {
		return fmt.Errorf("expected a distinct --stub NAME=JSON")
	}
	o.Stubs[name] = data
	return nil
}

func (o *debugOptions) target(f map[string]string) error {
	o.Function = f["--func"] != ""
	if o.Function == (f["--at"] != "") {
		return fmt.Errorf("choose --at SLOT.GIVE or --func SLOT.NAME")
	}
	loc := f["--at"] + f["--func"]
	o.At, o.Name, _ = strings.Cut(loc, ".")
	if o.At == "self" {
		o.At = "."
	}
	if o.At == "" || o.Name == "" {
		return fmt.Errorf("expected SLOT.NAME, use self for the root")
	}
	o.draft = f["--draft"] != ""
	if o.draft && f["--draft"] != o.At {
		return fmt.Errorf("--draft must name the debug slot %s", o.At)
	}
	o.Raw = o.Function || f["--raw"] != ""
	return nil
}

func (o debugOptions) execution(f map[string]string) (debugOptions, error) {
	o.run, o.out, o.Args = f["--run"] != "", f["--out"], f["--args"]
	o.Bench, o.Expect = f["--bench"] != "", f["--expect"]
	if o.Bench && (o.run || o.out == "" || o.Expect == "") || !o.Bench && o.Expect != "" {
		return o, fmt.Errorf("use --bench with --out and --expect only, without --run")
	}
	if !o.run && o.out == "" {
		return o, fmt.Errorf("debug requires --out NEW_DIR or explicit --run")
	}
	if (o.run || o.Bench) && o.Args == "" {
		o.Args = "[]"
	}
	if s := f["--timeout"]; s != "" {
		t, err := time.ParseDuration(s)
		if !o.run || err != nil || t <= 0 {
			return o, fmt.Errorf("--timeout requires --run and a positive duration")
		}
		o.timeout = t
	}
	return o, nil
}

// Only the requested occurrence may read its own handwritten draft. Its
// stripped version lives in the in-memory catalog for this command alone.
func debugDraft(r *store.Repo, v emit.View, at string) (emit.View, []bed.Watch, error) {
	d, err := tree.ReadDraft(r.Dir, v, at)
	if err != nil {
		return emit.View{}, nil, err
	}
	b, marks, err := bed.Strip(d.Asset)
	if err != nil {
		return emit.View{}, nil, err
	}
	choices := map[string]string{at: r.DB.Put(b)}
	ref, err := r.DB.SelectMany(r.State.Root, choices)
	if err != nil {
		return emit.View{}, nil, err
	}
	trial, err := emit.Render(r.DB, ref)
	if err != nil {
		return emit.View{}, nil, err
	}
	return trial, marks, emit.CheckTransition(v, trial, choices)
}

func debugCommand(r *store.Repo, v emit.View, args []string) (any, error) {
	o, err := parseDebug(args)
	if err != nil {
		return nil, err
	}
	var marks []bed.Watch
	if o.draft {
		v, marks, err = debugDraft(r, v, o.At)
		if err != nil {
			return nil, err
		}
	}
	j, err := bed.Build(v, o.Request, marks)
	if err != nil {
		return nil, err
	}
	data := o.describe(r.State.Root, v.Root.Ref, j, marks)
	if err := o.deliver(r, j, data); err != nil {
		return nil, err
	}
	return data, nil
}

func (o debugOptions) describe(selected, root string, j bed.Project, marks []bed.Watch) result {
	pkg := "."
	if j.Dir != "." {
		pkg = "./" + j.Dir
	}
	command := []string{"go", "test", "-count=1", "-run", "^TestBubbleDebug$", "-v", pkg}
	if o.Bench {
		command = []string{"go", "test", emit.ModuleMode(emit.View{Files: j.Files}), "-run=^$", "-bench=^BenchmarkBubble$", "-benchmem", pkg}
	}
	data := result{
		"advisory": true, "selected": selected, "root": root, "slot": j.Slot, "ref": j.Ref,
		"entry": o.Name, "signature": j.Signature, "raw": o.Raw, "function": o.Function, "draft": o.draft,
		"stubs": j.Stubs, "watches": marks, "files": model.Keys(j.Files),
		"command": command,
	}
	if o.Bench {
		data["benchmark"] = true
	}
	return data
}

func (o debugOptions) deliver(r *store.Repo, j bed.Project, data result) error {
	var err error
	if o.out != "" {
		o.out, err = debugDestination(r.Dir, o.out)
		if err != nil {
			return err
		}
	}
	if o.run {
		report, err := runDebug(r, j, o.timeout)
		if err != nil {
			return err
		}
		data["trace"] = report
	}
	if o.out != "" {
		if err = os.Mkdir(o.out, 0700); err != nil {
			return err
		}
		if err = tree.WriteTree(o.out, emit.View{Files: j.Files}); err != nil {
			return fmt.Errorf("incomplete debug project at %s: %w", o.out, err)
		}
		data["out"] = o.out
	}
	return nil
}

func debugDestination(project, name string) (string, error) {
	real, err := tree.Outside(project, name)
	if err != nil {
		return "", err
	}
	for _, dir := range strings.Split(filepath.ToSlash(real), "/") {
		if strings.EqualFold(dir, ".bubble") || strings.EqualFold(dir, ".git") {
			return "", fmt.Errorf("debug output cannot use a repository metadata directory")
		}
	}
	if _, err := os.Lstat(real); !os.IsNotExist(err) {
		return "", fmt.Errorf("debug requires a new destination at %s", real)
	}
	return real, nil
}

func showDebug(line func(string, ...any), d result) {
	line("隔离调试 · %s.%s · %s · 裸实现 %t · 不写测试证据", d["slot"], d["entry"], d["signature"], d["raw"])
	for _, s := range d["stubs"].([]emit.Stub) {
		line("  桩 %s → %s · %s · %v", s.Name, s.Provider, s.Signature, s.Failures)
	}
	if path, ok := d["out"].(string); ok {
		line("  %s", path)
		line("  %s", strings.Join(d["command"].([]string), " "))
	}
	if r, ok := d["trace"].(*bed.Report); ok {
		line("  入参 %s · 实调 %d 次 · %d ns", model.Encode(r.Args), r.Calls, r.ElapsedNS)
		for _, e := range r.Events {
			switch e.Phase {
			case "watch":
				line("  %s:%d · %s = %s", e.File, e.Line, e.Variable, e.Value)
			case "implementation", "stub":
				line("  %s %s %s · %s %s", e.Site, e.Phase, e.Action, model.Encode(e.Values), e.Error)
			default:
				line("  %s · %s/%s · %s #%d · %s", e.Site, e.Owner, e.Rule, e.Phase, e.Attempt, e.Action)
			}
		}
		if r.Truncated {
			line("  轨迹已截断")
		}
		line("  %s · 返回 %s · %s %s", r.Outcome, model.Encode(r.Values), r.Failure, r.Error)
	}
}
