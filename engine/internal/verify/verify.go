package verify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"example.org/bubbleengine/internal/model"
	"example.org/bubbleengine/internal/policy"
)

type Verification struct {
	Root          string              `json:"root,omitempty"`
	Scope         []string            `json:"scope,omitempty"`
	Quick         bool                `json:"quick,omitempty"`
	Architecture  []policy.Finding    `json:"architecture,omitempty"`
	Claims        []Outcome           `json:"claims"`
	Mode          string              `json:"mode"`
	Environment   string              `json:"environment"`
	CompilerCache string              `json:"compilerCache"`
	Build         string              `json:"build"`
	Processes     []Process           `json:"processes"`
	Units         map[string]Decision `json:"units"`
	Affected      []string            `json:"affected"`
	Required      []string            `json:"required"`
	Ran           []string            `json:"ran"`
	Passed        []string            `json:"passed"`
	Reused        []string            `json:"reused"`
	Unconfigured  []string            `json:"unconfigured"`
	NotRun        []string            `json:"notRun"`
	Skipped       []string            `json:"skipped"`
	Failed        []string            `json:"failed"`
	Blocked       []string            `json:"blocked"`
	Observations  *Observations       `json:"-"` // Presented separately, never serialized into review notes.
	finished      map[string]bool
	streams       map[string][]byte
}

type Process struct {
	Args   []string `json:"arguments"`
	Millis int64    `json:"ms"`
	Exit   int      `json:"exit"`
}

type Decision struct {
	Slot     string `json:"slot"`
	Version  string `json:"version"`
	Inputs   string `json:"inputs"`
	Reason   string `json:"reason"`
	Evidence string `json:"evidence,omitempty"`
}

// Observations describe only this execution. The same test may satisfy
// several claims, so timings use package and test IDs, never claim IDs.
type Observations struct {
	ExecuteMS  int64              `json:"executeMs"`
	ProcessCPU []*CPUTime         `json:"processCpu,omitempty"`
	PackagesMS map[string]float64 `json:"packagesMs,omitempty"`
	TestsMS    map[string]float64 `json:"testsMs,omitempty"`
}

type CPUTime struct {
	UserUS   int64 `json:"userUs"`
	SystemUS int64 `json:"systemUs"`
}

type event struct {
	Package, Test, Action, Output string
	Elapsed                       json.RawMessage
}

// An unknown or malformed optional field must not invalidate an event or
// make the CLI's JSON unencodable. Keep a measured zero distinct from absence.
func (o *Observations) observe(e event) {
	if o == nil || len(e.Elapsed) == 0 || (e.Action != "pass" && e.Action != "fail") {
		return
	}
	seconds, err := strconv.ParseFloat(string(e.Elapsed), 64)
	ms := seconds * 1000
	if err != nil || ms < 0 || math.IsInf(ms, 0) || math.IsNaN(ms) {
		return
	}
	// Go may round a package duration to milliseconds before encoding
	// seconds. Correct a single floating-point step, keeping finer timings.
	if whole := math.Round(ms); math.Nextafter(ms, whole) == whole {
		ms = math.Abs(whole) // also normalize negative zero
	}
	if e.Test == "" {
		if o.PackagesMS == nil {
			o.PackagesMS = make(map[string]float64)
		}
		o.PackagesMS[e.Package] = ms
	} else {
		if o.TestsMS == nil {
			o.TestsMS = make(map[string]float64)
		}
		o.TestsMS[e.Package+"::"+e.Test] = ms
	}
}

// TestResults checks the actual sequence, not just the go process status.
// A package with no cases may be built, but provides no passing test.
func TestResults(data []byte, ok bool) (Verification, error) {
	return testResults(data, ok, nil)
}

func testResults(data []byte, ok bool, observations *Observations) (Verification, error) {
	v := Verification{finished: map[string]bool{}, streams: map[string][]byte{}}
	active := map[string]bool{}
	count := map[string]int{}
	seen := map[string]bool{}
	problems := map[string]bool{}
	var failures []string
	var compiler strings.Builder
	record := func(pkg, id, action string) {
		if action == "fail" {
			v.Failed = append(v.Failed, id)
		} else {
			v.Skipped = append(v.Skipped, id)
		}
		failures = append(failures, id+" "+action)
		problems[pkg] = true
	}
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var e event
		if err := json.Unmarshal(line, &e); err != nil {
			return v, fmt.Errorf("invalid test output: %s", line)
		}
		if e.Package == "" {
			// Newer drivers emit separate build events before the package
			// failure. Keep the diagnostic, never replay it as a test.
			if !ok && e.Test == "" && (e.Action == "build-output" || e.Action == "build-fail") {
				var build struct{ ImportPath string }
				if json.Unmarshal(line, &build) == nil && build.ImportPath != "" {
					compiler.WriteString(e.Output)
					continue
				}
			}
			return v, fmt.Errorf("invalid test output: %s", line)
		}
		if v.finished[e.Package] {
			return v, fmt.Errorf("%s: event after package completion", e.Package)
		}
		v.streams[e.Package] = append(append(v.streams[e.Package], line...), '\n')
		if e.Test == "" {
			if e.Action == "pass" || e.Action == "skip" || e.Action == "fail" {
				v.finished[e.Package] = true
				observations.observe(e)
				if count[e.Package] == 0 && e.Action != "fail" {
					v.Unconfigured = append(v.Unconfigured, e.Package)
				}
				if !problems[e.Package] && (e.Action == "fail" || e.Action == "skip" && count[e.Package] > 0) {
					record(e.Package, e.Package, e.Action)
				}
			}
			continue
		}
		id := e.Package + "::" + e.Test
		switch e.Action {
		case "run":
			if seen[id] {
				return v, fmt.Errorf("incomplete test %s: duplicate start", id)
			}
			seen[id] = true
			active[id] = true
			count[e.Package]++
			v.Ran = append(v.Ran, id)
		case "pass", "skip", "fail":
			if !active[id] {
				return v, fmt.Errorf("%s: missing test start", id)
			}
			delete(active, id)
			observations.observe(e)
			if e.Action == "pass" {
				v.Passed = append(v.Passed, id)
			} else {
				record(e.Package, id, e.Action)
			}
		}
	}
	if len(failures) > 0 || !ok {
		var details strings.Builder
		details.WriteString(compiler.String())
		for _, pkg := range model.Keys(v.streams) {
			if len(problems) > 0 && !problems[pkg] {
				continue
			}
			for _, line := range bytes.Split(v.streams[pkg], []byte{'\n'}) {
				var e event
				if json.Unmarshal(line, &e) == nil && e.Output != "" {
					details.WriteString(e.Output)
				}
			}
		}
		return v, fmt.Errorf("test %s: %s", strings.Join(failures, ", "), strings.TrimSpace(details.String()))
	}
	if len(active) > 0 {
		return v, fmt.Errorf("incomplete test %s", model.Keys(active)[0])
	}
	if len(v.finished) == 0 {
		return v, fmt.Errorf("incomplete test session")
	}
	for pkg := range v.streams {
		if !v.finished[pkg] {
			return v, fmt.Errorf("incomplete package %s", pkg)
		}
	}
	return v, nil
}

func confirm(v Verification, pkg string, required []string) error {
	if !v.finished[pkg] {
		return fmt.Errorf("missing package result %s", pkg)
	}
	for _, id := range required {
		if !slices.Contains(v.Passed, id) {
			return fmt.Errorf("required test not executed: %s", id)
		}
	}
	return nil
}
