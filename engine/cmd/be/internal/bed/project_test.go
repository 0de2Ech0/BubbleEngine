package bed

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
)

func shop(t *testing.T, src string) emit.View {
	t.Helper()
	db, ref := fixture.NativeMinimal()
	root := db[ref]
	root.Slots = slices.Clone(root.Slots)
	north := db[root.Slots[0].Ref]
	north.Files = maps.Clone(north.Files)
	north.Files["fee.go"] = []byte("package shipping\n" + src)
	root.Slots[0].Ref = db.Put(north)
	v, err := emit.Render(db, db.Put(root))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDebugIsolatesOneBubbleWithoutChangingItsView(t *testing.T) {
	v := shop(t, "func quote(n int)(int,error){return Rate(n)}")
	old := model.Digest(model.Encode(v.Files))
	q := Request{At: "north", Name: "Quote", Args: "[3]", Stubs: map[string]string{"Rate": "[8]"}}
	j, err := Build(v, q, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(j.Stubs) != 1 || j.Stubs[0].Provider != "rate.Charge" || j.Stubs[0].Values != 1 || !j.Stubs[0].Error {
		t.Fatal(j.Stubs)
	}
	if !bytes.Contains(j.Files["north/zz_bed.go"].Data, []byte("beDebugStub(")) {
		t.Fatal("no stub")
	}
	for path, f := range j.Files {
		if path != "go.mod" && !strings.HasPrefix(path, "north/") || strings.Contains(path, "zz_bubble") || bytes.Contains(f.Data, []byte("example.org/shipping/rate")) {
			t.Fatal(path)
		}
	}
	if model.Digest(model.Encode(v.Files)) != old {
		t.Fatal("source view changed")
	}
	q.Stubs["Other"] = "[0]"
	if _, err := Build(v, q, nil); err == nil {
		t.Fatal("accepted imaginary dependency")
	}
}

func TestDebugLocalFunctionFollowsNamesAndRetainsLines(t *testing.T) {
	v := shop(t, `import "fmt"
var global = fmt.Sprint("do not copy")
func init(){panic(global)}
func helper(x int)int{return x+1}
func focus(x int)int{
 global:=helper(x)
 return global
}
func quote(n int)(int,error){return Rate(n)}`)
	j, err := Build(v, Request{At: "north", Name: "focus", Function: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	data := string(j.Files["north/fee.go"].Data)
	if len(j.Stubs) != 0 || strings.Contains(data, "fmt") || strings.Contains(data, "panic") || !strings.Contains(data, "func helper") || strings.Count(strings.Split(data, "func focus")[0], "\n") != 5 {
		t.Fatal(data, j.Stubs)
	}
	j, err = Build(v, Request{At: "north", Name: "quote", Function: true}, nil)
	if err != nil || len(j.Stubs) != 1 || j.Stubs[0].Name != "Rate" {
		t.Fatal(j.Stubs, err)
	}
}

func TestFunctionProjectionDistinguishesEmbedInstructionsFromText(t *testing.T) {
	q := Request{At: "north", Name: "text", Function: true}
	v := shop(t, "// Documentation for //go:embed sample.txt\n"+
		"/* //go:embed ignored */\n"+
		"func text() string { return \"//go:embed sample.txt\" + `\n//go:embed raw.txt\n` }\n"+
		"func quote(n int)(int,error){return Rate(n)}")
	j, err := Build(v, q, nil)
	if err != nil {
		t.Fatal(err)
	}
	src := string(j.Files["north/fee.go"].Data)
	if !strings.Contains(src, "\"//go:embed sample.txt\"") || !strings.Contains(src, "\n//go:embed raw.txt\n") {
		t.Fatalf("lost literal content: %s", src)
	}

	v = shop(t, `import _ "embed"
//go:embed fee.go
var asset string
func text() string { return asset }
func quote(n int)(int,error){return Rate(n)}`)
	if _, err := Build(v, q, nil); err == nil || !strings.Contains(err.Error(), "whole Bubble mode for embedded assets") {
		t.Fatalf("detached the embedded variable from its asset: %v", err)
	}
}

func TestDebugRejectsSharedExecutablesAndReservedNames(t *testing.T) {
	for _, src := range []string{
		"func quote(n int)(int,error){beDebugWatch:=n;return beDebugWatch,nil}",
		"import ext \"example.org/shipping/rate\"\nfunc quote(n int)(int,error){return ext.Charge(n)}",
	} {
		v := shop(t, src)
		if _, err := Build(v, Request{At: "north", Name: "Quote"}, nil); err == nil || !strings.Contains(err.Error(), "reserved") && !strings.Contains(err.Error(), "executable") {
			t.Error(err)
		}
	}
}

func TestDebugTypeClosureDoesNotPullInitializersOrObservers(t *testing.T) {
	const pkg = "example.org/shipping/domain"
	const data = `package domain
 import "log"
 type Order struct{ Items []item }
 type item int
 const ( Busy item=iota+1; Idle )
 const Unrelated=4
 func (i item) Error()string{return "busy"}
 func Before(i Order)int{if i.Items==nil{return 0};return 1}
 func After(i Order)int{log.Print(i);return 1}
 func Observe(){log.Print("never")}
 func init(){Observe()}
 var Value = 9
 `
	v := emit.View{Module: "example.org/shipping", Files: map[string]emit.File{"domain/types.go": {Data: []byte(data)}}}
	c := closure{v, map[string][]string{pkg: {"Before", "After"}}, map[string]*support{}, map[string]string{}}
	for _, id := range []string{"Before", "Busy", "Order"} {
		if err := c.need(pkg, id); err != nil {
			t.Fatal(id, err)
		}
	}
	for _, id := range []string{"After", "Observe", "Value"} {
		if err := c.need(pkg, id); err == nil {
			t.Errorf("accepted %s", id)
		}
	}
	out := map[string]emit.File{}
	if err := c.materialize(out); err != nil {
		t.Fatal(err)
	}
	text := string(out["domain/zz_bed_types_0.go"].Data)
	for _, id := range []string{"type Order", "type item", "Busy", "Idle", "iota", "Error()", "Before"} {
		if !strings.Contains(text, id) {
			t.Error("missing", id, text)
		}
	}
	for _, id := range []string{"log", "init", "Unrelated", "Observe", "After", "Value"} {
		if strings.Contains(text, id) {
			t.Error("leak", id, text)
		}
	}
}
