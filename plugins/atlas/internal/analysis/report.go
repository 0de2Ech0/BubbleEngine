package analysis

import "strings"

// Files is the tracked projection. A view path is never an instruction to open a file.
type Files = map[string]File

// ObserveSource receives the verified bytes of a matching handwritten Go file.
type ObserveSource func(name string, body []byte)

// Difference describes a tracked file missing or changed in the checkout.
type Difference struct {
	Path      string `json:"path"`
	Owner     string `json:"owner"`
	Generated bool   `json:"generated"`
	Kind      string `json:"kind"`
}

// Checkout counts matches and records only tracked paths in its drift details.
type Checkout struct {
	Total   int          `json:"total"`
	Matched int          `json:"matched"`
	Extra   int          `json:"extra"`
	Special int          `json:"special"`
	Drift   []Difference `json:"drift"`
}

// Metadata identifies excluded directory segments in both checkouts and guide links.
func Metadata(part string) bool {
	return strings.EqualFold(part, ".bubble") || strings.EqualFold(part, ".git")
}

// Report is the v1 summary shared by the CLI, page and review notes.
type Report struct {
	Checkout *Checkout    `json:"checkout,omitempty"`
	Version  int          `json:"version"`
	Root     string       `json:"root"`
	Size     size         `json:"size"`
	Before   *size        `json:"before,omitempty"`
	Changes  []fileChange `json:"files"`
	Impact   []impact     `json:"impact"`
	Actual   *receipt     `json:"actual,omitempty"`
	Refused  bool         `json:"refused,omitempty"`
	Guide    *Guide       `json:"guide,omitempty"`
}

// Analyze combines a view with the supplied evidence, keeping refusals distinct from test runs.
func Analyze(v View, actual *Receipt) Report {
	r := Report{Version: 1, Root: v.Root, Size: measure(v.snapshot), Actual: actual}
	if actual != nil && actual.refused {
		r.Actual, r.Refused = nil, true
	}
	if v.Previous != nil {
		size := measure(*v.Previous)
		r.Before = &size
		r.Changes = diffFiles(*v.Previous, v.snapshot)
		r.Impact = explain(v, r.Changes)
	}
	return r
}
