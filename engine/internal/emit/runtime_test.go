package emit

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/selection/model"
)

// A composite forwards a public operation. Binders can see either end
// but they cannot authorize two nested retry loops on one call.
func TestRetryPathAndRealInputTypes(t *testing.T) {
	const domain = "example.org/rates/domain"
	db := model.Catalog{}
	api := boundary.Port{ID: "Rate", Dir: "give", Sig: "func(d.Order, d.Zone) (int, error)", Imports: map[string]string{"d": domain},
		Failures: []boundary.Failure{{ID: "busy", Code: domain + ".Busy", RepeatSafe: true, MaxAttempts: 3}}}
	leaf := api
	leaf.Impl = "price"
	retry := model.Binding{ID: "outer", Timing: "run", Target: "north.Rate", Phase: "on_failure", Check: "retry/1", With: map[string]string{"maxAttempts": "2", "when": "busy"}}
	carrier := model.Bubble{ID: "carrier", Go: "carrier", Effect: "pure", Ports: []boundary.Port{leaf}, Files: map[string][]byte{"rate.go": []byte(`package carrier
import d "example.org/rates/domain"
func price(o d.Order,z d.Zone)(int,error){return 7,d.Busy}
`)}}
	site := model.Bubble{ID: "site", Ports: []boundary.Port{api}, Links: []model.Link{{Need: "self.Rate", Give: "fare.Rate"}}}
	owner := model.Bubble{ID: "market", Bindings: []model.Binding{retry}, Files: map[string][]byte{"go.mod": []byte("module example.org/rates\n")}}
	trial := func(order, zone string) (View, error) {
		source := `package domain
type Fault int
const Busy Fault=1
func (f Fault) Error() string{return "busy"}
type Parts = ` + order + `
type Order struct{Parcels Parts}
type Zone struct{OnQuote ` + zone + `}
`
		types := db.Put(model.Bubble{ID: "domain", Go: "domain", Files: map[string][]byte{"orders.go": []byte(source)}})
		site.Slots = []model.Slot{{ID: "fare", Ref: db.Put(carrier)}}
		owner.Slots = []model.Slot{{ID: "domain", Ref: types}, {ID: "north", Ref: db.Put(site)}}
		return Render(db, db.Put(owner))
	}
	positive := func() {
		v, err := trial("struct{Grams int}", "string")
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, s := range v.Files {
			if s.Generated {
				count += strings.Count(string(s.Data), "for attempt :=")
			}
		}
		if count != 1 {
			t.Fatal("expected one local retry loop", count)
		}
	}
	positive()
	for _, tc := range [][3]string{
		{"[]int", "string", "Order.Parcels"},
		{"int", "func()", "Zone.OnQuote"},
		{"*int", "string", "Order.Parcels"},
		{"map[string]int", "string", "Order.Parcels"},
		{"absent", "string", "Order.Parcels"},
		{"struct{raw *bool}", "string", "Order.Parcels.raw"},
	} {
		if _, err := trial(tc[0], tc[1]); err == nil || !strings.Contains(err.Error(), tc[2]) {
			t.Fatalf("wanted %v: %v", tc, err)
		}
	}
	inner := retry
	inner.ID = "inner"
	inner.Target = "self.Rate"
	carrier.Bindings = []model.Binding{inner}
	_, err := trial("int", "string")
	for _, marker := range []string{"conflicting automatic retries", "north.Rate", "./outer", "north/fare.Rate", "north/fare/inner"} {
		if err == nil || !strings.Contains(err.Error(), marker) {
			t.Fatalf("missing %s: %v", marker, err)
		}
	}
	owner.Bindings = nil
	positive()
	carrier.Files["write.go"] = []byte("package carrier\nvar remembered int\n")
	if _, err := trial("int", "string"); err == nil || !strings.Contains(err.Error(), "cannot repeat") {
		t.Fatal(err)
	}
}

func TestReportOutputIsAnExactInterface(t *testing.T) {
	db := model.Catalog{}
	b := model.Bubble{ID: "reports", Go: "reports", Effect: "report",
		Files: map[string][]byte{"go.mod": []byte("module example.org/reports\n")},
		Ports: []boundary.Port{{ID: "WriteReport", Dir: "give", Impl: "report/1", Sig: "func(string, string, string) error"}},
	}
	v, err := Render(db, db.Put(b))
	if err != nil || !v.Files["zz_bubble.go"].Generated {
		t.Fatal("missing controlled writer", err)
	}
	for _, file := range []string{"extra.go", "shadow_test.go", "extra.syso"} {
		b.Files[file] = []byte("package reports")
		if _, err := Render(db, db.Put(b)); err == nil || !strings.Contains(err.Error(), "report/1") {
			t.Fatalf("%s: %v", file, err)
		}
		delete(b.Files, file)
	}
	b.Ports[0].Impl = "write"
	if _, err := Render(db, db.Put(b)); err == nil || !strings.Contains(err.Error(), "report/1") {
		t.Fatal(err)
	}
}

func TestPureErrorValueMethod(t *testing.T) {
	db := model.Catalog{}
	b := model.Bubble{ID: "domain", Go: "domain", Effect: "pure", Files: map[string][]byte{"go.mod": []byte("module example.org/domain\n")}}
	check := func(code, want string) {
		t.Helper()
		b.Files["faults.go"] = []byte("package domain\ntype Fault int\nconst Busy Fault=1\n" + code + "\n")
		v, err := Render(db, db.Put(b))
		if err != nil {
			t.Fatal(err)
		}
		if kind, why := LocalEffect(v, v.Root); kind != want {
			t.Fatalf("%s: %s (%s), want %s", code, kind, why, want)
		}
	}
	check(`func (f Fault) Error() string {if f==Busy{return "busy"};return "unknown"}`, "pure")
	check(`func (f *Fault) Change(){*f=Busy}`, "unknown")
	check(`func (f Fault) Later(fn func()){fn()}`, "unknown")
	check(`type State struct{Ptr *int};func (s State) Write(){*s.Ptr=3}`, "unknown")
	check(`var events int;func (f Fault) Error()string{events++;return "busy"}`, "unknown")
}
