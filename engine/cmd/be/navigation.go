package main

import (
	"fmt"
	"os"
	"path"
	"runtime"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/verify"
)

func version() (any, error) {
	file, err := os.Executable()
	if err != nil {
		return nil, err
	}
	bytes, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return result{"name": banner, "version": release, "format": model.FormatVersion,
		"go": runtime.Version(), "platform": runtime.GOOS + "/" + runtime.GOARCH, "sha256": model.Digest(bytes)}, nil
}

// All navigation is a read-only projection of the active root and its
// reachable verifiers. A position may be shared by many queries, never by
// two independent version choices.
func navigate(r *store.Repo, cmd string, args []string) (any, error) {
	if len(args) > 1 || cmd == "where" && len(args) != 1 {
		return nil, fmt.Errorf("%s: see be help", cmd)
	}
	if cmd == "where" {
		v, err := emit.Render(r.DB, r.State.Root)
		if err != nil {
			return nil, err
		}
		return locate(v, args[0])
	}
	root, err := emit.Connected(r.DB, r.State.Root)
	if err != nil {
		return nil, err
	}
	p, err := policy.Attach(r.DB, root)
	if err != nil {
		return nil, err
	}
	if cmd == "releases" {
		return releases(r.State, p, args)
	}
	at := "."
	if len(args) > 0 {
		at = args[0]
	}
	return inspect(p, at)
}

func locate(v emit.View, name string) (any, error) {
	f, ok := v.Files[name]
	if !ok {
		return nil, fmt.Errorf("%s: no managed file at this path", name)
	}
	var ref string
	_ = v.Walk(func(p *graph.Position) error {
		if p.Path == f.Owner {
			ref = p.Ref
		}
		return nil
	})
	return result{"path": name, "file": f.Name, "slot": f.Owner, "ref": ref, "generated": f.Generated,
		"selectedSHA256": model.Digest(f.Data)}, nil
}

func endpoint(at, port string) string {
	if at == "." {
		at = "self"
	}
	return at + "." + port
}

func inspect(plan policy.Plan, at string) (any, error) {
	var node *graph.Position
	routes := []result{}
	hooks := []result{}
	_ = plan.Walk(func(p *graph.Position) error {
		if p.Path == at {
			node = p
		}
		for _, id := range model.Keys(p.Routes) {
			to := p.Routes[id]
			if p.Path == at || to.At.Path == at {
				routes = append(routes, result{"from": endpoint(p.Path, id), "to": endpoint(to.At.Path, to.Port.ID), "ref": to.At.Ref})
			}
		}
		show := func(h graph.Hook) {
			if p.Path != at && h.Owner.Path != at {
				return
			}
			row := result{"owner": h.Owner.Path, "version": h.Owner.Ref, "position": p.Path, "binding": h.Binding}
			if alt := h.Recovery; alt.At != nil {
				row["recovery"] = result{"offer": endpoint(alt.At.Path, alt.Port.ID), "version": alt.At.Ref}
			}
			hooks = append(hooks, row)
		}
		for _, port := range p.Ports {
			for _, phase := range []string{"before", "on_failure", "after"} {
				for _, h := range p.Rules(port.ID, phase) {
					show(h)
				}
			}
		}
		for _, h := range p.Hooks {
			if h.Timing != "run" {
				show(h)
			}
		}
		return nil
	})
	if node == nil {
		return nil, fmt.Errorf("unknown slot %q", at)
	}
	b := node.Bubble
	files := model.Keys(b.Files)
	b.Files = nil
	return result{"root": plan.Root.Ref, "slot": at, "ref": node.Ref, "directory": node.Dir,
		"asset": b, "files": files, "routes": routes, "hooks": hooks}, nil
}

func releases(state store.State, p policy.Plan, args []string) (any, error) {
	uses := map[string][]string{}
	_ = p.Walk(func(node *graph.Position) error {
		uses[node.Ref] = append(uses[node.Ref], node.Path)
		return nil
	})
	batches := map[string][]string{}
	for _, event := range state.History {
		if event.Action != "publish" {
			continue
		}
		seen := map[string]bool{}
		for _, ref := range event.Selections {
			if !seen[ref] && state.Published[ref] != event.Op {
				batches[ref] = append(batches[ref], event.Op)
				seen[ref] = true
			}
		}
	}
	var rows []result
	received := map[string]bool{}
	for _, d := range state.Deliveries {
		received[d.ID] = true
	}
	for _, ref := range model.Keys(state.Published) {
		id, _, _ := strings.Cut(ref, "@")
		if len(args) == 0 || args[0] == id {
			row := result{"ref": ref, "first": state.Published[ref], "laterBatches": batches[ref], "slots": uses[ref]}
			if received[state.Published[ref]] {
				row["receipt"] = state.Published[ref]
			}
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("unknown asset %q", args[0])
	}
	return result{"root": state.Root, "versions": rows}, nil
}

func changedPositions(old, next policy.Plan) []result {
	pins := func(plan policy.Plan) map[string]*graph.Position {
		items := map[string]*graph.Position{}
		_ = plan.Walk(func(p *graph.Position) error {
			items[p.Path] = p
			return nil
		})
		return items
	}
	before, after := pins(old), pins(next)
	// A repeated ref is not an occurrence identity. Pair only unambiguous
	// disappearances and appearances. Never feed this hint to admission.
	unique := func(nodes map[string]*graph.Position) map[string]*graph.Position {
		byRef := map[string]*graph.Position{}
		for _, p := range nodes {
			if _, seen := byRef[p.Ref]; seen {
				byRef[p.Ref] = nil
			} else {
				byRef[p.Ref] = p
			}
		}
		return byRef
	}
	left, right := unique(before), unique(after)
	for name := range before {
		if _, ok := after[name]; !ok {
			after[name] = nil
		}
	}
	rows := []result{}
	for _, at := range model.Keys(after) {
		from, to := before[at], after[at]
		if from != nil && to == nil && left[from.Ref] != nil {
			if moved := right[from.Ref]; moved != nil && before[moved.Path] == nil {
				continue
			}
		}
		if to != nil && from == nil && right[to.Ref] != nil {
			if prior := left[to.Ref]; prior != nil && after[prior.Path] == nil {
				from = prior
			}
		}
		if from != nil && to != nil && from.Ref == to.Ref && (from.Dir != to.Dir || from.Path != to.Path) {
			kind := "moved"
			if from.Path != to.Path && path.Dir(from.Path) == path.Dir(to.Path) {
				kind = "renamed"
			}
			rows = append(rows, result{"slot": at, "beforeSlot": from.Path, "beforeDir": from.Dir, "afterDir": to.Dir, "before": from.Ref, "after": to.Ref, "kind": kind})
			continue
		}
		if kind := verify.Changed(before[at], after[at]); kind != "" {
			var prev, next string
			if p := before[at]; p != nil {
				prev = p.Ref
			}
			if p := after[at]; p != nil {
				next = p.Ref
			}
			rows = append(rows, result{"slot": at, "before": prev, "after": next, "kind": kind})
		}
	}
	return rows
}
