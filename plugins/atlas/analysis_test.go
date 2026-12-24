package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDistinctVersionAndPhysicalCounts(t *testing.T) {
	lines := 12
	shared := file{Bytes: 33, Lines: &lines}
	s := snapshot{
		Assets:    map[string]asset{"one": {ID: "rate"}, "two": {ID: "rate"}},
		Positions: []position{{Slot: "n", Ref: "one"}, {Slot: "s", Ref: "one"}, {Slot: "e", Ref: "two"}},
		Sources:   map[string]map[string]file{"one": {"rate.go": shared}, "two": {"rate.go": shared}},
		Files:     map[string]file{"n/rate.go": shared, "s/rate.go": shared, "e/rate.go": shared, "n/zz.go": {Generated: true, Lines: &lines}},
	}
	got := measure(s)
	if got.Unique.Lines != 24 || got.Expanded.Lines != 36 || got.Physical.Lines != 48 || got.Categories["generated"][2].Lines != 12 {
		t.Fatal(got)
	}
}
func TestPathsFollowOnlyDirectTestImports(t *testing.T) {
	u := map[string]unit{"a": {Owner: "app", TestImports: []string{"b"}}, "b": {Owner: "logic", Imports: []string{"c"}, TestImports: []string{"d"}}, "c": {Owner: "leaf"}, "d": {Owner: "fixture"}}
	if got := route("a", u, map[string]bool{"leaf": true}, "after"); got.Kind != "test" || !reflect.DeepEqual(got.Path, []string{"app", "logic", "leaf"}) {
		t.Fatal(got)
	}
	if got := route("a", u, map[string]bool{"fixture": true}, "after"); got.Path != nil {
		t.Fatal(got)
	}
}
func TestLocalPageAndExactReceipt(t *testing.T) {
	raw := json.RawMessage(`{"doc":"</script><p>private" }`)
	output, err := render(raw, report{})
	if err != nil || bytes.Contains(output, []byte("</script><p>private")) || bytes.Contains(output, []byte("/*DATA*/")) {
		t.Fatal("unsafe embedding", err)
	}
	path := filepath.Join(t.TempDir(), "result.json")
	if err := os.WriteFile(path, []byte(`{"schema":1,"ok":false,"data":{"verification":{"root":"v2","scope":["."],"environment":"e","mode":"all","failed":["t"]}}}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readReceipt(path, "v1"); err == nil {
		t.Fatal("accepted different version")
	}
	actual, err := readReceipt(path, "v2")
	if err != nil || actual.Success || len(actual.Failed) != 1 {
		t.Fatal(actual, err)
	}
	if err := save(path, output); err == nil {
		t.Fatal("overwrote receipt")
	}
}
