package main

import (
	"fmt"
	"os"
	"slices"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/selection/model"
)

func enter(r *store.Repo, cmd string, rest []string) error {
	if r.State.Team == nil {
		return nil
	}
	if err := r.Identify(os.Getenv("BE_IDENTITY")); err != nil {
		return err
	}
	switch cmd {
	case "backup", "baseline", "bundle", "receive", "deliveries", "repair-docs":
		// The store checks the current owner inside the writer lock.
		return nil
	case "team", "draft", "stage", "proposal", "review", "apply", "status", "inspect", "where", "releases", "history", "graph", "view", "plan", "change", "snapshot", "export", "read":
		return nil
	case "test", "explain":
		if !slices.Contains(rest, "--draft") {
			return nil
		}
	}
	return fmt.Errorf("managed project: use draft, stage, review and apply")
}

func membership(r *store.Repo, v emit.View, args []string) (any, error) {
	team := r.State.Team
	if team != nil && len(args) == 0 {
		list := result{}
		for name, g := range team.Members {
			list[name] = result{"task": g.Task, "scope": g.Scope, "review": g.Review, "limit": g.Limit, "testLimit": g.TestBound(), "revision": g.Revision}
		}
		return result{"owner": team.Owner, "actor": r.Actor, "members": list}, nil
	}
	if len(args) < 2 {
		return nil, fmt.Errorf("team: see be help")
	}
	action, name := args[0], args[1]
	revision := model.Digest(model.Encode([]string{r.Base, action, name}))
	if team == nil {
		if action != "init" || len(args) != 3 {
			return nil, fmt.Errorf("team init OWNER PROFILE")
		}
		key, err := r.Issue(name, args[2])
		if err != nil {
			return nil, err
		}
		grant := policy.Grant{Task: "manage", Scope: ".", Digest: key, Revision: revision, Review: true}
		team = &policy.Team{Owner: name, Members: map[string]policy.Grant{name: grant}}
		r.State.Team = team
		if err := r.Identify(args[2]); err != nil {
			return nil, err
		}
		action = "manage"
	} else {
		if r.Actor != team.Owner {
			return nil, fmt.Errorf("team changes require the owner")
		}
		g := policy.Grant{Revision: revision}
		var keyfile string
		switch {
		case action == "grant" && len(args) >= 5 || action == "narrow" && len(args) >= 3:
			start := 3
			g.Scope = args[2]
			if action == "grant" {
				g.Task, g.Scope, keyfile = args[2], args[3], args[4]
				g.Digest = "pending"
				start = 5
			}
			for i := start; i < len(args); i++ {
				switch {
				case action == "grant" && args[i] == "--review" && !g.Review:
					g.Review = true
				case args[i] == "--limit" && g.Limit == "" && i+1 < len(args) && args[i+1] != "":
					i++
					g.Limit = args[i]
				case args[i] == "--test-limit" && g.TestLimit == "" && i+1 < len(args) && args[i+1] != "":
					i++
					g.TestLimit = args[i]
				default:
					return nil, fmt.Errorf("team: expected --limit or --test-limit with pure, read, report or unknown")
				}
			}
			if _, err := v.Root.Find(g.Scope); err != nil {
				return nil, err
			}
		case action == "revoke" && len(args) == 2:
		default:
			return nil, fmt.Errorf("team: see be help")
		}
		next, err := team.Change(r.Actor, name, action, g)
		if err != nil {
			return nil, err
		}
		if keyfile != "" {
			g.Digest, err = r.Issue(name, keyfile)
			if err != nil {
				return nil, err
			}
			next.Members[name] = g
		}
		r.State.Team = &next
	}
	e := store.Event{Action: action, Ref: r.State.Root, Root: r.State.Root, Item: name}
	if err := r.Apply(e, v, v); err != nil {
		return nil, err
	}
	return result{"action": action, "actor": r.Actor, "member": name, "root": r.State.Root}, nil
}
