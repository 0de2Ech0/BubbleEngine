package verify

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/tree"
)

// ActiveFiles lists the Go sources of project packages, including tests.
func (idx Index) ActiveFiles() []string { return model.Keys(idx.active) }

// SourceInputs explains the effect of source edits across targets. It is
// never an evidence key: version, policy and tool checks are still required.
func (idx Index) SourceInputs() string {
	groups := map[string][]string{}
	for id, u := range idx.Units {
		groups[id] = u.tests
	}
	return model.Digest(model.Encode([]any{idx.target, idx.Build, groups}))
}

// Compile produces a native command and checks that the target's test
// binaries can be compiled. This path never produces passing test events
// or writes proofs. The caller rechecks the frozen inputs before delivery.
func (p *Plan) Compile(ctx context.Context, at string) ([]byte, error) {
	main, err := p.view.Root.Find(at)
	if err != nil {
		return nil, err
	}
	if main.Go != "main" {
		return nil, fmt.Errorf("%s: expected a Go main package", at)
	}
	dir, err := os.MkdirTemp("", "be-target-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "src")
	if err = tree.WriteTree(src, p.view); err != nil {
		return nil, err
	}
	mode := emit.ModuleMode(p.view)
	if _, err = p.invoke(ctx, src, "build", "-o", os.DevNull, "-trimpath", "-buildvcs=false", mode, "./..."); err != nil {
		return nil, err
	}
	for _, id := range model.Keys(p.want) {
		u := p.idx.Units[id]
		if len(u.TestFiles) > 0 {
			if _, err = p.invoke(ctx, src, "test", "-c", "-o", os.DevNull, "-trimpath", "-buildvcs=false", mode, "./"+u.Dir); err != nil {
				return nil, err
			}
		}
	}
	file := filepath.Join(dir, "program")
	if _, err = p.invoke(ctx, src, "build", "-o", file, "-trimpath", "-buildvcs=false", mode, "./"+main.Dir); err != nil {
		return nil, err
	}
	if err = unchanged(src, p.view); err != nil {
		return nil, err
	}
	return os.ReadFile(file)
}
