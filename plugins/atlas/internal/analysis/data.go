// Package analysis interprets Atlas inputs without consulting a filesystem or running code.
package analysis

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"
)

// Keep the wire names visible to encoding/json, including in type errors.
// Aliases expose only the parts of the projection needed by other packages.
type View = view
type Receipt = receipt
type File = file

// A partial reader for the public v1 projection. New display fields may be
// ignored. The engine supplies impact, architecture decisions and forecasts.
type view struct {
	Version int
	snapshot
	Previous              *snapshot
	Changes               []change
	Affected, Withdrawals []string
	Forecast              *forecast
	Claims                []claim
	ProposalSHA256        string
	selected              bool
	head                  string
	Architecture          []finding
	PublicChanges         json.RawMessage `json:"publicChanges,omitempty"`
}

type snapshot struct {
	Root, Module string
	Facts        []map[string]string
	Positions    []position
	Assets       map[string]asset
	Sources      map[string]map[string]file
	Files        Files
	Graph        struct{ Packages map[string]unit }
}
type position struct{ Slot, Ref, Role string }
type asset struct {
	ID                                        string
	Ports, Slots, Bindings, Links, Assertions []json.RawMessage
}
type unit struct {
	Owner, Version, Inputs string
	Imports, TestImports   []string
}
type file struct {
	Owner, SHA256 string
	Generated     bool
	Bytes         int
	Lines         *int
}
type change struct{ Slot, Before, After, Kind string }
type finding struct{ Owner, Rule, Version, Part, At, Port, Status, Reason string }
type forecast struct {
	Required, WouldRun, Reusable, NotRun []string
	Build                                string
	Environment                          string
}
type receipt struct {
	Root         string   `json:"root"`
	Mode         string   `json:"mode"`
	Scope        []string `json:"scope"`
	Environment  string   `json:"environment"`
	Build        string   `json:"build"`
	Required     []string `json:"required"`
	Ran          []string `json:"ran"`
	Reused       []string `json:"reused"`
	Passed       []string `json:"passed"`
	Failed       []string `json:"failed"`
	Blocked      []string `json:"blocked"`
	Skipped      []string `json:"skipped"`
	Unconfigured []string `json:"unconfigured"`
	NotRun       []string `json:"notRun"`
	Units        map[string]struct {
		Reason string `json:"reason"`
	} `json:"units"`
	Processes []struct {
		Millis int `json:"ms"`
		Exit   int `json:"exit"`
	} `json:"processes"`
	Success                   bool `json:"success"`
	operation                 string
	refused, changed, preview bool
	proposal                  json.RawMessage
}

// DecodeReceipt associates a verification (or an explicitly allowed refusal) with one root.
func DecodeReceipt(data []byte, root string, allowRefusal bool) (*Receipt, error) {
	var r struct {
		Schema int
		OK     *bool
		Data   json.RawMessage
		Error  string
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	if r.Schema != 1 || r.OK == nil {
		return nil, fmt.Errorf("expected a schema 1 receipt from be test or a verified change")
	}
	var nested struct {
		Verification, Proposal     json.RawMessage
		Root, Candidate, Operation string
		Base, Ref, Pending         string
		Blocked, Rules             json.RawMessage
		Lost, Withdrawals          []string
		Scope                      []string
		Preview, Committed         bool
	}
	if err := json.Unmarshal(r.Data, &nested); err != nil {
		return nil, err
	}
	if len(nested.Verification) > 0 && string(nested.Verification) != "null" {
		r.Data = nested.Verification
	} else if allowRefusal && !*r.OK && nested.Candidate == root && !nested.Preview && !nested.Committed && nested.Pending == "" && nested.Operation == "" {
		// Admission can reject before any test. A pending operation has
		// already crossed the commit point and is never a refusal.
		var blocked string
		diagnostic := json.Unmarshal(nested.Blocked, &blocked) == nil && blocked != ""
		admission := r.Error != "" && nested.Root == nested.Base && nested.Base != "" &&
			nested.Ref != "" && len(nested.Scope) != 0 && len(nested.Rules) != 0
		if diagnostic || admission || len(nested.Lost)+len(nested.Withdrawals) != 0 {
			return &receipt{Root: root, refused: true, proposal: nested.Proposal}, nil
		}
	}
	var proof receipt
	if err := json.Unmarshal(r.Data, &proof); err != nil {
		return nil, err
	}
	if proof.Root != root || proof.Mode == "" || len(proof.Scope) == 0 || proof.Environment == "" {
		return nil, fmt.Errorf("receipt lacks verification data or belongs to another root")
	}
	proof.Success = *r.OK
	proof.proposal = nested.Proposal
	proof.preview = nested.Preview
	proof.operation = nested.Operation
	proof.changed = *r.OK && !nested.Preview && nested.Operation != "" && nested.Candidate == root && nested.Root == root
	return &proof, nil
}

func (s snapshot) validate() error {
	if s.Root == "" || len(s.Assets) == 0 || s.Graph.Packages == nil || s.Files == nil || len(s.Facts) == 0 {
		return fmt.Errorf("expected a complete architecture view")
	}
	seen := map[string]string{}
	for _, p := range s.Positions {
		if seen[p.Slot] != "" || p.Slot == "" || s.Assets[p.Ref].ID == "" || p.Role == "" {
			return fmt.Errorf("invalid position %q", p.Slot)
		}
		seen[p.Slot] = p.Ref
	}
	if seen["."] != s.Root {
		return fmt.Errorf("missing root position")
	}
	for ref, b := range s.Assets {
		if b.ID == "" || s.Sources[ref] == nil {
			return fmt.Errorf("missing asset summary for %s", ref)
		}
	}
	for _, u := range s.Graph.Packages {
		if u.Version == "" || seen[u.Owner] != u.Version {
			return fmt.Errorf("invalid package owner %s", u.Owner)
		}
	}
	return nil
}

// DecodeView validates the projection and optionally prepares a baseline-free page payload.
func DecodeView(data []byte, withPage bool) (View, json.RawMessage, error) {
	var v view
	if err := json.Unmarshal(data, &v); err != nil {
		return v, nil, err
	}
	if v.Version != 1 {
		return v, nil, fmt.Errorf("expected be view v1, got %d", v.Version)
	}
	if err := v.validate(); err != nil {
		return v, nil, err
	}
	if v.Previous != nil {
		if err := v.Previous.validate(); err != nil {
			return v, nil, err
		}
	}
	// Never include the proposal baseline in a page prepared for review.
	var display map[string]json.RawMessage
	if err := json.Unmarshal(data, &display); err != nil {
		return v, nil, err
	}
	if b, ok := display["baseline"]; ok {
		var current struct{ Base, Head string }
		if err := json.Unmarshal(b, &current); err != nil {
			return v, nil, err
		}
		v.selected = current.Base == v.Root && v.ProposalSHA256 == ""
		v.head = current.Head
		delete(display, "baseline")
	}
	if !withPage {
		return v, nil, nil
	}
	page, err := json.Marshal(display)
	return v, page, err
}

type count struct {
	Lines int `json:"lines"`
	Files int `json:"files"`
	Bytes int `json:"bytes"`
}
type size struct {
	Unique       count               `json:"unique"`
	Expanded     count               `json:"expanded"`
	Physical     count               `json:"physical"`
	Categories   map[string][3]count `json:"categories"`
	Definitions  int                 `json:"definitions"`
	Declarations int                 `json:"declarations"`
}

// HandwrittenGo applies the same file classification as the size report.
func (f file) HandwrittenGo(name string) bool { return category(name, f) == "go" }

func category(name string, f file) string {
	switch {
	case f.Generated:
		return "generated"
	case f.Lines == nil:
		return "binary"
	case strings.Contains("/"+name, "/testdata/") || strings.Contains("/"+name, "/fixtures/"):
		return "fixture"
	case strings.HasSuffix(name, "_test.go"):
		return "test"
	case strings.HasSuffix(name, ".go"):
		return "go"
	case slices.Contains([]string{".css", ".js", ".html"}, path.Ext(name)):
		return "web"
	case strings.HasSuffix(name, ".md"):
		return "doc"
	default:
		return "other"
	}
}

func measure(s snapshot) size {
	result := size{Categories: map[string][3]count{}}
	add := func(set map[string]file, mode int, total *count) {
		for name, f := range set {
			key := category(name, f)
			row := result.Categories[key]
			for _, c := range []*count{total, &row[mode]} {
				c.Bytes += f.Bytes
				c.Files++
				if f.Lines != nil {
					c.Lines += *f.Lines
				}
			}
			result.Categories[key] = row
		}
	}
	for ref, b := range s.Assets {
		result.Definitions++
		result.Declarations += len(b.Ports) + len(b.Slots) + len(b.Links) + len(b.Bindings) + len(b.Assertions)
		add(s.Sources[ref], 0, &result.Unique)
	}
	for _, p := range s.Positions {
		add(s.Sources[p.Ref], 1, &result.Expanded)
	}
	add(s.Files, 2, &result.Physical)
	return result
}
