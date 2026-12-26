package verify

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

func TestStableInterfaceIncludesReachableTypes(t *testing.T) {
	db := model.Catalog{}
	module := "example.org/test"
	port := boundary.Port{ID: "Quote", Dir: "give", Sig: "func(d.Invoice) int", Imports: map[string]string{"d": module + "/domain"}}
	api := model.Bubble{ID: "api", Go: "api", Ports: []boundary.Port{port}, Files: map[string][]byte{"cost.go": []byte("package api\nimport d \"example.org/test/domain\"\nfunc Quote(d.Invoice)int{return 0}")}}
	main := model.Bubble{ID: "root", Files: map[string][]byte{"go.mod": []byte("module " + module + "\n")}}
	result := func(tail string) Surface {
		t.Helper()
		domain := db.Put(model.Bubble{ID: "domain", Go: "domain", Files: map[string][]byte{"record.go": []byte("package domain\n" + tail)}})
		main.Slots = []model.Slot{{ID: "domain", Ref: domain}, {ID: "api", Ref: db.Put(api)}}
		v, err := emit.Render(db, db.Put(main))
		if err != nil {
			t.Fatal(err)
		}
		idx, err := Analyze(v)
		if err != nil {
			t.Fatal(err)
		}
		return Public(v, idx)["api"]
	}
	const initial = "type Invoice = Order\ntype Order struct{Next *Order; Rows []Line}\ntype Line struct{Name string}"
	old := result(initial)
	if old.Stamp == "" || len(old.Ports["Quote"].Types) != 2 {
		t.Fatal(old)
	}
	api.Ports[0].Sig = "func(d.Order) int"
	if result(initial+"\nfunc extra()int{return 1}").Stamp != old.Stamp {
		t.Fatal("alias or internal edit changed public meaning")
	}
	for _, changed := range []string{
		strings.Replace(initial, "Name string", "Name string; Count int", 1),
		initial + "\nfunc(o Order) Total()int{return 0}",
		initial + "\nfunc(l *Line) Rename(s string){}",
	} {
		if next := result(changed); next.Stamp == "" || next.Stamp == old.Stamp {
			t.Fatal("undetected public change", changed, next)
		}
	}
	if unresolved := result("import \"time\"\ntype Order struct{When time.Time};type Invoice=Order"); unresolved.Stamp != "" || unresolved.Ports["Quote"].Unknown == "" {
		t.Fatal("missing type facts must not produce a stamp", unresolved)
	}
}
