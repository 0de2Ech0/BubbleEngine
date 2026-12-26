package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/repository/transfer"
)

func TestArchiveCommandsDoNotRunProjectCode(t *testing.T) {
	r, _ := shopRepo(t)
	d := t.TempDir()
	file := filepath.Join(d, "history.json")
	target := filepath.Join(d, "empty")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "")
	t.Setenv("GOROOT", "")
	for _, args := range [][]string{{"backup"}, {"backup", file, "--unknown"}, {"restore", file, target}, {"archive", file, "--sha256"}, {"restore", file, target, "--sha256", "bad"}} {
		if _, err := Run(r.Dir, args); err == nil {
			t.Fatal("accepted", args)
		}
	}
	x, err := Run(r.Dir, []string{"backup", "--preview"})
	if err != nil {
		t.Fatal(err)
	}
	p := x.(transfer.ArchiveReport)
	if _, err = os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("preview wrote a package")
	}
	for _, args := range [][]string{{"backup", file}, {"archive", file}, {"archive", file, "--sha256", p.SHA256}, {"restore", file, target, "--sha256", p.SHA256}} {
		response, e := Run(r.Dir, args)
		if e != nil {
			t.Fatal(args, e)
		}
		got := response.(transfer.ArchiveReport)
		if got.Root != r.State.Root || got.SHA256 != p.SHA256 || !strings.Contains(human(args[0], reply{Schema: 1, OK: true, Data: response}), p.SHA256) {
			t.Fatal("missing root or confirmation digest", args)
		}
	}
}

func TestManagedArchivePreservesStagedWorkWithoutApproval(t *testing.T) {
	dir, owner, writer := managedProject(t)
	d := t.TempDir()
	t.Setenv("BE_IDENTITY", writer)
	if _, err := Run(dir, []string{"backup", "--preview"}); err == nil || !strings.Contains(err.Error(), "owner") {
		t.Fatal("non-owner could back up team metadata", err)
	}
	draft, err := Run(dir, []string{"draft", "north", filepath.Join(d, "work")})
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(d, "work", "fee.go")
	b, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(source, append(b, []byte("\n// draft\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	staged, err := Run(dir, []string{"stage", draft.(result)["draft"].(string)})
	if err != nil {
		t.Fatal(err)
	}
	id := staged.(result)["stage"].(string)
	t.Setenv("BE_IDENTITY", owner)
	file := filepath.Join(d, "history.json")
	x, err := Run(dir, []string{"backup", file})
	if err != nil {
		t.Fatal(err)
	}
	a := x.(transfer.ArchiveReport)
	if len(a.Manifest.Unfinished) != 1 || a.Manifest.Unfinished[0] != "stage "+id {
		t.Fatal("lost outstanding proposal", a.Manifest.Unfinished)
	}
	restored, profile := filepath.Join(d, "restored"), filepath.Join(d, "fresh")
	if _, err := Run(d, []string{"restore", file, restored, "--sha256", a.SHA256, "--owner", "carol", profile}); err != nil {
		t.Fatal(err)
	}
	if _, err = Run(restored, []string{"status"}); err == nil {
		t.Fatal("original profile kept its authority")
	}
	t.Setenv("BE_IDENTITY", profile)
	if _, err = Run(restored, []string{"status"}); err != nil {
		t.Fatal(err)
	}
	if _, err = Run(restored, []string{"review", id}); err == nil {
		t.Fatal("old stage gained authority after migration")
	}
}
