package verify

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

type Environment struct {
	Host      string            `json:"host"`
	ABI       string            `json:"abi"`
	ID        string            `json:"id"`
	Go        string            `json:"go"`
	Platform  string            `json:"platform"`
	Driver    string            `json:"driver"`
	Root      string            `json:"root"`
	Tools     map[string]string `json:"tools"`
	authority string
	env       []string
}

func digestFile(file string) (string, error) {
	reader, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer reader.Close()
	h := sha256.New()
	if _, err := io.Copy(h, reader); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Read every required file on each check, including the final one.
// Report missing tools in stable order. Never cache by path or timestamp.
func toolDigests(paths map[string]string) (map[string]string, error) {
	names := model.Keys(paths)
	type result struct {
		sum string
		err error
	}
	results := make([]result, len(names))
	var readers sync.WaitGroup
	readers.Add(len(names))
	for i, name := range names {
		go func() {
			defer readers.Done()
			results[i].sum, results[i].err = digestFile(paths[name])
		}()
	}
	readers.Wait()
	sums := make(map[string]string, len(names))
	for i, tool := range names {
		row := results[i]
		if row.err != nil {
			return nil, fmt.Errorf("tool %s: %w", tool, row.err)
		}
		sums[tool] = row.sum
	}
	return sums, nil
}

// Pin a trusted installed SDK. Include the actual Go driver, native tools,
// engine executable and the exact process environment passed to tests. The
// content of the installed standard library is trusted with that SDK.
func Conditions(authority string) (Environment, error) {
	return ConditionsFor(authority, emit.Host)
}

func ConditionsFor(authority string, target emit.Target) (Environment, error) {
	e := Environment{authority: authority, Host: string(emit.Host), Platform: string(target)}
	goos, arch, err := target.Pair()
	if err != nil {
		return e, err
	}
	level := os.Getenv("GOAMD64")
	switch level {
	case "":
		level = "v1"
	case "v1", "v2", "v3", "v4":
	default:
		return e, fmt.Errorf("unsupported GOAMD64 feature level %q", level)
	}
	e.ABI = "gc/amd64/" + level + "/cgo0"
	name, err := exec.LookPath("go")
	if err != nil {
		return e, err
	}
	e.Driver, err = filepath.EvalSymlinks(name)
	if err != nil {
		return e, err
	}
	e.Root = os.Getenv("GOROOT")
	if e.Root == "" {
		e.Root = filepath.Dir(filepath.Dir(e.Driver))
	}
	if !filepath.IsAbs(e.Root) || !filepath.IsAbs(e.Driver) {
		return e, fmt.Errorf("absolute Go toolchain required")
	}
	ver, err := os.ReadFile(filepath.Join(e.Root, "VERSION"))
	if err != nil {
		return e, fmt.Errorf("Go SDK VERSION: %w", err)
	}
	e.Go = strings.TrimSpace(strings.SplitN(string(ver), "\n", 2)[0])
	self, err := os.Executable()
	if err != nil {
		return e, err
	}
	paths := map[string]string{"go": e.Driver, "engine": self}
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	// For these pure Go builds and tests, cmd/go handles build IDs and
	// test JSON internally. Its digest covers both, even on SDKs that
	// do not ship the standalone buildid and test2json commands.
	for _, tool := range []string{"compile", "asm", "link", "vet"} {
		paths[tool] = filepath.Join(e.Root, "pkg", "tool", runtime.GOOS+"_"+runtime.GOARCH, tool+suffix)
	}
	if e.Tools, err = toolDigests(paths); err != nil {
		return e, err
	}
	for _, key := range []string{"PATH", "SYSTEMROOT", "WINDIR", "COMSPEC", "SYSTEMDRIVE", "NUMBER_OF_PROCESSORS", "PATHEXT",
		"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "TEMP", "TMP", "TMPDIR", "LANG", "TZ",
		"GOMAXPROCS", "GOCACHE", "GOMODCACHE", "GOPATH", "GOARM64", "GOARM", "GO386"} {
		if value, ok := os.LookupEnv(key); ok {
			e.env = append(e.env, key+"="+value)
		}
	}
	e.env = append(e.env, "GOROOT="+e.Root, "GOOS="+goos, "GOARCH="+arch, "GOAMD64="+level, "GOENV=off",
		"GOWORK=off", "GOFLAGS=", "GO111MODULE=on", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local",
		"CGO_ENABLED=0", "GOTELEMETRY=off")
	e.ID = model.Digest(model.Encode([]any{e, e.env, authority}))
	return e, nil
}

// ProcessEnv returns an independent copy of the offline Go environment
// for local diagnostic processes. It grants no access to evidence.
func (e Environment) ProcessEnv() []string { return slices.Clone(e.env) }

func (e Environment) Recheck() error {
	now, err := ConditionsFor(e.authority, emit.Target(e.Platform))
	if err != nil {
		return err
	}
	if now.ID != e.ID {
		return fmt.Errorf("toolchain or execution environment changed during verification")
	}
	return nil
}
