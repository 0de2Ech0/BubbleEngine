package bed

import (
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"testing"
)

func TestDebugWithFixedDependencies(t *testing.T) {
	db := model.Catalog{}
	b := model.Bubble{ID: "lib", Go: "lib", Files: map[string][]byte{
		"go.mod":                          []byte("module example.org/lib\ngo 1.27.5\nrequire example.org/d v1.0.0\n"),
		"go.sum":                          []byte("example.org/d v1.0.0 h1:sample\n"),
		"vendor/modules.txt":              []byte("# example.org/d v1.0.0\n## explicit; go 1.23.0\nexample.org/d/money\n"),
		"vendor/example.org/d/money/x.go": []byte("package rates\nfunc Fee() int{return 7}"),
		"lib.go":                          []byte("package lib\nimport \"example.org/d/money\"\nfunc quote()int{return rates.Fee()}\nfunc echo()int{return 1}"),
	}}
	v, err := emit.Render(db, db.Put(b))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"echo", "quote"} {
		j, err := Build(v, Request{Function: true, At: ".", Name: name}, nil)
		if err != nil {
			t.Fatal(name, err)
		}
		for key, value := range b.Files {
			if key == "lib.go" {
				continue
			}
			if string(j.Files[key].Data) != string(value) {
				t.Fatal(name, key)
			}
		}
		if !j.Files["zz_bed_test.go"].Generated {
			t.Fatal("debug driver missing")
		}
	}
}
