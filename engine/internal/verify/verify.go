package verify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/model"
	"example.org/bubbleengine/internal/policy"
)

type Verification struct {
	Root          string              `json:"root,omitempty"`
	Scope         []string            `json:"scope,omitempty"`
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

type event struct{ Package, Test, Action, Output string }

// TestResults checks the actual sequence, not just the go process status.
// A package with no cases may be built, but provides no passing test.
func TestResults(data []byte, ok bool) (Verification, error) {
	v := Verification{finished: map[string]bool{}, streams: map[string][]byte{}}
	active := map[string]bool{}
	count := map[string]int{}
	seen := map[string]bool{}
	problems := map[string]bool{}
	var failures []string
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
		if err := json.Unmarshal(line, &e); err != nil || e.Package == "" {
			return v, fmt.Errorf("invalid test output: %s", line)
		}
		if v.finished[e.Package] {
			return v, fmt.Errorf("%s: event after package completion", e.Package)
		}
		v.streams[e.Package] = append(append(v.streams[e.Package], line...), '\n')
		if e.Test == "" {
			if e.Action == "pass" || e.Action == "skip" || e.Action == "fail" {
				v.finished[e.Package] = true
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
			if e.Action == "pass" {
				v.Passed = append(v.Passed, id)
			} else {
				record(e.Package, id, e.Action)
			}
		}
	}
	if len(failures) > 0 || !ok {
		var details strings.Builder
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
