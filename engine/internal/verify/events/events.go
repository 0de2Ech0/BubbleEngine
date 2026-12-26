// Package events checks a go test -json stream without running Go or
// consulting the filesystem, the evidence cache or the project model.
package events

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

type Report struct {
	Ran, Passed, Failed, Skipped, Unconfigured []string
	Finished                                   map[string]bool
	Streams                                    map[string][]byte
	Timings                                    Timings
}

type Timings struct {
	PackagesMS, TestsMS map[string]float64
}

type event struct {
	Package, Test, Action, Output string
	Elapsed                       json.RawMessage
}

// An unknown or malformed optional field must not invalidate an event or
// make the CLI's JSON unencodable. Keep a measured zero distinct from absence.
func (o *Timings) observe(e event) {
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

// Parse retains per-package event bytes for proof replay. The optional
// timing projection never contributes to a verdict.
func Parse(data []byte, ok, observe bool) (Report, error) {
	v := Report{Finished: map[string]bool{}, Streams: map[string][]byte{}}
	var observations *Timings
	if observe {
		observations = &v.Timings
	}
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
	// Each line is independent. Reset even optional fields before
	// decoding into the same scratch space.
	var e event
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		e = event{}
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
		if v.Finished[e.Package] {
			return v, fmt.Errorf("%s: event after package completion", e.Package)
		}
		v.Streams[e.Package] = append(append(v.Streams[e.Package], line...), '\n')
		if e.Test == "" {
			if e.Action == "pass" || e.Action == "skip" || e.Action == "fail" {
				v.Finished[e.Package] = true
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
		for _, pkg := range slices.Sorted(maps.Keys(v.Streams)) {
			if len(problems) > 0 && !problems[pkg] {
				continue
			}
			for _, line := range bytes.Split(v.Streams[pkg], []byte{'\n'}) {
				var e event
				if json.Unmarshal(line, &e) == nil && e.Output != "" {
					details.WriteString(e.Output)
				}
			}
		}
		return v, fmt.Errorf("test %s: %s", strings.Join(failures, ", "), strings.TrimSpace(details.String()))
	}
	if len(active) > 0 {
		return v, fmt.Errorf("incomplete test %s", slices.Sorted(maps.Keys(active))[0])
	}
	if len(v.Finished) == 0 {
		return v, fmt.Errorf("incomplete test session")
	}
	for pkg := range v.Streams {
		if !v.Finished[pkg] {
			return v, fmt.Errorf("incomplete package %s", pkg)
		}
	}
	return v, nil
}
