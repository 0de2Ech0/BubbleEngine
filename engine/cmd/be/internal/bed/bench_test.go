package bed

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

func TestBenchIncludesOnlyTheBoundObserver(t *testing.T) {
	const pkg = "example.org/m/watch"
	for _, extra := range []string{"", "func init(){}", "var Count int", "import _ \"log/slog\""} {
		src := "package watch\nimport \"log\"\n" + extra + "\nfunc Observe(){log.Print(1)}\nfunc Other(){log.Print(2)}"
		v := emit.View{Module: "example.org/m", Files: map[string]emit.File{"watch/events.go": {Data: []byte(src)}}}
		c := closure{view: v, packages: map[string]*support{}, names: map[string]string{}}
		c.methods = map[string][]string{pkg: {"Observe"}}
		if err := c.need(pkg, "Observe"); (err == nil) != (extra == "") {
			t.Fatal(extra, err)
		}
		if err := c.need(pkg, "Other"); err == nil {
			t.Fatal("unbound observer admitted")
		}
	}
}

func TestBenchProjectionIsTypedAndTraceFree(t *testing.T) {
	v := shop(t, "func quote(n int)(int,error){a,_:=Rate(n); b,e:=Rate(n); return a+b,e}")
	orig := model.Digest(model.Encode(v.Files))
	q := Request{At: "north", Name: "Quote", Bench: true, Args: "[3]", Stubs: map[string]string{"Rate": "[8]"}, Expect: "[16]"}
	j, err := Build(v, q, nil)
	if err != nil {
		t.Fatal(err)
	}
	for path, f := range j.Files {
		for _, bad := range []string{"beDebugStart(", "beDebugStub(", "beDebugRejected(", "beDebugResult(", "beDebugRule(", "sync.Mutex", "reflect.", "encoding/json", ".bubble", "beDebugPlan"} {
			if strings.Contains(string(f.Data), bad) {
				t.Errorf("%s: %s leaked into benchmark", path, bad)
			}
		}
	}
	src := string(j.Files["north/zz_bed_test.go"].Data)
	if !strings.Contains(src, "func BenchmarkBubble(") || !strings.Contains(src, ".Loop()") || strings.Count(src, "Quote(") != 2 || !strings.Contains(src, "Fatal") {
		t.Fatal(src)
	}
	if model.Digest(model.Encode(v.Files)) != orig {
		t.Fatal("mutated view")
	}
	if _, err = Build(v, q, []Watch{{File: "fee.go", Line: 2}}); err == nil {
		t.Fatal("accepted watch")
	}
	for _, value := range []string{"", "[]", "[null]", "[1.2]", `["3"]`, "[9223372036854775808]"} {
		q.Stubs["Rate"] = value
		if _, err = Build(v, q, nil); err == nil {
			t.Errorf("accepted stub %q", value)
		}
	}
	delete(q.Stubs, "Rate")
	if _, err = Build(v, q, nil); err == nil {
		t.Fatal("missing stub")
	}
}

func TestBenchRefusesSharedTextError(t *testing.T) {
	v := shop(t, `func quote(n int)(int,error){
		_, first := Rate(n)
		_, second := Rate(n)
		if first == second { return 777,nil }
		return 500,nil
	}`)
	q := Request{At: "north", Name: "Quote", Args: "[100]", Stubs: map[string]string{
		"Rate": `{"values":[0],"error":"offline"}`,
	}}
	if _, err := Build(v, q, nil); err != nil {
		t.Fatal("ordinary debug must keep per-call errors", err)
	}
	q.Bench, q.Expect = true, "[500]"
	if _, err := Build(v, q, nil); err == nil || !strings.Contains(err.Error(), "stub Rate: benchmark") {
		t.Fatal("preparing one error would change the result from 500 to 777", err)
	}
}

func TestBenchRefusesSharedMutableData(t *testing.T) {
	for _, src := range []string{
		"func f(x []int) int{x[0]++;return x[0]}",
		"func f(x map[string]int)int{x[\"v\"]++;return x[\"v\"]}",
		"func f(x *int)int{*x++;return *x}",
		"func f(x int)[]int{return []int{x}}",
		"type word int\nfunc f(x word) int{return int(x)}",
		"type string []byte\nfunc f(x string)int{x[0]++;return int(x[0])}",
	} {
		v := shop(t, src+"\nfunc quote(n int)(int,error){return Rate(n)}")
		q := Request{At: "north", Name: "f", Function: true, Bench: true, Args: "[1]", Expect: "[2]"}
		if _, err := Build(v, q, nil); err == nil {
			t.Fatal(src)
		}
	}
}

func TestBenchQuotesStringsAndChecksTypedRanges(t *testing.T) {
	v := shop(t, "func f(s string,n int8,ok bool) string{return s}\nfunc quote(n int)(int,error){ return Rate(n)}")
	q := Request{At: "north", Name: "f", Function: true, Bench: true, Args: `["x\"\n// 你好",-128,false]`, Expect: `["x\"\n// 你好"]`}
	if _, err := Build(v, q, nil); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`["",128,false]`, `["",-129,false]`, `[null,1,true]`, `["",1,0]`} {
		q.Args = bad
		if _, err := Build(v, q, nil); err == nil {
			t.Fatal("bad argument accepted", bad)
		}
	}
}
