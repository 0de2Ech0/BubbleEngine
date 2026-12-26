package review

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

const sample = `{
 "version":1,"root":"app@A","module":"example.org/app",
 "assets":{"app@A":{"id":"app","bindings":[{"id":"coverage"}]},"quote@B":{"id":"quote"},"quote@C":{"id":"quote"}},
 "positions":[{"slot":".","ref":"app@A"},{"slot":"east","ref":"quote@B"},{"slot":"west","ref":"quote@B"},{"slot":"old","ref":"quote@C"}],
 "files":{},"graph":{"packages":{
  "app":{"owner":".","version":"app@A","imports":["east","fmt"]},
  "east":{"owner":"east","version":"quote@B","inputs":"source digest"},
  "old":{"owner":"old","version":"quote@C","testImports":["east"]}},
  "effects":{"east":{"declared":"read","needs":[{"kind":"pure"}]},"west":{"declared":"read","needs":[{"kind":"unknown","via":["west","os"]}]}}},
 "facts":[
 {"kind":"wire","at":".","port":"One","to":"east","provider":"Quote"},
 {"kind":"wire","at":".","port":"Two","to":"east","provider":"Quote"},
 {"kind":"port","at":"east","direction":"give","port":"Quote"},
 {"kind":"port","at":"west","direction":"give","port":"Quote"},
 {"kind":"binding","at":"east","port":"Quote","id":"edge"}],
 "architecture":[{"owner":".","rule":"coverage","version":"proof","at":"east","status":"pass"}],
 "previous":{"root":"app@D","positions":[{"slot":"east","ref":"quote@C"}]},
 "forecast":{"environment":"host","units":{"east":{"inputs":"test key"}}}
}`

func hashes(text string) string {
	for i, k := range []string{"A", "B", "C", "D"} {
		text = strings.ReplaceAll(text, "@"+k, "@"+strings.Repeat(string(rune('a'+i)), 64))
	}
	return text
}

func mustView(t *testing.T) View {
	t.Helper()
	v, err := Decode([]byte(hashes(sample)))
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func options() Options { return Options{At: ".", Fan: 1, Lines: 5, Complexity: 2, SlowMS: 100} }
func hints(r Report, rule string) []string {
	var result []string
	for _, f := range r.Findings {
		if f.Rule == rule {
			result = append(result, f.Slot)
		}
	}
	return result
}

func TestOccurrenceAndOwnershipStaySeparate(t *testing.T) {
	v := mustView(t)
	opt := options()
	opt.Negative = &Expectation{Rule: "coverage", Check: "proof", Offer: "Quote", Matches: func(f map[string]string) bool { return f["id"] == "edge" }, BoundBy: func(raw json.RawMessage) bool { return string(raw) == `{"id":"coverage"}` }}
	r, err := Analyze(v, nil, nil, opt)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Positions) != 4 || r.Effects != (Effects{2, 1}) || r.Checkout != nil || r.Cost != nil {
		t.Fatal(r)
	}
	for id, want := range map[string][]string{"missing-negative": {"west"}, "high-fan": {".", "east"}, "wire-alias": {"."}, "wide-effect": {"east"}, "unreferenced-give": {"west"}} {
		if got := hints(r, id); !slices.Equal(got, want) {
			t.Errorf("%s %v want %v", id, got, want)
		}
	}
	if !r.Negative.Bound || len(r.Negative.Decisions) != 1 || !slices.Equal(r.Negative.Attachments["east.Quote"], []string{"edge"}) {
		t.Fatal(r.Negative)
	}
	opt.At = "east"
	opt.Negative.BoundBy = func(json.RawMessage) bool { return false }
	sub, err := Analyze(v, nil, nil, opt)
	if err != nil || len(sub.Positions) != 1 || sub.Negative.Bound || len(sub.Negative.Decisions) != 0 {
		t.Fatal(sub, err)
	}
	site := sub.Positions[0]
	if !slices.Equal(site.Callers, []string{"."}) || !slices.Equal(site.TestCallers, []string{"old"}) || !slices.Equal(site.SameVersion, []string{"west"}) || !slices.Equal(site.OtherVersions, []string{"old"}) || site.Previous != hashes("quote@C") {
		t.Fatal(site)
	}
	if len(sub.Negative.Attachments) != 1 || len(hints(sub, "missing-negative")) != 0 {
		t.Fatal(sub)
	}
}

func TestReviewSignalsRemainLocalAndDeterministic(t *testing.T) {
	v := mustView(t)
	v.Files = Files{"east.go": {Owner: "east"}, "west.go": {Owner: "west"}}
	c := &Checkout{Samples: []Source{
		{Path: "east.go", Functions: []Function{{"east.go:2", "Export", 3, 6, true, false}}, Tests: []Test{{Name: "A", At: "a", Fingerprint: "same"}, {Name: "B", At: "b", Fingerprint: "same"}}},
		{Path: "west.go", Tests: []Test{{Name: "A", At: "a", Fingerprint: "same"}, {At: "x", Empty: true}, {At: "z", Conflicts: []string{"watch_test.go:9"}}}},
	}}
	var prev []byte
	for i := 0; i < 8; i++ {
		r, err := Analyze(v, c, nil, options())
		if err != nil {
			t.Fatal(err)
		}
		for id, want := range map[string]string{"same-body": "east", "complex": "east", "long": "east", "undocumented": "east", "empty-test": "west", "parallel-global": "west"} {
			if got := hints(r, id); !slices.Equal(got, []string{want}) {
				t.Fatal(id, got)
			}
		}
		b, err := json.Marshal(r)
		if err != nil || i != 0 && !bytes.Equal(prev, b) {
			t.Fatal("unstable output", err)
		}
		prev = b
		if strings.Contains(string(b), "Fingerprint") {
			t.Fatal("leaked helper data")
		}
	}
	if strings.Contains(inline("x\x60\n# bad\u202ey"), "\n") || strings.Contains(inline("x\u202ey"), "\u202e") {
		t.Fatal("unsafe Markdown")
	}
}

func TestMalformedViewAndUnknownScope(t *testing.T) {
	for _, raw := range []string{"{}", strings.Replace(sample, "app@A", "app@D", 1), strings.Replace(sample, `"slot":"west"`, `"slot":"east"`, 1), strings.Replace(sample, `"to":"east"`, `"to":"gone"`, 1), strings.Replace(sample, `"files":{}`, `"files":{"../x":{"owner":"east","sha256":"@A"}}`, 1)} {
		if _, err := Decode([]byte(hashes(raw))); err == nil {
			t.Fatal("accepted", raw)
		}
	}
	v := mustView(t)
	bad := options()
	bad.At = "e"
	if _, err := Analyze(v, nil, nil, bad); err == nil {
		t.Fatal("partial name matched")
	}
}

func TestNeedHintRequiresAllSourceAtOnePosition(t *testing.T) {
	v := mustView(t)
	n := 1
	v.Files = Files{"east.go": {Owner: "east", Lines: &n}, "east_test.go": {Owner: "east", Lines: &n}, "west.go": {Owner: "west", Lines: &n}}
	for _, slot := range []string{"east", "west"} {
		v.Facts = append(v.Facts, map[string]string{"at": slot, "kind": "port", "direction": "need", "port": "Rate"})
	}
	c := &Checkout{Samples: []Source{{Path: "east.go", Identifiers: map[string]bool{}}, {Path: "west.go", Identifiers: map[string]bool{"Rate": true}}}}
	check := func(want ...string) {
		t.Helper()
		r, err := Analyze(v, c, nil, options())
		if err != nil || !slices.Equal(hints(r, "unused-need"), want) {
			t.Fatal(r, err)
		}
	}
	check()
	c.Samples = append(c.Samples, Source{Path: "east_test.go", Identifiers: map[string]bool{}})
	check("east")
	c.Samples[2].Identifiers["Rate"] = true
	check()
}
