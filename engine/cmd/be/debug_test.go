package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.org/bubbleengine/cmd/be/internal/bed"
	"example.org/bubbleengine/internal/selection/model"
)

func TestDebugChoosesOneTargetAndRequiresExplicitExecution(t *testing.T) {
	for _, args := range [][]string{
		{"--at", "north.Quote"}, {"--run"}, {"--at", "x", "--run"}, {"--func", "self.F", "--at", "x.G", "--run"},
		{"--at", "north.Quote", "--draft", "south", "--run"}, {"--at", "x.F", "--out", "out", "--timeout", "3s"},
		{"--at", "x.F", "--run", "--run"}, {"--at", "x.F", "--run", "--stub", "x=[]", "--stub", "x=[1]"},
		{"--at", "x.F", "--run", "--timeout", "-1s"}, {"--at", "x.F", "--run", "--args"},
	} {
		if _, err := parseDebug(args); err == nil {
			t.Error("accepted", args)
		}
	}
	o, err := parseDebug([]string{"--func", "self.simulate", "--draft", ".", "--out", "src"})
	if err != nil || o.run || !o.Raw || !o.draft || o.At != "." {
		t.Fatal(o, err)
	}
}

func TestDebugDraftStaysOutOfEvidenceAndPublication(t *testing.T) {
	r, v := shopRepo(t)
	file := filepath.Join(r.Dir, "north", "fee.go")
	draft := []byte("package shipping\nfunc quote(n int)(int,error){\n //bed:watch n\n return Rate(n)\n}\n")
	if err := os.WriteFile(file, draft, 0600); err != nil {
		t.Fatal(err)
	}
	state := func() []byte {
		t.Helper()
		s, err := Run(r.Dir, []string{"status", "--files"})
		if err != nil {
			t.Fatal(err)
		}
		return model.Encode(s)
	}
	before := state()
	tmp := t.TempDir()
	out := filepath.Join(tmp, "project")
	args := []string{"debug", "--at", "north.Quote", "--draft", "north", "--out", out, "--args", "[2]", "--stub", "Rate=[12]"}
	data, err := Run(r.Dir, args)
	if err != nil {
		t.Fatal(err)
	}
	d := data.(result)
	if d["selected"] != v.Root.Ref || d["root"] == v.Root.Ref || d["trace"] != nil || len(d["watches"].([]bed.Watch)) != 1 || !strings.Contains(human("debug", response(data, nil, 0)), "Rate") {
		t.Fatal(d)
	}
	code, err := os.ReadFile(filepath.Join(out, "north", "fee.go"))
	if err != nil || !strings.Contains(strings.Split(string(code), "\n")[2], `beDebugWatch("fee.go",3,"n",n)`) {
		t.Fatal(string(code), err)
	}
	if _, err := Run(r.Dir, args); err == nil || !strings.Contains(err.Error(), "new destination") {
		t.Fatal(err)
	}
	if _, err := Run(r.Dir, []string{"publish", "north", "--preview"}); err == nil || !strings.Contains(err.Error(), "remove the draft BED") {
		t.Fatal("marker published", err)
	}
	if _, err := Run(r.Dir, []string{"debug", "--at", "north.Quote", "--out", filepath.Join(r.Dir, "test")}); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(r.Dir, ".bubble", "evidence.json")); !os.IsNotExist(err) {
		t.Fatal("debug wrote evidence", err)
	}
	if b, err := os.ReadFile(file); err != nil || !bytes.Equal(b, draft) || !bytes.Equal(before, state()) {
		t.Fatal("checkout or selection changed", err)
	}
}

func TestDebugRefusesWrongSiteAndBadInputBeforeWriting(t *testing.T) {
	r, _ := shopRepo(t)
	dst := filepath.Join(t.TempDir(), "out")
	for _, opts := range [][]string{
		{"--at", "north.Rate"}, {"--at", "north.Quote", "--args", "null"}, {"--at", "north.Quote", "--args", "[]"},
		{"--func", "north.Quote"}, {"--func", "north.f()"}, {"--func", "north.missing"},
		{"--at", "north.Quote", "--stub", `Rate={"values":[1],"failure":"busy"}`},
	} {
		if _, err := Run(r.Dir, append([]string{"debug", "--out", dst}, opts...)); err == nil {
			t.Error("accepted", opts)
		}
	}
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		t.Fatal("refusal wrote a project", err)
	}
}
