package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"

	"example.org/bubbleengine/internal/tree"
	"example.org/bubbleengine/internal/verify"
)

func targetFlags(args []string) (map[string]string, error) {
	opts := map[string]string{}
	for len(args) > 0 {
		key := args[0]
		if opts[key] != "" {
			return nil, fmt.Errorf("duplicate %s", key)
		}
		args = args[1:]
		switch key {
		case "--test":
			opts[key] = "yes"
		case "--snapshot", "--before", "--for", "--build", "--out":
			if len(args) == 0 || args[0] == "" {
				return nil, fmt.Errorf("%s needs a value", key)
			}
			opts[key], args = args[0], args[1:]
		default:
			return nil, fmt.Errorf("unknown target option %q", key)
		}
	}
	at, dest, testing := opts["--build"], opts["--out"], opts["--test"] != ""
	if opts["--snapshot"] == "" || opts["--for"] == "" || (at == "") != (dest == "") || testing && at != "" {
		return nil, fmt.Errorf("target --snapshot FILE --for OS/ARCH [--before FILE] [--test | --build SLOT --out NEW_DIRECTORY]")
	}
	return opts, nil
}

// Target operations read an explicit snapshot. There is no workspace, no
// shared evidence ticket and no way to adopt a selection with this command.
func targetCommand(dir string, args []string) (any, error) {
	opts, err := targetFlags(args)
	if err != nil {
		return nil, err
	}
	at, dest, testing := opts["--build"], opts["--out"], opts["--test"] != ""
	target := emit.Target(opts["--for"])
	out := result{"version": 1, "language": "go", "target": target, "host": emit.Host, "state": "unsupported", "executed": false}
	if _, _, err := target.Pair(); err != nil {
		return out, err
	}
	out["state"] = "blocked"
	if dest != "" {
		if _, err := os.Stat(filepath.Join(dir, ".bubble")); !os.IsNotExist(err) {
			dest, err = tree.Outside(dir, dest)
			if err != nil {
				return out, err
			}
		}
		if _, err := os.Lstat(dest); !os.IsNotExist(err) {
			return out, fmt.Errorf("choose a new output directory: %s", dest)
		}
	}
	snap, err := snapshotView(opts["--snapshot"])
	if err != nil {
		return out, err
	}
	out["root"] = snap.Root
	v, err := emit.RenderFor(snap.Objects, snap.Root, target)
	if err != nil {
		return out, err
	}
	idx, err := verify.Analyze(v)
	if err != nil {
		return out, err
	}
	scope := []string{"."}
	rules := verify.Audit(v, idx, scope)
	out["architecture"] = rules
	if err = policy.Failure(rules); err != nil {
		return out, err
	}
	env, err := verify.ConditionsFor("snapshot/1", target)
	if err != nil {
		return out, err
	}
	plan, err := verify.Prepare(v, idx, env, verify.Options{Scope: scope, Force: true})
	if err != nil {
		return out, err
	}
	ports := verify.Public(v, idx)
	out["go"], out["environment"], out["abi"] = env.Go, env.ID, env.ABI
	out["files"], out["surfaces"], out["required"] = idx.ActiveFiles(), ports, plan.Report.Required
	out["inputs"] = idx.SourceInputs()
	if file := opts["--before"]; file != "" {
		prior, err := snapshotView(file)
		if err != nil {
			return out, err
		}
		old, err := emit.RenderFor(prior.Objects, prior.Root, target)
		if err != nil {
			return out, err
		}
		before, err := verify.Analyze(old)
		if err != nil {
			return out, err
		}
		out["previous"] = prior.Root
		out["rebuild"] = before.Build != idx.Build
		out["recheckSources"] = before.SourceInputs() != idx.SourceInputs()
		out["affected"] = verify.Impact(before, idx)
		out["publicChanges"] = verify.PublicChanges(verify.Public(old, before), ports, before, idx)
	}
	if at == "" && !testing {
		out["state"] = "planned"
		return out, nil
	}
	stop, release := signal.NotifyContext(context.Background(), os.Interrupt)
	defer release()
	ctx, cancel := context.WithTimeout(stop, 3*time.Minute)
	defer cancel()
	var binary []byte
	if testing {
		if len(plan.Report.Required) == 0 {
			return out, fmt.Errorf("no tests declared for %s", target)
		}
		plan.Decide(nil)
		_, err = plan.Execute(ctx)
		out["verification"] = plan.Report
		if len(plan.Report.Ran) > 0 {
			out["executed"], out["executor"] = true, emit.Host
			if err != nil {
				out["state"] = "failed"
			}
		}
	} else {
		binary, err = plan.Compile(ctx, at)
		out["processes"] = plan.Report.Processes
	}
	if err != nil {
		return out, err
	}
	if err = env.Recheck(); err != nil {
		return out, err
	}
	again, err := snapshotView(opts["--snapshot"])
	if err != nil {
		return out, err
	}
	if snap.Root != again.Root {
		return out, fmt.Errorf("snapshot changed during verification")
	}
	if err = ctx.Err(); err != nil {
		return out, err
	}
	if testing {
		out["state"] = "tested"
		return out, nil
	}
	name, err := writeArtifact(dest, target, binary)
	if err != nil {
		return out, err
	}
	out["state"], out["artifact"], out["sha256"] = "built", name, model.Digest(binary)
	return out, nil
}

func writeArtifact(dest string, target emit.Target, binary []byte) (string, error) {
	name := "app"
	if target == "windows/amd64" {
		name += ".exe"
	}
	if err := os.Mkdir(dest, 0755); err != nil {
		return "", err
	}
	file, err := os.OpenFile(filepath.Join(dest, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0755)
	if err != nil {
		return "", err
	}
	_, err = file.Write(binary)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	return name, nil
}
