package gate

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

//go:embed assets/runtime.json
var approved []byte

type worker struct {
	Language, Layout, Name, Executable, Tree string
}

func checksum(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func fingerprint(root string) (string, error) {
	var names []string
	err := filepath.WalkDir(root, func(name string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			return nil
		}
		if !e.Type().IsRegular() {
			return fmt.Errorf("unexpected runtime file %q", name)
		}
		rel, err := filepath.Rel(root, name)
		if err == nil {
			names = append(names, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		return "", err
	}
	slices.Sort(names)
	h := sha256.New()
	for _, name := range names {
		sum, err := checksum(filepath.Join(root, name))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s  %s\n", sum, name)
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func locate() (worker, string, string, error) {
	var allowed []worker
	if err := json.Unmarshal(approved, &allowed); err != nil {
		return worker{}, "", "", err
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		root := filepath.Join(dir, "be-release-batch")
		if _, err := os.Lstat(root); os.IsNotExist(err) {
			continue
		}
		sum, err := fingerprint(root)
		if err != nil {
			return worker{}, "", "", err
		}
		for _, w := range allowed {
			if w.Tree != sum {
				continue
			}
			exe := filepath.Join(root, w.Name)
			if w.Language != "rust" {
				exe, err = exec.LookPath(w.Name)
				if err != nil {
					return worker{}, "", "", err
				}
			}
			if actual, err := checksum(exe); err != nil || actual != w.Executable {
				return worker{}, "", "", errors.New("runtime executable mismatch")
			}
			return w, root, exe, nil
		}
		return worker{}, "", "", errors.New("runtime files mismatch")
	}
	return worker{}, "", "", errors.New("approved runtime missing")
}

func (w worker) arguments(root string) []string {
	switch w.Language {
	case "python":
		module := "releasekit." + strings.ReplaceAll(w.Layout, "/", ".") + ".entry"
		return []string{"-I", "-S", "-B", "-c", `import runpy,sys;sys.path[:0]=sys.argv[1:3];module=sys.argv[3];del sys.argv[1:4];runpy.run_module(module,run_name="__main__",alter_sys=True)`, root, filepath.Join(root, "semver.whl"), module}
	case "typescript":
		return []string{filepath.Join(root, "releasekit", w.Layout, "entry.mts")}
	}
	return nil
}
