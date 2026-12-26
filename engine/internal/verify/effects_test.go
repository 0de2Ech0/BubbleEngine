package verify

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

func TestProtectedAssemblyAndEffectPath(t *testing.T) {
	db := model.Catalog{}
	offer := boundary.Port{ID: "Call", Dir: "give", Sig: "func(int) (int, error)"}
	child := db.Put(model.Bubble{ID: "provider", Go: "provider", Effect: "unknown", Ports: []boundary.Port{offer}, Files: map[string][]byte{
		"source.go": []byte("package provider\nfunc Call(n int)(int,error){return n,nil}"),
	}})
	group := db.Put(model.Bubble{ID: "group", Ports: []boundary.Port{offer}, Slots: []model.Slot{{ID: "engine", Ref: child}}, Links: []model.Link{{Need: "self.Call", Give: "engine.Call"}}})
	build := func(pkg string) (Index, error) {
		app := db.Put(model.Bubble{ID: "app", Go: "app", Files: map[string][]byte{"app.go": []byte("package app\nimport api \"demo.local/" + pkg + "\"\nfunc Run()(int,error){return api.Call(1)}")}})
		root := db.Put(model.Bubble{ID: "demo", Slots: []model.Slot{{ID: "api", Ref: group}, {ID: "user", Ref: app}}, Bindings: []model.Binding{{ID: "log", Target: "api.Call", Timing: "run", Phase: "on_failure", Check: "cause/1"}}, Files: map[string][]byte{"go.mod": []byte("module demo.local\n")}})
		view, err := emit.Render(db, root)
		if err != nil {
			return Index{}, err
		}
		return Analyze(view)
	}
	idx, err := build("api")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, req := range idx.Effects["user"].Needs {
		if strings.Join(req.Via, "/") == "user/api/api/engine" && req.Kind == "unknown" {
			found = true
		}
	}
	if !found {
		t.Fatal(idx.Effects)
	}
	if _, err := build("api/engine"); err == nil || !strings.Contains(err.Error(), "bypass api.Call") {
		t.Fatal(err)
	}
}

func TestValueComputationDoesNotDependOnTestDriver(t *testing.T) {
	db := model.Catalog{}
	b := model.Bubble{ID: "price", Go: "price", Effect: "pure", Files: map[string][]byte{"go.mod": []byte("module example.org/price\n")}}
	assess := func(code, want string) Effect {
		t.Helper()
		b.Files["rate.go"] = []byte("package price\n" + code + "\n")
		v, err := emit.Render(db, db.Put(b))
		if err != nil {
			t.Fatal(err)
		}
		idx, err := Analyze(v)
		if err != nil {
			t.Fatal(err)
		}
		e := idx.Effects["."]
		if len(e.Needs) != 1 || e.Needs[0].Kind != want {
			t.Errorf("%s: want %s, got %+v", code, want, e)
		}
		if len(idx.ToolNeeds) == 0 || idx.ToolNeeds[len(idx.ToolNeeds)-1].Kind != "write" {
			t.Error("missing tool effects")
		}
		return e
	}
	const value = "type Parcel struct{Weight int; Tax struct{Value int}}\nfunc Price(p Parcel)int{fee:=p.Tax.Value;for i:=0;i<2;i++{fee+=p.Weight};return fee}"
	assess(value, "pure")
	b.Files["rate_test.go"] = []byte(`package price
import ("os";"testing")
func TestFee(t *testing.T){if _,err:=os.ReadFile("tax.txt");err!=nil{t.Fatal("no fixture")}}`)
	if e := assess(value, "pure"); len(e.TestNeeds) < 2 || e.TestNeeds[0].Kind != "read" || e.TestNeeds[0].Read != "tax.txt" || e.TestNeeds[0].Via[1] != "rate_test.go" {
		t.Fatal(e)
	}
	b.Files["rate_test.go"] = []byte(`package price
import ("os";"testing")
func TestFee(t *testing.T){if err:=os.WriteFile("tax.txt",nil,0600);err!=nil{t.Fatal(err)}}`)
	if e := assess(value, "pure"); e.TestNeeds[0].Kind != "unknown" {
		t.Fatal(e)
	}
	delete(b.Files, "rate_test.go")
	if e := assess(value, "pure"); len(e.TestNeeds) != 0 {
		t.Fatal(e)
	}
	b.Files["rate.s"] = []byte("// external implementation\n")
	assess(value, "unknown")
	delete(b.Files, "rate.s")
	for _, bad := range []string{
		"var count int\nfunc Price()int{count++;return count}",
		"type Order struct{F func()int}\nfunc Price(o Order)int{return o.F()}",
		"type Args = []int\nfunc Price(p Args)int{return p[0]}",
		"func Price(n int)int{for i:=0;i<2;i++{i=0};return n}",
		"func Price(n int)int{for i:=0;i<2;i++{(i)=0};return n}",
		"func Price(n int)int{for i:=0;i<2;i++{((i))--};return n}",
		"func Price(n int)int{for i:=0;i<n;i++{n++};return n}",
		"func Price(f func()int)int{return f()}",
		`import "os";func Price() error { return os.WriteFile("tax.txt",nil,0600) }`,
		`import "os";func Price() string{return os.Getenv("fee")}`,
		`import "os";func Price() error{_,err:=os.ReadFile("tax.txt");return err}`,
		`import "errors";func Price() error{return errors.New("unhandled call")}`,
	} {
		assess(bad, "unknown")
	}
	b.Effect = "read"
	assess(`import "os";func Price() error{_,err:=os.ReadFile("tax.txt");return err}`, "read")
	assess(`import "os";func Price(f string) error{_,err:=os.ReadFile(f);return err}`, "unknown")
}
