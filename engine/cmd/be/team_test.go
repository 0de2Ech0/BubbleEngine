package main

import (
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/store"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func managedProject(t *testing.T) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	r := store.NewRepo(dir)
	db, root := fixture.NativeShop()
	r.DB = db
	v, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Commit("init", root, root, emit.View{}, v); err != nil {
		t.Fatal(err)
	}
	keys := t.TempDir()
	owner, writer := filepath.Join(keys, "admin"), filepath.Join(keys, "alice")
	if _, err := Run(dir, []string{"team", "init", "carol", owner}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BE_IDENTITY", owner)
	if _, err := Run(dir, []string{"team", "grant", "alice", "fee", "north", writer}); err != nil {
		t.Fatal(err)
	}
	return dir, owner, writer
}

func TestManagedCommandsRequireTheirOwnAuthority(t *testing.T) {
	dir, owner, writer := managedProject(t)
	t.Setenv("BE_IDENTITY", "")
	if _, err := Run(dir, []string{"status"}); err == nil || !strings.Contains(err.Error(), "BE_IDENTITY") {
		t.Fatal(err)
	}
	t.Setenv("BE_IDENTITY", writer)
	for _, op := range []string{"publish", "adopt", "bind", "unbind", "mount", "publish-check", "adopt-check"} {
		if _, err := Run(dir, []string{op, "."}); err == nil || !strings.Contains(err.Error(), "managed") {
			t.Errorf("%s: %v", op, err)
		}
	}
	if _, err := Run(dir, []string{"team", "revoke", "carol"}); err == nil || !strings.Contains(err.Error(), "owner") {
		t.Fatal(err)
	}
	t.Setenv("BE_IDENTITY", owner)
	if _, err := Run(dir, []string{"team", "revoke", "alice"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BE_IDENTITY", writer)
	if _, err := Run(dir, []string{"status"}); err == nil || !strings.Contains(err.Error(), "revoked") {
		t.Fatal(err)
	}
}

func TestIndependentDraftsAndCandidateIntegrity(t *testing.T) {
	dir, owner, writer := managedProject(t)
	t.Setenv("BE_IDENTITY", writer)
	run := func(args ...string) result {
		t.Helper()
		out, err := Run(dir, args)
		if err != nil {
			t.Fatal(args, err)
		}
		return out.(result)
	}
	no := func(reason string, args ...string) {
		t.Helper()
		_, err := Run(dir, args)
		if err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatal(args, reason, err)
		}
	}
	outside := t.TempDir()
	no("scope", "draft", "rate", filepath.Join(outside, "bad"))
	draft := filepath.Join(outside, "author")
	receipt := run("draft", "north", draft)["draft"].(string)
	edited := filepath.Join(draft, "fee.go")
	put := func(body string) {
		t.Helper()
		if err := os.WriteFile(edited, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("package shipping\nfunc quote(n int)(int,error){return Rate(n+1)}\n")
	t.Setenv("BE_IDENTITY", owner)
	no("own draft", "stage", receipt)
	t.Setenv("BE_IDENTITY", writer)
	id := run("stage", receipt)["stage"].(string)
	no("independent", "review", id)
	t.Setenv("BE_IDENTITY", owner)
	no("review required", "apply", id)
	summary := run("proposal", id)
	if summary["slot"] != "north" || summary["author"] != "alice" {
		t.Fatal(summary)
	}
	put("package shipping\n")
	no("draft changed", "review", id)
	if err := os.WriteFile(filepath.Join(dir, ".bubble", "notes", id+".json"), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	no("damaged", "proposal", id)
}
