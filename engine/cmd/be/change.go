package main

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"example.org/bubbleengine/cmd/be/internal/bed"
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/tree"
	"example.org/bubbleengine/internal/verify"
)

// A proposal has one trial root. Publication moves no working selection.
// Adoption checks the complete proposal, never an intermediate choice.
type change struct {
	request  *model.Proposal
	managed  *store.Event
	cfg      settings
	action   string
	trial    string
	selected map[string]string
	withdraw string
	preview  bool
}

func guard(r *store.Repo, fn func() error) {
	prior := r.Guard
	r.Guard = func() error {
		if prior != nil {
			if err := prior(); err != nil {
				return err
			}
		}
		return fn()
	}
}

func changeFlags(action string, args []string) (change, []string, error) {
	cfg, rest, err := checkFlags(args)
	c := change{action: action, cfg: cfg, selected: map[string]string{}}
	var positional []string
	for len(rest) > 0 {
		arg := rest[0]
		rest = rest[1:]
		if arg == "--withdraw" {
			if c.withdraw != "" || len(rest) == 0 || len(rest[0]) != 64 {
				return c, nil, fmt.Errorf("expected --withdraw DIGEST")
			}
			c.withdraw = rest[0]
			rest = rest[1:]
			continue
		}
		if arg == "--preview" && !c.preview {
			c.preview = true
		} else {
			positional = append(positional, arg)
		}
	}
	return c, positional, err
}

// A batch can include new files, but only at its explicit positions.
// Tree expansion and external inputs belong to a single publication.
func publicationOptions(names, options []string) (map[string][]string, error) {
	groups := map[string][]string{}
	if len(names) == 1 {
		groups[names[0]] = options
		return groups, nil
	}
	for _, name := range names {
		groups[name] = nil
	}
	for len(options) > 0 {
		if len(options) < 2 || options[0] != "--add" {
			return nil, fmt.Errorf("publish multiple positions: expected --add SLOT:FILE")
		}
		owner, _, _ := strings.Cut(options[1], ":")
		if _, ok := groups[owner]; !ok {
			return nil, fmt.Errorf("publish: unselected owner %q", owner)
		}
		groups[owner] = append(groups[owner], options[:2]...)
		options = options[2:]
	}
	return groups, nil
}

// Tests and publication use the same explicit file selection. An untracked
// name alone does not pin its contents. Check the complete choices again
// inside the writer lock, even on a warm test.
func selectedDrafts(r *store.Repo, old emit.View, names, options []string, publishing bool) (map[string]string, error) {
	bySlot, err := publicationOptions(names, options)
	if err != nil {
		return nil, err
	}
	read := func() (map[string]string, error) {
		choices := map[string]string{}
		for _, at := range names {
			if choices[at] != "" {
				return nil, fmt.Errorf("duplicate position %q", at)
			}
			d, err := publication(r, old, at, bySlot[at])
			if err != nil {
				return nil, err
			}
			if publishing && len(d.Changed) == 0 {
				return nil, fmt.Errorf("%s: no edits", at)
			}
			// Only a native draft has a debug overlay. Fixed inputs and
			// publication always use the unmodified, reviewed bytes.
			opts := bySlot[at]
			if !publishing && len(d.Changed) > 0 && !slices.Contains(opts, "--from") && !slices.Contains(opts, "--snapshot") && !slices.Contains(opts, "--portable") {
				p, err := old.Root.Find(at)
				if err != nil {
					return nil, err
				}
				d.Asset, err = bed.StripTree(r.DB, d.Asset, p.Bubble)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", at, err)
				}
			}
			choices[at] = r.DB.Put(d.Asset)
		}
		return choices, nil
	}
	choices, err := read()
	if err != nil {
		return nil, err
	}

	guard(r, func() error {
		current, err := read()
		if err != nil {
			return err
		}
		if !maps.Equal(current, choices) {
			return fmt.Errorf("draft changed during verification")
		}
		return nil
	})
	return choices, nil
}

func selectVersions(r *store.Repo, old emit.View, action string, args []string) (any, error) {
	c, args, err := changeFlags(action, args)
	if err != nil {
		return nil, err
	}
	var names, options []string
	for _, arg := range args {
		if len(options) > 0 || strings.HasPrefix(arg, "--") {
			options = append(options, arg)
		} else {
			names = append(names, arg)
		}
	}
	if len(names) == 0 || len(options) > 0 && action == "adopt" {
		return nil, fmt.Errorf("%s: see be help", action)
	}
	if action == "adopt" {
		for _, arg := range names {
			at, ref, ok := strings.Cut(arg, "=")
			if !ok || c.selected[at] != "" {
				return nil, fmt.Errorf("expected unique SLOT=REF, got %q", arg)
			}
			if _, err := r.Load(ref); err != nil {
				return nil, err
			}
			c.selected[at] = ref
		}
	} else {
		c.selected, err = selectedDrafts(r, old, names, options, true)
		if err != nil {
			return nil, err
		}
	}
	root, err := r.DB.SelectMany(r.State.Root, c.selected)
	if err != nil {
		return nil, fmt.Errorf("%s %v: %w", action, c.selected, err)
	}
	c.trial = root
	return evaluate(r, old, c)
}

func protectFiles(r *store.Repo, old emit.View) error {
	mark, err := tree.Freeze(r.Dir, old)
	if err != nil {
		return err
	}
	guard(r, func() error {
		now, err := tree.Freeze(r.Dir, old)
		if err != nil {
			return err
		}
		if now != mark {
			return fmt.Errorf("working files changed during verification, retry")
		}
		return nil
	})
	return nil
}

func evaluate(r *store.Repo, old emit.View, c change) (any, error) {
	next, err := emit.Render(r.DB, c.trial)
	if err != nil {
		return nil, err
	}
	var edits []model.Edit
	if c.request != nil {
		edits = c.request.Edits
	}
	if err := emit.CheckTransition(old, next, c.selected, edits...); err != nil {
		return nil, err
	}
	dest := next
	scope := []string{"."}
	keys := model.Keys(c.selected)
	first := c.selected[keys[0]]
	if c.action == "publish" || c.action == "derive" {
		dest = old
		scope = keys
	}
	data := result{"base": r.State.Root, "candidate": c.trial, "root": r.State.Root, "selections": c.selected,
		"ref": first, "scope": scope, "preview": c.preview}
	if c.request != nil {
		data["digest"] = c.digest()
		data["proposal"] = c.request
	}
	admission := &policy.Admission{}
	fail := func(cause error) (any, error) {
		if r.State.Pending != nil {
			data["root"] = r.State.Root
			data["pending"] = r.State.Pending.Op
			data["committed"] = true
			return data, fmt.Errorf("%s already committed, run be recover: %w", c.action, cause)
		}
		reason := admission.Failed(cause)
		data["rules"] = admission.Trace
		return data, fmt.Errorf("%s %v: %w", c.action, c.selected, reason)
	}
	// A reviewer can explicitly publish the fully verified candidate.
	// No pins move here. Apply still carries out every adoption check.
	publishReviewed := c.action == "review" && c.managed.Details.Publish
	if publishReviewed {
		dest = old
	}
	if dest.Root.Ref != old.Root.Ref {
		if err := c.authority(r, old, next, data); err != nil {
			return fail(err)
		}
	}
	if c.action == "adopt" || c.action == "replace" || c.action == "change" || c.managed != nil && !publishReviewed {
		admission = policy.NewAdmission(old.Plan, next.Root, c.selected, edits...)
		if len(admission.Lost) > 0 {
			data["lost"] = admission.Lost
		}
		if err := admission.Check("before", r.State.Released, nil); err != nil {
			// A local preview may inspect an incomplete candidate. Preserve
			// the existing rejection of a whole-project rollback on preview.
			if !c.preview || len(admission.Lost) == 0 || c.action == "adopt" && c.selected["."] != "" {
				return fail(err)
			}
			data["blocked"] = err.Error()
		}
	}
	writes, err := tree.PlanFiles(r.Dir, old, dest)
	if err != nil {
		return fail(err)
	}
	data["writes"] = writes
	data["changes"] = changedPositions(old.Plan, next.Plan)
	previous, err := verify.Analyze(old)
	if err != nil {
		return fail(err)
	}
	input, err := verify.Analyze(next)
	if err != nil {
		return fail(err)
	}
	if r.State.Team != nil && (c.managed != nil || c.request != nil) {
		author := r.Actor
		if c.managed != nil {
			author = c.managed.Assignment.Actor
		}
		for _, name := range []string{author, r.Actor} {
			grant := r.State.Team.Members[name]
			for _, at := range keys {
				if !grant.Covers(at) {
					return fail(fmt.Errorf("%s cannot edit or review %s", name, at))
				}
			}
			if err := verify.Limit(old, next, input, grant); err != nil {
				return fail(fmt.Errorf("%s: %w", name, err))
			}
		}
	}
	findings := verify.Audit(next, input, scope)
	if len(findings) > 0 {
		data["architecture"] = findings
	}
	blocked := policy.Failure(findings)
	if c.preview || blocked != nil {
		data["publicChanges"] = verify.PublicChanges(verify.Public(old, previous), verify.Public(next, input), previous, input)
	}
	if blocked != nil {
		data["blocked"] = blocked.Error()
		if !c.preview {
			return fail(blocked)
		}
	}
	affected := verify.Impact(previous, input)
	data["affected"] = affected
	if err := admission.Check("after", nil, r.State.SameBatch); err != nil {
		return fail(err)
	}
	data["rules"] = admission.Trace
	if c.preview {
		plan, err := prepare(r, next, input, scope, c.cfg)
		if err != nil {
			return fail(err)
		}
		held, err := r.PeekEvidence()
		if err != nil {
			return fail(err)
		}
		data["forecast"] = plan.Forecast(held)
		return data, nil
	}
	if err := protectFiles(r, old); err != nil {
		return fail(err)
	}
	report, done, err := check(r, next, input, scope, affected, c.cfg)
	defer done()
	data["verification"] = report
	if err != nil {
		return fail(err)
	}
	event := store.Event{Action: c.action, Root: dest.Root.Ref, Ref: first, Selections: c.selected}
	if c.managed != nil {
		event = *c.managed
		data["stage"] = event.Item
		if c.action == "review" {
			digest, err := r.SaveNote(report)
			if err != nil {
				return fail(err)
			}
			event.Details = &store.Review{Revision: r.State.Team.Members[r.Actor].Revision, Target: c.trial, Environment: report.Environment, Report: digest, Publish: publishReviewed, Batch: c.request != nil, Withdraw: c.withdraw}
			event.Ref = r.State.Root
			if publishReviewed {
				event.Ref = c.trial
			}
			event.Root = r.State.Root
			dest = old
		} else {
			if event.Details.Target != c.trial || event.Details.Environment != report.Environment {
				return fail(fmt.Errorf("review target or verification environment changed"))
			}
			var previous verify.Verification
			if err := r.Note(event.Details.Report, &previous); err != nil {
				return fail(err)
			}
			event.Ref = first
			event.Root = c.trial
			event.Selections = c.selected
		}
	}
	if event.Root != old.Root.Ref {
		event.Withdraw = c.withdraw
	}
	if err := r.Apply(event, old, dest); err != nil {
		return fail(err)
	}
	if r.EvidenceWarning != "" {
		data["evidenceWarning"] = r.EvidenceWarning
	}
	data["root"] = r.State.Root
	if publishReviewed {
		data["published"] = c.trial
	}
	data["operation"] = r.State.History[len(r.State.History)-1].Op
	return data, nil
}

func protectDocument(r *store.Repo, name, kind string, data []byte) {
	digest := model.Digest(data)
	guard(r, func() error {
		current, err := os.ReadFile(name)
		if err != nil || model.Digest(current) != digest {
			return fmt.Errorf("%s changed during verification", kind)
		}
		return nil
	})
}

// A digest is a confirmation of the displayed delta, never a credential.
// The current actor and history head are checked again under the writer lock.
func (c *change) authority(r *store.Repo, old, next emit.View, data result) error {
	lost, digest := r.Withdrawal(old, next)
	if len(lost) == 0 {
		if c.withdraw != "" {
			return fmt.Errorf("unexpected withdrawal confirmation")
		}
		return nil
	}

	data["withdrawals"] = lost
	data["withdrawDigest"] = digest
	if c.preview {
		return nil
	}
	if r.State.Team != nil && r.State.Team.Owner != r.Actor {
		return fmt.Errorf("only the current owner may withdraw architecture rules")
	}
	if c.withdraw != digest {
		return fmt.Errorf("would withdraw architecture requirements %v; preview and explicitly authorize with --withdraw DIGEST", lost)
	}
	return nil
}
