package verify

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"time"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/tree"
)

func (p *Plan) invoke(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, p.Env.Driver, args...)
	cmd.Dir = dir
	cmd.Env = p.Env.env
	cmd.WaitDelay = 2 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	start := time.Now()
	data, err := cmd.Output()
	code := -1
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	p.Report.Processes = append(p.Report.Processes, Process{args, time.Since(start).Milliseconds(), code})
	if o := p.Report.Observations; o != nil {
		var cpu *CPUTime
		if s := cmd.ProcessState; s != nil {
			cpu = &CPUTime{UserUS: s.UserTime().Microseconds(), SystemUS: s.SystemTime().Microseconds()}
		}
		o.ProcessCPU = append(o.ProcessCPU, cpu)
	}
	if ctx.Err() != nil {
		return data, ctx.Err()
	}
	if err != nil {
		return data, fmt.Errorf("go %s: %w %s", args[0], err, stderr.String())
	}
	return data, nil
}

func unchanged(dir string, v emit.View) error {
	files, err := tree.ScanFiles(dir)
	if err != nil {
		return err
	}
	if len(files) != len(v.Files) {
		return fmt.Errorf("verification changed the frozen file set")
	}
	for _, name := range model.Keys(files) {
		if tree.Fingerprint(v, name) != model.Digest(files[name]) {
			return fmt.Errorf("verification modified frozen input %s", name)
		}
	}
	return nil
}

// Execute returns unpublished receipts. Only the enclosing transaction can
// promote them after its final comparison with the live workspace.
func (p *Plan) Execute(ctx context.Context) (proofs map[string][]byte, err error) {
	r := &p.Report
	start := time.Now()
	r.Observations = &Observations{}
	defer func() { r.Observations.ExecuteMS = time.Since(start).Milliseconds() }()
	defer p.assignClaims()
	defer func() {
		if err != nil {
			proofs = nil
			for _, name := range r.Required {
				if !slices.Contains(r.Ran, name) && !slices.Contains(r.Reused, name) {
					r.Blocked = append(r.Blocked, name)
				}
			}
			if len(r.Blocked) == 0 && len(r.Skipped) == 0 && len(r.Failed) == 0 {
				r.Blocked = append(r.Blocked, "verification")
			}
		}
	}()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if p.Env.Platform != string(emit.Host) {
		return nil, fmt.Errorf("execution host %s cannot run %s tests", emit.Host, p.Env.Platform)
	}
	proofs = map[string][]byte{}
	if r.Build == "reused" && len(p.run) == 0 {
		return proofs, nil
	}
	dir, err := os.MkdirTemp("", "be-test-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err = tree.WriteTree(dir, p.view); err != nil {
		return nil, err
	}
	mode := emit.ModuleMode(p.view)
	if r.Build != "reused" {
		_, err = p.invoke(ctx, dir, "build", "-o", os.DevNull, "-trimpath", "-buildvcs=false", mode, "./...")
		if err != nil {
			r.Build = "failed"
			if ctx.Err() != nil {
				r.Build = "cancelled"
			}
			return nil, err
		}
		r.Build = "built"
		proofs[buildID] = p.record(buildID, p.buildKey, []byte(buildSuccess))
	}
	if len(p.run) > 0 {
		if err := p.test(ctx, dir, mode, proofs); err != nil {
			return nil, err
		}
	}
	if err := unchanged(dir, p.view); err != nil {
		return nil, err
	}
	return proofs, ctx.Err()
}

func (p *Plan) test(ctx context.Context, dir, mode string, proofs map[string][]byte) error {
	args := []string{"test", "-trimpath", "-buildvcs=false", mode, "-json", "-count=1"}
	if deadline, ok := ctx.Deadline(); ok {
		args = append(args, "-timeout", max(time.Millisecond, time.Until(deadline)).String())
	}
	switch p.options.Mode {
	case "external":
		args = append(args, "-run", "^TestBE(External|Shared)_")
	case "internal":
		args = append(args, "-skip", "^TestBEExternal_")
	}
	for _, id := range p.run {
		target := p.idx.Units[id].Dir
		if target != "." {
			target = "./" + target
		}
		args = append(args, target)
	}
	data, testErr := p.invoke(ctx, dir, args...)
	events, err := testResults(data, testErr == nil, p.Report.Observations)
	r := &p.Report
	r.Passed = events.Passed
	r.Ran = events.Ran
	r.Skipped = events.Skipped
	r.Failed = events.Failed
	for _, pkg := range events.Unconfigured {
		if len(p.want[pkg]) == 0 {
			r.Unconfigured = append(r.Unconfigured, pkg)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if testErr != nil {
		return fmt.Errorf("%v\n%w", testErr, err)
	}
	if err != nil {
		return err
	}
	for _, id := range p.run {
		if err := confirm(events, id, p.want[id]); err != nil {
			return err
		}
		receipt := r.Units[id]
		raw := pack(receipt.Inputs, events.streams[id])
		receipt.Evidence = model.Digest(raw)
		r.Units[id] = receipt
		if p.options.Mode == "all" {
			proofs[id] = p.record(id, receipt.Inputs, events.streams[id])
		}
	}
	if len(events.finished) != len(p.run) {
		return fmt.Errorf("unexpected package outside the verification plan")
	}
	return nil
}
