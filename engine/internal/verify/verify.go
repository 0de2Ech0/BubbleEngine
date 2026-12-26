package verify

import (
	"fmt"
	"slices"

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

// TestResults checks the actual sequence, not just the go process status.
// A package with no cases may be built, but provides no passing test.
func TestResults(data []byte, ok bool) (Verification, error) {
	return testResults(data, ok, nil)
}

func testResults(data []byte, ok bool, observations *Observations) (Verification, error) {
	report, err := Parse(data, ok, observations != nil)
	if observations != nil {
		observations.PackagesMS = report.Timings.PackagesMS
		observations.TestsMS = report.Timings.TestsMS
	}
	return Verification{
		Ran: report.Ran, Passed: report.Passed, Failed: report.Failed, Skipped: report.Skipped,
		Unconfigured: report.Unconfigured, finished: report.Finished, streams: report.Streams,
	}, err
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
