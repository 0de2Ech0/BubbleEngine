package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"time"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/verify"
)

type settings struct {
	force   bool
	quick   bool
	timeout time.Duration
	mode    string
}

func checkFlags(args []string) (settings, []string, error) {
	var cfg settings
	var rest []string
	for len(args) > 0 {
		a := args[0]
		args = args[1:]
		switch a {
		case "--force":
			cfg.force = true
		case "--timeout":
			if len(args) == 0 {
				return cfg, nil, fmt.Errorf("missing timeout duration")
			}
			duration, err := time.ParseDuration(args[0])
			if err != nil || duration <= 0 {
				return cfg, nil, fmt.Errorf("invalid timeout %q", args[0])
			}
			args = args[1:]
			cfg.timeout = duration
		default:
			rest = append(rest, a)
		}
	}
	return cfg, rest, nil
}

func prepare(r *store.Repo, v emit.View, idx verify.Index, scope []string, cfg settings) (*verify.Plan, error) {
	conditions, err := verify.Conditions(r.Authority)
	if err != nil {
		return nil, err
	}
	return verify.Prepare(v, idx, conditions, verify.Options{Scope: scope, Force: cfg.force, Mode: cfg.mode, Quick: cfg.quick})
}

// The caller keeps the context alive until its commit or evidence update.
// A test result alone cannot move the current root.
func check(r *store.Repo, v emit.View, idx verify.Index, scope, affected []string, cfg settings) (verify.Verification, func(), error) {
	noop := func() {}
	findings := verify.Audit(v, idx, scope)
	if err := policy.Failure(findings); err != nil {
		return verify.Verification{Root: v.Root.Ref, Scope: scope, Architecture: findings, Quick: cfg.quick}, noop, err
	}
	plan, err := prepare(r, v, idx, scope, cfg)
	if err != nil {
		return verify.Verification{}, noop, err
	}
	plan.Report.Architecture = findings
	plan.Report.Affected = affected
	if cfg.timeout == 0 {
		cfg.timeout = 3 * time.Minute
	}
	stop, release := signal.NotifyContext(context.Background(), os.Interrupt)
	ctx, cancel := context.WithTimeout(stop, cfg.timeout)
	done := func() { cancel(); release() }
	if err := r.Reserve(plan.Decide); err != nil {
		return plan.Report, done, err
	}
	r.Proofs, err = plan.Execute(ctx)
	if err != nil {
		return plan.Report, done, err
	}
	guard(r, func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := plan.Env.Recheck(); err != nil {
			return err
		}
		return ctx.Err()
	})
	return plan.Report, done, nil
}

func testCommand(r *store.Repo, old emit.View, args []string) (any, error) {
	cfg, rest, err := checkFlags(args)
	if err != nil {
		return nil, err
	}
	var scope, drafts, options []string
	for len(rest) > 0 {
		arg := rest[0]
		rest = rest[1:]
		switch {
		case arg == "--quick" && !cfg.quick:
			cfg.quick = true
		case (arg == "--internal" || arg == "--external") && cfg.mode == "":
			cfg.mode = arg[2:]
		case arg == "--at" && scope != nil:
			return nil, fmt.Errorf("test: duplicate --at")
		case arg == "--at" && len(rest) > 0:
			scope = []string{rest[0]}
			rest = rest[1:]
		case arg == "--draft" && len(rest) > 0:
			drafts = append(drafts, rest[0])
			rest = rest[1:]
		case (arg == "--add" || arg == "--from") && len(rest) > 0:
			options = append(options, arg, rest[0])
			rest = rest[1:]
		case arg == "--tree" || arg == "--portable":
			options = append(options, arg)
		default:
			return nil, fmt.Errorf("test: unexpected option %q", arg)
		}
	}
	if len(options) > 0 && len(drafts) == 0 {
		return nil, fmt.Errorf("%s requires --draft SLOT", options[0])
	}
	if scope == nil {
		scope = []string{"."}
	}
	if err := protectFiles(r, old); err != nil {
		return nil, err
	}
	before, err := verify.Analyze(old)
	if err != nil {
		return nil, err
	}
	v, idx := old, before
	if len(drafts) != 0 {
		selected, err := selectedDrafts(r, old, drafts, options, false)
		if err != nil {
			return nil, err
		}
		root, err := r.DB.SelectMany(r.State.Root, selected)
		if err != nil {
			return nil, err
		}
		v, err = emit.Render(r.DB, root)
		if err != nil {
			return nil, err
		}
		if err = emit.CheckTransition(old, v, selected); err != nil {
			return nil, err
		}
		idx, err = verify.Analyze(v)
		if err != nil {
			return nil, err
		}
	}
	report, done, err := check(r, v, idx, scope, verify.Impact(before, idx), cfg)
	defer done()
	if err != nil {
		return report, err
	}
	return report, r.Complete()
}

func checkInitial(r *store.Repo, v emit.View) (verify.Verification, func(), error) {
	idx, err := verify.Analyze(v)
	if err != nil {
		return verify.Verification{}, func() {}, err
	}
	return check(r, v, idx, []string{"."}, model.Keys(idx.Units), settings{})
}
