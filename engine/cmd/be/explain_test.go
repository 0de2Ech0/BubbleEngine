package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/verify"
)

func TestExplainDraftIsAdvisoryAndRetainsOwner(t *testing.T) {
	r, v := shopRepo(t)
	file := filepath.Join(r.Dir, "rate", "rate.go")
	draft := append(slices.Clone(v.Files["rate/rate.go"].Data), []byte("// proposed change\n")...)
	if err := os.WriteFile(file, draft, 0600); err != nil {
		t.Fatal(err)
	}
	old, err := Run(r.Dir, []string{"status", "--files"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := Run(r.Dir, []string{"explain", "--at", "north", "--draft", "rate", "--quick", "--limit", "pure", "--test-limit", "unknown"})
	if err != nil {
		t.Fatal(err)
	}
	d := data.(result)
	e := d["reuse"].(verify.Explanation)
	p := e.Packages["example.org/shipping/north"]
	if len(p.Changes) != 1 || p.Changes[0].Files[0].After != model.Digest(draft) || p.Changes[0].Package != "example.org/shipping/rate" {
		t.Fatal(p)
	}
	hooks := d["bindings"].([]model.Fact)
	if len(hooks) != 1 || hooks[0]["owner"] != "." || hooks[0]["id"] != "region" || hooks[0]["at"] != "north" {
		t.Fatal(hooks)
	}
	c := d["capabilities"].(capabilityReview)
	if c.Source != "hypothetical" || len(c.Conflicts) == 0 || slices.ContainsFunc(c.Conflicts, func(x conflict) bool { return x.Mode != "production" }) {
		t.Fatal(c)
	}
	resp := response(data, nil, 0)
	if _, ran := resp.verification(); ran || resp.Observations != nil || !strings.Contains(human("explain", resp), "rate/rate.go") {
		t.Fatal(resp)
	}
	after, err := Run(r.Dir, []string{"status", "--files"})
	if err != nil || !bytes.Equal(model.Encode(old), model.Encode(after)) {
		t.Fatal(after, err)
	}
	if _, err := os.Lstat(filepath.Join(r.Dir, ".bubble", "evidence.json")); !os.IsNotExist(err) {
		t.Fatal("created verification evidence", err)
	}
}

func TestExplainOptionsAndManagedLimits(t *testing.T) {
	r, v := shopRepo(t)
	for _, args := range [][]string{{"--at", "north", "--at", "rate"}, {"--from", v.Root.Ref, "--draft", "north"}, {"--limit", "arbitrary"}, {"--quick"}, {"--at", "ghost"}, {"--force"}, {"--draft"}} {
		if _, err := explainCommand(r, v, args); err == nil {
			t.Fatal("accepted", args)
		}
	}
	r.Actor = "alex"
	r.State.Team = &policy.Team{Members: map[string]policy.Grant{"alex": {Scope: "north", Digest: "private", Limit: "pure"}}}
	if _, _, err := explainGrant(r, map[string]string{"--limit": "unknown"}); err == nil {
		t.Fatal("grant override")
	}
	g, source, err := explainGrant(r, nil)
	if err != nil || source != "team" || g.TestBound() != "pure" {
		t.Fatal(g, source, err)
	}
	if data := string(model.Encode(limits(verify.Index{}, "north", g, source))); strings.Contains(data, "private") {
		t.Fatal(data)
	}
}
