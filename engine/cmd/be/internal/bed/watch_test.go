package bed

import (
	"bytes"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/selection/model"
)

func TestDebugKeepsPhysicalLinesAndOriginalBytes(t *testing.T) {
	src := strings.ReplaceAll("package m\nconst Example = \"//bed:watch literal\"\nfunc f(重量 int){\nswitch 重量 {\ncase 1:\n // bed:watch 重量\n}\n //bed:watch\t重量, 原值\n}\n", "\n", "\r\n")
	b := model.Bubble{ID: "m", Files: map[string][]byte{"x.go": []byte(src), "resource": []byte("//bed:watch x")}}
	out, marks, err := Strip(b)
	if err != nil || len(marks) != 2 || marks[0].Line != 6 || marks[1].Line != 8 || len(marks[1].Names) != 2 {
		t.Fatal(marks, err)
	}
	clean := out.Files["x.go"]
	want := strings.ReplaceAll(strings.ReplaceAll(src, " // bed:watch 重量", ""), " //bed:watch\t重量, 原值", "")
	if string(b.Files["x.go"]) != src || string(clean) != want || !bytes.Equal(out.Files["resource"], b.Files["resource"]) {
		t.Fatal(string(clean))
	}
	traced := project(clean, marks, true)
	if bytes.Count(traced, []byte("\r\n")) != 9 || bytes.Count(traced, []byte("beDebugWatch(")) != 3 || string(out.Files["x.go"]) != want {
		t.Fatal(string(traced))
	}
}

func TestDebugRejectsExpressionsAndNonStatementPositions(t *testing.T) {
	bad := []string{"x++", "x = 1", "f()", "<-ch", "obj.x", "x[0]", "x,x", "x,", "1", "_", "true", "x;call()"}
	for _, s := range bad {
		if _, err := variables("watch " + s); err == nil {
			t.Errorf("BED accepted %q", s)
		}
	}
	for _, s := range []string{
		"//bed:log x\n", "x++ //bed:watch x\n", "goto Label\nLabel:\n//bed:watch x\nreturn\n",
		"switch x {\n//bed:watch x\n}", "f(\n//bed:watch x\nx)", "_ = x +\n//bed:watch x\nx",
	} {
		if _, err := markers("x.go", []byte("package m\nfunc f(x int){\n"+s+"\n}\n")); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
	if _, err := markers("x_test.go", []byte("package m\nfunc f(x int){\n//bed:watch x\n}")); err == nil {
		t.Fatal("test marker escaped")
	}
}

func TestDebugOnlyStripsSelectedOccurrence(t *testing.T) {
	db := model.Catalog{}
	old := db.Put(model.Bubble{ID: "leaf", Files: map[string][]byte{"a.go": []byte("package m\nfunc f(x int){\n\n}\n")}})
	edited := db.Put(model.Bubble{ID: "leaf", Files: map[string][]byte{"a.go": []byte("package m\nfunc f(x int){\n //bed:watch x\n}\n")}})
	orig := model.Bubble{ID: "root", Slots: []model.Slot{{ID: "x", Ref: old}, {ID: "y", Ref: old}}}
	draft := model.Bubble{ID: "root", Slots: []model.Slot{{ID: "x", Ref: edited}, {ID: "y", Ref: old}}}
	clean, err := StripTree(db, draft, orig)
	if err != nil || model.Reference(clean) != model.Reference(orig) || draft.Slots[0].Ref != edited || model.Reference(db[edited]) != edited {
		t.Fatal(clean, draft, err)
	}
}
