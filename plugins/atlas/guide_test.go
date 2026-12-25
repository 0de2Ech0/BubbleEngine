package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"

	"testing"
)

func guideFixture() (view, *receipt) {
	v := view{Version: 1}
	v.Root = "shop@1"
	v.selected = true
	v.head = "operation"
	v.Positions = []position{{Slot: ".", Ref: v.Root, Role: "component"}}
	v.Assets = map[string]asset{v.Root: {ID: "shop", Bindings: []json.RawMessage{
		json.RawMessage(`{"id":"refunds","target":"self","timing":"architecture","check":"cover"}`),
		json.RawMessage(`{"id":"case1","target":"west.Quote","group":"returns","timing":"test","check":"equal/1"}`),
	}}, "carrier@1": {ID: "carrier", Ports: []json.RawMessage{json.RawMessage(`{"id":"Quote","dir":"give"}`), json.RawMessage(`{"id":"Status","dir":"give"}`)}}}
	v.Sources = map[string]map[string]file{v.Root: {}, "carrier@1": {}}
	v.Files = map[string]file{}
	v.Graph.Packages = map[string]unit{}
	for _, slot := range []string{"north", "south", "west"} {
		v.Positions = append(v.Positions, position{Slot: slot, Ref: "carrier@1", Role: "component"})
		v.Files[slot+"/quote.go"] = file{Owner: slot}
		v.Graph.Packages["pkg/"+slot] = unit{Owner: slot, Version: "carrier@1"}
		v.Architecture = append(v.Architecture, finding{At: slot, Owner: ".", Rule: "refunds", Port: "Quote", Status: "pass"})
	}
	v.Files["west/zz_bubble_test.go"] = file{Owner: "west", Generated: true}
	v.Facts = []map[string]string{{"kind": "binding", "at": "west", "owner": ".", "source": v.Root, "port": "Quote", "timing": "test", "group": "returns", "id": "case1", "check": "equal/1", "input": "4", "want": "0"}}
	v.Claims = []claim{{Owner: ".", Version: v.Root, Position: "west", Binding: declaration{ID: "case1"}, Test: "t"}}
	v.Forecast = &forecast{Environment: "env", Required: []string{"t", "u"}, Reusable: []string{"t", "u"}}
	a := &receipt{Root: v.Root, Mode: "all", Scope: []string{"."}, Environment: "env", Build: "built", Success: true, Required: []string{"t", "u"}, Ran: []string{"t", "t/sub"}, Passed: []string{"t", "t/sub"}, Reused: []string{"u"}}
	return v, a
}
func lookupGuide(t *testing.T, v view, r report, query string) *guide {
	t.Helper()
	g, err := locate(v, r, query)
	if err != nil {
		t.Fatal(err)
	}
	return g
}
func TestGuideSeparatesSitesPortsAndOwners(t *testing.T) {
	v, _ := guideFixture()
	v.Facts = nil
	v.Claims = nil
	v.ProposalSHA256 = "preview"
	v.Architecture[2].Status = "reject"
	v.Architecture[2].Reason = "missing binding"
	g := lookupGuide(t, v, report{}, "west/quote.go")
	if !g.Ambiguous || len(g.Sites) != 2 || g.Stage != "preview" || g.Evidence.Status != "unknown" {
		t.Fatalf("file can define several ports: %+v", g)
	}
	for _, slot := range []string{"north", "south", "west"} {
		s := lookupGuide(t, v, report{}, slot+".Quote").Sites[0]
		if s.Owner != slot || len(s.SameVersion) != 2 || slices.Contains(s.SameVersion, slot) || len(s.Rules) != 1 || s.Rules[0].Owner != "." || (s.Rules[0].Status == "reject") != (slot == "west") || len(s.Bindings) != 0 {
			t.Fatalf("wrong scope %s: %+v", slot, s)
		}
	}
	if _, err := locate(v, report{}, "somewhere.Quote"); err == nil {
		t.Fatal("invented a location")
	}
	if got := lookupGuide(t, v, report{}, "west.Status").Sites[0].Rules; len(got) != 0 {
		t.Fatal(got)
	}
}
func TestGuideReportOwnsPageCount(t *testing.T) {
	v := view{}
	v.Root = "report@1"
	v.Assets = map[string]asset{v.Root: {ID: "report", Bindings: []json.RawMessage{json.RawMessage(`{"id":"pages","target":"paginator.Count","timing":"test","want":2}`)}}, "p@1": {ID: "p", Ports: []json.RawMessage{json.RawMessage(`{"id":"Count","dir":"give"}`)}}}
	v.Positions = []position{{Slot: ".", Ref: v.Root}, {Slot: "paginator", Ref: "p@1"}}
	v.Facts = []map[string]string{
		{"kind": "wire", "at": "layout", "port": "Pages", "to": "paginator", "provider": "Count"},
		{"kind": "binding", "at": "paginator", "port": "Count", "owner": ".", "source": v.Root, "id": "pages", "timing": "test", "want": "2"},
		{"kind": "dependency", "at": "indirect", "path": "paper/pages", "mode": "production"},
	}
	v.Graph.Packages = map[string]unit{"paper/pages": {Owner: "paginator"}, "paper/format": {Owner: "layout", Imports: []string{"paper/pages"}}, "paper/report": {Owner: ".", Imports: []string{"paper/format"}, TestImports: []string{"paper/pages"}}}
	s := lookupGuide(t, v, report{}, "paginator.Count").Sites[0]
	if !slices.Equal(s.Wires, []string{"layout.Pages"}) || !slices.Equal(s.Imports, []string{"layout"}) || !slices.Equal(s.TestImports, []string{"."}) || s.Runtime != "unknown" || len(s.Bindings) != 1 || s.Bindings[0].Owner != "." || s.Bindings[0].Want != "2" {
		t.Fatalf("caller ≠ owner: %+v", s)
	}
}
func TestGuideProofNeedsMatchingSelectionAndCompleteExecution(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		edit       func(*view, *report)
	}{
		{"matching", "passed", func(v *view, r *report) {}},
		{"single replacement", "wrong-root", func(v *view, r *report) {
			v.Root = "shop@2"
			v.Positions[3].Ref = "carrier@2"
			v.Assets["carrier@2"] = v.Assets["carrier@1"]
		}},
		{"environment", "environment-mismatch", func(v *view, r *report) { r.Actual.Environment = "other" }},
		{"snapshot", "environment-unknown", func(v *view, r *report) { v.Forecast = nil }},
		{"filtered", "scope-mismatch", func(v *view, r *report) { r.Actual.Mode = "external" }},
		{"local", "scope-mismatch", func(v *view, r *report) { r.Actual.Scope = []string{"north"} }},
		{"unrelated file", "checkout-mismatch", func(v *view, r *report) { r.Checkout = &checkout{Extra: 1} }},
		{"missing", "checkout-mismatch", func(v *view, r *report) { r.Checkout = &checkout{Total: 1} }},
		{"stale", "superseded", func(v *view, r *report) { r.Actual.operation = "earlier" }},
		{"only subtest", "incomplete", func(v *view, r *report) { r.Actual.Passed = []string{"t/sub"} }},
		{"both executed and reused", "incomplete", func(v *view, r *report) { r.Actual.Reused = []string{"t", "u"} }},
		{"dropped obligation", "incomplete", func(v *view, r *report) { r.Actual.Required = []string{"u"} }},
		{"unsuccessful", "failed", func(v *view, r *report) { r.Actual.Success = false }},
		{"failed case", "failed", func(v *view, r *report) { r.Actual.Failed = []string{"t/sub"} }},
		{"skipped", "incomplete", func(v *view, r *report) { r.Actual.Skipped = []string{"t"} }},
		{"preview", "preview", func(v *view, r *report) { v.ProposalSHA256 = "plan" }},
		{"refusal", "refused", func(v *view, r *report) { r.Actual.refused = true }},
		{"without receipt", "unknown", func(v *view, r *report) { r.Actual = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, a := guideFixture()
			r := report{Actual: a}
			tc.edit(&v, &r)
			g := lookupGuide(t, v, r, "west.Quote")
			if g.Evidence.Status != tc.want || len(g.Sites[0].Rules) != 1 {
				t.Fatalf("want %s with requirement preserved, got %+v", tc.want, g)
			}
			if tc.want == "passed" && (g.Evidence.Ran != 1 || g.Evidence.Reused != 1 || g.Sites[0].Bindings[0].Test != "t" || g.Sites[0].Bindings[0].Group != "returns") {
				t.Fatal(g)
			}
		})
	}
}
func TestGuideOutputIsLocalDeterministicAndReadOnly(t *testing.T) {
	v, a := guideFixture()
	v.Architecture[2].Status = "reject"
	v.Architecture[2].Reason = "untrusted | text\n## surprise " + string(rune(96)) + "x " + string(rune(0x202e)) + " C:\\Users\\private\\file or /home/private/key"
	r := report{Actual: a}
	g := lookupGuide(t, v, r, "west.Quote")
	if g.Evidence.Status == "passed" {
		t.Fatal("green tests hid rejected coverage")
	}
	dir := t.TempDir()
	args := guidePaths{view: filepath.Join(dir, "view.json"), out: filepath.Join(dir, "answer.md")}
	md := g.markdown(args)
	if !bytes.Equal(md, g.markdown(args)) {
		t.Fatal("unstable guide")
	}
	for _, bad := range []string{dir, "\n## surprise", "| text", "private", "\\Users", string(rune(0x202e))} {
		if bytes.Contains(md, []byte(bad)) {
			t.Fatalf("unsafe output %q\n%s", bad, md)
		}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(args.view, raw, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := []string{args.view, "--at", "west.Quote", "--guide", args.out}
	var out bytes.Buffer
	if err = run(cmd, &out); err != nil {
		t.Fatal(err)
	}
	var result struct{ Guide *guide }
	if json.Unmarshal(out.Bytes(), &result) != nil || result.Guide == nil || result.Guide.Sites[0].Owner != "west" {
		t.Fatal(out.String())
	}
	first, err := os.ReadFile(args.out)
	if err != nil {
		t.Fatal(err)
	}
	if err = run(cmd, &out); err == nil {
		t.Fatal("overwrote a guide")
	}
	for _, c := range [][]string{{args.view, "--guide", args.out + "-invalid"}, {args.view, "--at", "../west"}, {args.view, "--at", "west", "--guide", filepath.Join(dir, "missing", "never.md")}} {
		if run(c, &out) == nil {
			t.Fatal("unexpected success", c)
		}
	}
	original, e := os.ReadFile(args.view)
	second, f := os.ReadFile(args.out)
	if e != nil || f != nil || !bytes.Equal(raw, original) || !bytes.Equal(first, second) {
		t.Fatal("modified input or output after refusal")
	}
}

func TestGuideChecksProposalReceiptAndOutputBoundary(t *testing.T) {
	dir := t.TempDir()
	plan := filepath.Join(dir, "p (1).json")
	raw := []byte(`{"n":9007199254740993,"id":"plan"}`)
	if err := os.WriteFile(plan, raw, 0600); err != nil {
		t.Fatal(err)
	}
	v, a := guideFixture()
	g := guide{}
	a.proposal = json.RawMessage(`{"id":"plan","n":9007199254740992}`)
	if g.checkProposal(plan, v, a) == nil {
		t.Fatal("accepted plan with different integer")
	}
	a.proposal = json.RawMessage(`{"id":"plan","n":9007199254740993}`)
	if err := g.checkProposal(plan, v, a); err != nil {
		t.Fatal(err)
	}
	v.ProposalSHA256 = "different"
	if g.checkProposal(plan, v, a) == nil {
		t.Fatal("preview checked against unrelated receipt")
	}
	v.ProposalSHA256 = g.ProposalSHA256
	if err := g.checkProposal(plan, v, nil); err != nil {
		t.Fatal(err)
	}
	paths := guidePaths{out: filepath.Join(dir, "out.md"), checkout: dir}
	if paths.checkOutputs() == nil {
		t.Fatal("output in checkout")
	}
	if paths.link("plan", plan) != "[plan](p%20%281%29.json)" || paths.link("plan", filepath.Join(dir, "..", "outsider")) != "plan" {
		t.Fatal("unsafe links")
	}
	paths.checkout = ""
	if err := os.Mkdir(filepath.Join(dir, ".bubble"), 0700); err != nil {
		t.Fatal(err)
	}
	if paths.checkOutputs() == nil {
		t.Fatal("output in model workspace")
	}
	denied := filepath.Join(dir, "deny.json")
	if err := os.WriteFile(denied, []byte(`{"ok":false,"schema":1,"data":{"root":"other","candidate":"shop@1","blocked":"gap"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readResult(denied, "shop@2", true); err == nil {
		t.Fatal("accepted refusal of other proposal")
	}
	if _, err := readReceipt(denied, "shop@1"); err == nil {
		t.Fatal("refusal treated as test receipt")
	}
	proof, err := readResult(denied, "shop@1", true)
	if err != nil || !proof.refused {
		t.Fatal(err)
	}
}
