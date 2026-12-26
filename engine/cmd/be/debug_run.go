package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"time"

	"example.org/bubbleengine/cmd/be/internal/bed"
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/tree"
	"example.org/bubbleengine/internal/verify"
)

// Compile and run the native binary separately. A timeout must stop the
// target, not just a go command waiting for it. This is not an OS sandbox.
func runDebug(r *store.Repo, j bed.Project, timeout time.Duration) (*bed.Report, error) {
	env, err := verify.Conditions(r.Authority)
	if err != nil {
		return nil, err
	}
	parent, err := tree.Outside(r.Dir, filepath.Join(os.TempDir(), "be-debug"))
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(filepath.Dir(parent), "be-debug-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "src")
	if err = tree.EnsureDir(src); err != nil {
		return nil, err
	}
	if err = tree.WriteTree(src, emit.View{Files: j.Files}); err != nil {
		return nil, err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	exe := filepath.Join(dir, "bed.test.exe")
	pkg := filepath.Join(src, filepath.FromSlash(j.Dir))
	_, err = debugProcess(ctx, pkg, env.ProcessEnv(), env.Driver, "test", "-c", emit.ModuleMode(emit.View{Files: j.Files}), "-buildvcs=false", "-o", exe, ".")
	if err != nil {
		return nil, fmt.Errorf("debug build: %w", err)
	}
	data, err := debugProcess(ctx, pkg, env.ProcessEnv(), exe, "-test.run=^TestBubbleDebug$", "-test.v", "-test.timeout="+timeout.String())
	if err != nil {
		return nil, fmt.Errorf("debug run: %w", err)
	}
	return bed.Decode(data)
}

type debugOutput struct {
	data     bytes.Buffer
	overflow bool
}

// Write drains both pipes even after the diagnostic limit. A truncated
// frame must never be interpreted as a successful invocation.
func (b *debugOutput) Write(p []byte) (int, error) {
	n := min(len(p), (1<<20)-b.data.Len())
	if n < len(p) {
		b.overflow = true
	}
	b.data.Write(p[:n])
	return len(p), nil
}

func debugProcess(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = dir, env, 2*time.Second
	var out debugOutput
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if out.overflow {
		return nil, fmt.Errorf("debug output exceeded 1 MiB")
	}
	if err != nil {
		return nil, fmt.Errorf("%w\n%s", err, out.data.Bytes())
	}
	return out.data.Bytes(), nil
}
