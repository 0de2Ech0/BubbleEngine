package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/tree"
	"example.org/bubbleengine/internal/verify"
)

// File summaries cover both reachable source assets and the physical native
// layout (including generated files). No source or draft bytes leave the view.
func measure(data []byte) result {
	m := result{"sha256": model.Digest(data), "bytes": len(data)}
	if utf8.Valid(data) && bytes.IndexByte(data, 0) < 0 {
		lines := bytes.Count(data, []byte{'\n'})
		if len(data) > 0 && data[len(data)-1] != '\n' {
			lines++
		}
		m["lines"] = lines
	}
	return m
}

func describe(db model.Catalog, v emit.View, idx verify.Index) (result, error) {
	s, err := store.SnapshotOf(db, v.Root.Ref)
	if err != nil {
		return nil, err
	}
	sources, files := result{}, result{}
	for ref, b := range s.Objects {
		summaries := result{}
		for name, src := range b.Files {
			summaries[name] = measure(src)
		}
		sources[ref] = summaries
		b.Files = nil
		s.Objects[ref] = b
	}
	for path, f := range v.Files {
		m := measure(f.Data)
		m["owner"], m["name"], m["generated"] = f.Owner, f.Name, f.Generated
		if !f.Generated {
			switch {
			case strings.HasPrefix(f.Name, "assets/"):
				m["purpose"] = "asset"
			case strings.HasPrefix(f.Name, "testdata/"):
				m["purpose"] = "fixture"
			}
		}
		files[path] = m
	}
	var positions []result
	_ = v.Walk(func(p *graph.Position) error {
		role := "component"
		if strings.HasPrefix(p.Path, "@") {
			role = "verifier"
			if v.Probes[strings.TrimPrefix(p.Path, "@")] == p {
				role = "observation"
			}
		}
		positions = append(positions, result{"slot": p.Path, "dir": p.Dir, "ref": p.Ref, "role": role})
		return nil
	})
	surfaces := verify.Public(v, idx)
	return result{"root": s.Root, "module": v.Module, "positions": positions, "assets": s.Objects, "surfaces": surfaces,
		"sources": sources, "files": files, "graph": idx, "facts": append(verify.Facts(v, idx), surfaces.Facts()...),
		"architecture": verify.Audit(v, idx, []string{"."}), "claims": v.Claims}, nil
}

func snapshotView(file string) (store.Snapshot, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return store.Snapshot{}, err
	}
	return store.DecodeSnapshot(raw)
}

// view reads an explicit snapshot pair, a published pair, or a proposal
// against the current selection. Forecasts refer only to the local workspace
// and its current authority. A missing forecast is never a successful run.
func projectView(dir string, args []string) (any, error) {
	opts := map[string]string{}
	for len(args) > 0 {
		if len(args) < 2 || args[1] == "" || opts[args[0]] != "" {
			return nil, fmt.Errorf("expected distinct view options with values")
		}
		switch args[0] {
		case "--snapshot", "--before", "--from", "--to", "--plan", "--out":
			opts[args[0]] = args[1]
		default:
			return nil, fmt.Errorf("unknown view option %q", args[0])
		}
		args = args[2:]
	}
	var r *store.Repo
	var prior, after store.Snapshot
	var err error
	var digest string
	var edits []model.Edit
	from, to, plan := opts["--from"], opts["--to"], opts["--plan"]
	if file := opts["--snapshot"]; file != "" {
		if from+to+plan != "" {
			return nil, fmt.Errorf("view --snapshot FILE [--before FILE]")
		}
		if after, err = snapshotView(file); err != nil {
			return nil, err
		}
		if old := opts["--before"]; old != "" {
			if prior, err = snapshotView(old); err != nil {
				return nil, err
			}
		}
	} else {
		if opts["--before"] != "" || plan != "" && from+to != "" {
			return nil, fmt.Errorf("view [--from REF] [--to REF] or view --plan FILE")
		}
		r, err = store.OpenRepo(dir)
		if err != nil {
			return nil, err
		}
		if err = enter(r, "view", args); err != nil {
			return nil, err
		}
		after.Objects, after.Root = r.DB, r.State.Root
		if plan != "" {
			raw, err := os.ReadFile(plan)
			if err != nil {
				return nil, err
			}
			var p model.Proposal
			if err := model.Decode(raw, &p); err != nil {
				return nil, err
			}
			digest = model.Digest(raw)
			edits = p.Edits
			prior = after
			if after.Root, _, err = r.Rebuild(p, r.Actor); err != nil {
				return nil, err
			}
		} else if from+to != "" {
			prior = after
			if from != "" {
				if _, err = r.Load(from); err != nil {
					return nil, err
				}
				prior.Root = from
			}
			if to != "" {
				if _, err = r.Load(to); err != nil {
					return nil, err
				}
				after.Root = to
			}
		}
	}
	v, err := emit.Render(after.Objects, after.Root)
	if err != nil {
		return nil, err
	}
	idx, err := verify.Analyze(v)
	if err != nil {
		return nil, err
	}
	out, err := describe(after.Objects, v, idx)
	if err != nil {
		return nil, err
	}
	out["version"] = 1
	if prior.Root != "" {
		prev, err := emit.Render(prior.Objects, prior.Root)
		if err != nil {
			return nil, err
		}
		before, err := verify.Analyze(prev)
		if err != nil {
			return nil, err
		}
		earlier, err := describe(prior.Objects, prev, before)
		if err != nil {
			return nil, err
		}
		out["previous"] = earlier
		out["publicChanges"] = verify.PublicChanges(earlier["surfaces"].(verify.Surfaces), out["surfaces"].(verify.Surfaces), before, idx)
		out["changes"] = changedPositions(prev.Plan, v.Plan)
		out["affected"] = verify.Impact(before, idx)
		lost := policy.NewAdmission(prev.Plan, v.Root, nil, edits...).Lost
		out["withdrawals"] = append(policy.Withdrawals(prev.Plan, v.Plan), lost...)
	}
	if r != nil {
		if after.Root == r.State.Root || digest != "" {
			out["baseline"] = baseline(r)
			if digest != "" {
				out["proposalSHA256"] = digest
			}
			if r.State.Team != nil {
				out["limit"] = r.State.Team.Members[r.Actor].Limit
				out["testLimit"] = r.State.Team.Members[r.Actor].TestBound()
			}
		}
		checks, err := prepare(r, v, idx, []string{"."}, settings{})
		if err != nil {
			return nil, err
		}
		held, err := r.PeekEvidence()
		if err != nil {
			return nil, err
		}
		out["forecast"] = checks.Forecast(held)
	}
	if dest := opts["--out"]; dest != "" {
		_, stat := os.Stat(filepath.Join(dir, ".bubble"))
		if r != nil || !os.IsNotExist(stat) {
			dest, err = tree.Outside(dir, dest)
			if err != nil {
				return nil, err
			}
		}
		if err = store.SaveDocument(dest, out); err != nil {
			return nil, err
		}
		return result{"version": 1, "root": v.Root.Ref, "file": opts["--out"]}, nil
	}
	return out, nil
}
