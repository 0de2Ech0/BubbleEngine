package emit

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/build"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io"
	"path"
	"runtime"
	"strconv"
	"strings"

	"example.org/bubbleengine/internal/gosyntax"
	"example.org/bubbleengine/internal/selection/model"
)

// Module accepts a single module with either standard-library imports or
// a checked-in vendor directory. The compiler checks vendor consistency.
// A local replace could silently read files outside the fixed root.
func Module(data []byte) (name string, dependencies bool, err error) {
	m, err := parseModule(data)
	return m.name, len(m.versions) != 0, err
}

type moduleFile struct {
	name, language string
	versions       map[string]string
}

func parseModule(data []byte) (moduleFile, error) {
	var m moduleFile
	group := false
	for line := range strings.SplitSeq(string(data), "\n") {
		line, _, _ = strings.Cut(line, "//")
		words := strings.Fields(line)
		if len(words) == 0 {
			continue
		}
		if group && words[0] == ")" && len(words) == 1 {
			group = false
			continue
		}
		if !group {
			key := words[0]
			words = words[1:]
			switch key {
			case "module":
				if m.name != "" || len(words) != 1 {
					return m, fmt.Errorf("invalid module in go.mod")
				}
				m.name = strings.Trim(words[0], "\"")
				continue
			case "go":
				if len(words) != 1 || m.language != "" {
					return m, fmt.Errorf("invalid go version in go.mod")
				}
				m.language = words[0]
				continue
			case "require":
				if len(words) == 1 && words[0] == "(" {
					group = true
					continue
				}
			default:
				return m, fmt.Errorf("unsupported go.mod directive %q", key)
			}
		}
		if len(words) != 2 || !strings.HasPrefix(words[1], "v") {
			return m, fmt.Errorf("expected fixed version in go.mod")
		}
		if m.versions == nil {
			m.versions = map[string]string{}
		}
		if m.versions[words[0]] != "" {
			return m, fmt.Errorf("duplicate module %s", words[0])
		}
		m.versions[words[0]] = words[1]
	}
	if group || !model.SafeName(m.name) {
		return m, fmt.Errorf("missing or invalid module path in go.mod")
	}
	return m, nil
}

// NativeInput may provide code outside the Go syntax tree.
func NativeInput(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".s", ".sx", ".c", ".cc", ".cpp", ".cxx", ".h", ".hh", ".hpp", ".hxx",
		".m", ".f", ".for", ".f90", ".swig", ".swigcxx", ".syso":
		return true
	}
	return false
}

// Target is a supported pure Go target. Tool paths use Host throughout.
type Target string

const Host = Target(runtime.GOOS + "/" + runtime.GOARCH)

func (t Target) Pair() (os, arch string, err error) {
	switch t {
	case "windows/amd64", "linux/amd64":
		os, arch, _ = strings.Cut(string(t), "/")
		return os, arch, nil
	}
	return "", "", fmt.Errorf("unsupported target or ABI %q (pure Go windows/amd64 or linux/amd64)", t)
}

// ActiveSource uses the same filename selection as the native target.
// Consult the fixed bytes, never the caller's working directory.
func (t Target) ActiveSource(name string, data []byte) (bool, error) {
	if t == "" {
		t = Host
	} // native, in-memory source views
	goos, arch, err := t.Pair()
	if err != nil {
		return false, err
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasPrefix(part, "_") || part == "testdata" {
			return false, fmt.Errorf("%s: inactive Go source is unsupported", name)
		}
	}
	// Only a filename suffix or a leading constraint can select a Go
	// source by target. Defer to go/build for every conditional name,
	// nontrivial header or possible reader error.
	base := path.Base(name)
	if stem, goFile := strings.CutSuffix(base, ".go"); goFile &&
		!strings.Contains(strings.TrimSuffix(stem, "_test"), "_") &&
		bytes.HasPrefix(data, []byte("package ")) && bytes.IndexByte(data, 0) == -1 {
		return true, nil
	}
	ctx := build.Context{
		GOOS: goos, GOARCH: arch, Compiler: "gc",
		OpenFile: func(string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil },
	}
	return ctx.MatchFile(path.Dir(name), base)
}

// ParseSource describes the supported source subset. A successful parse is
// not a sandbox. Building or testing requires a trusted local project.
func ParseSource(name string, data []byte) (*ast.File, error) {
	return parseSource(token.NewFileSet(), name, data, nil, false)
}
func parseSource(set *token.FileSet, name string, data []byte, docs *docLayout, packed bool) (*ast.File, error) {
	f, err := parser.ParseFile(set, name, data, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	for _, i := range f.Imports {
		value, _ := strconv.Unquote(i.Path.Value)
		if value == "C" {
			return nil, fmt.Errorf("%s: cgo is unsupported", name)
		}
		if !packed && strings.HasPrefix(value, logical) {
			return nil, fmt.Errorf("%s: unbound logical import %q", name, value)
		}
	}
	if err := checkDirectives(set, name, f, docs); err != nil {
		return nil, err
	}
	return f, nil
}

// Fixed inputs include test and platform-specific files. Check every
// directive before target filtering so a different native build cannot
// silently activate a marker or pick up a new embedded resource.
func checkDirectives(set *token.FileSet, name string, f *ast.File, docs *docLayout) error {
	for _, group := range f.Comments {
		for _, comment := range group.List {
			c := comment.Text
			if _, marked := gosyntax.BED(c); marked {
				return fmt.Errorf("%s:%d: remove the draft BED directive before publication", name, set.PositionFor(comment.Pos(), false).Line)
			}
			if args, ok := strings.CutPrefix(c, "//go:embed "); ok {
				if docs != nil && docs.projection.portable() {
					if err := docs.collect(name, args); err != nil {
						return err
					}
				}
				continue
			}
			// Go trims whitespace after // in legacy constraints. Keep
			// rejecting the reserved prefixes even on malformed lines.
			if strings.HasPrefix(c, "//go:") || constraint.IsPlusBuild(c) ||
				strings.HasPrefix(c, "// +build") || strings.HasPrefix(c, "//+build") {
				return fmt.Errorf("%s: unsupported directive %s", name, c)
			}
		}
	}
	return nil
}

// ModuleMode selects the fixed vendor tree when this project supplies one.
func ModuleMode(v View) string {
	if _, ok := v.Files["vendor/modules.txt"]; ok {
		return "-mod=vendor"
	}
	return "-mod=readonly"
}

func validateFiles(v *View) error {
	m, err := parseModule(v.Files["go.mod"].Data)
	if err != nil {
		return err
	}
	v.Module, v.Language = m.name, m.language
	fixed := ModuleMode(*v) == "-mod=vendor"
	if len(m.versions) != 0 && !fixed {
		return fmt.Errorf("fixed dependencies need vendor/modules.txt")
	}
	for _, name := range model.Keys(v.Files) {
		switch {
		case path.Base(name) == "go.mod" && name != "go.mod":
			return fmt.Errorf("%s: nested go.mod", name)
		case path.Base(name) == "go.work":
			return fmt.Errorf("%s: go.work is not supported", name)
		case strings.Contains(name, "/vendor/") && (strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "/vendor/modules.txt")):
			return fmt.Errorf("%s: nested vendor input", name)
		case !fixed && strings.HasPrefix(name, "vendor/") && strings.HasSuffix(name, ".go"):
			return fmt.Errorf("%s: vendor source needs a fixed manifest", name)
		}
	}
	if fixed {
		v.Dependencies, err = v.fixedPackages(m.versions)
	}
	return err
}
