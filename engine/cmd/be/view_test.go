package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/selection/model"
)

func TestVersionedView(t *testing.T) {
	r, v := shopRepo(t)
	outside := t.TempDir()
	snapshot := filepath.Join(outside, "one.bubble")
	out := filepath.Join(outside, "one.json")
	plan := filepath.Join(outside, "add.json")
	if _, err := r.SaveSnapshot(snapshot, r.State.Root); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(r.Dir, []string{"plan", "--slot", "west=rate", "--out", plan}); err != nil {
		t.Fatal(err)
	}
	status := filepath.Join(r.Dir, ".bubble", "state.json")
	before, err := os.ReadFile(status)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"view"}, {"view", "--plan", plan}, {"view", "--from", v.Root.Ref}, {"view", "--snapshot", snapshot, "--before", snapshot}} {
		v, err := Run(r.Dir, args)
		if err != nil {
			t.Fatal(args, err)
		}
		data := v.(result)
		text := string(model.Encode(data))
		if data["version"] != 1 || data["facts"] == nil || data["graph"] == nil || data["assets"] == nil || data["sources"] == nil || strings.Contains(text, "cGFja2FnZSB") || strings.Contains(text, "identityDigest") {
			t.Fatal("incomplete or excessive view", args)
		}
		frozen := len(args) > 1 && args[1] == "--snapshot"
		if (data["forecast"] == nil) != frozen || (data["baseline"] == nil) != frozen {
			t.Fatal("wrong workspace facts")
		}
		if len(args) > 1 && args[1] == "--plan" {
			raw, _ := os.ReadFile(plan)
			if data["proposalSHA256"] != model.Digest(raw) || data["affected"] == nil || data["root"] == r.State.Root {
				t.Fatal("no delta")
			}
			edits := data["changes"].([]result)
			if len(edits) != 2 || edits[1]["kind"] != "added" || edits[1]["slot"] != "west" {
				t.Fatal(edits)
			}
		}
	}
	if _, err := Run(outside, []string{"view", "--snapshot", snapshot, "--out", out}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"view", "--out", out}, {"view", "--out", filepath.Join(r.Dir, "other.json")}, {"view", "--from", "unknown"}, {"view", "--plan", plan, "--to", v.Root.Ref}, {"view", "--before", snapshot}, {"view", "--snapshot", snapshot, "--plan", plan}, {"view", "--later"}} {
		if _, err := Run(r.Dir, args); err == nil {
			t.Fatal(args)
		}
	}
	if after, err := os.ReadFile(status); err != nil || string(after) != string(before) {
		t.Fatal("mutated state")
	}
	if _, err := os.Stat(filepath.Join(r.Dir, ".bubble", "evidence.json")); !os.IsNotExist(err) {
		t.Fatal("reserved proof")
	}
}

func TestRecipeDraftChecksSameTransitionWithoutPublishing(t *testing.T) {
	r, v := shopRepo(t)
	file := filepath.Join(t.TempDir(), "replace.json")
	rate := v.Root.Children["rate"].Bubble
	run := func() error {
		data := model.Encode(model.Recipe{Root: rate.ID, Assets: []model.Definition{{Bubble: rate}}})
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		_, err := Run(r.Dir, []string{"test", "--draft", "rate", "--from", file})
		return err
	}
	history := func() string {
		h, err := Run(r.Dir, []string{"history"})
		if err != nil {
			t.Fatal(err)
		}
		return string(model.Encode(h))
	}
	before := history()
	rate.Doc = "new revision"
	if err := run(); err != nil {
		t.Fatal(err)
	}
	// A different signature on a currently unwired offer can still compile.
	rate.Ports[1].Sig = "func(int) (int, error)"
	rate.Files["rate.go"] = []byte("package rate\nfunc Charge(n int)(int,error){return n,nil}\nfunc Free(n int)(int,error){return n,nil}\n")
	if err := run(); err == nil || !strings.Contains(err.Error(), "rate.Free: signature") {
		t.Fatal(err)
	}
	if history() != before {
		t.Fatal("testing a draft published a revision")
	}
}
