package main

import (
	"path/filepath"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
)

func TestTargetPreviewIsNotExecution(t *testing.T) {
	r, _ := shopRepo(t)
	file := filepath.Join(t.TempDir(), "source.bubble")
	if _, err := r.SaveSnapshot(file, r.State.Root); err != nil {
		t.Fatal(err)
	}
	other := "windows/amd64"
	if string(emit.Host) == other {
		other = "linux/amd64"
	}
	args := []string{"target", "--snapshot", file, "--for", other}
	value, err := Run(r.Dir, args)
	if err != nil {
		t.Fatal(err)
	}
	data := value.(result)
	if data["executed"] != false || data["state"] != "planned" || data["verification"] != nil {
		t.Fatal(data)
	}
	text := human("target", reply{OK: true, Data: data})
	if !strings.Contains(text, "尚未验证") || strings.Contains(text, "{\"") || strings.Contains(text, "\n{") {
		t.Fatal(text)
	}
	value, err = Run(r.Dir, append(args, "--test"))
	if err == nil || !strings.Contains(err.Error(), "execution host") || value.(result)["executed"] != false {
		t.Fatal(err, value)
	}
	for _, opt := range [][]string{{"--for", other}, {"--build", "."}, {"--out", "elsewhere"}, {"--test", "--build", "north", "--out", "x"}} {
		if _, err = Run(r.Dir, append(args, opt...)); err == nil {
			t.Error(opt)
		}
	}
}
