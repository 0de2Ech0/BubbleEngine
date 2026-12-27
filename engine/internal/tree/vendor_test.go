package tree

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

func TestIntakeKeepsVendorAsRootInputs(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":                             "module example.org/report\n\ngo 1.27.5\nrequire example.org/tags v1.0.0\n",
		"vendor/modules.txt":                 "# example.org/tags v1.0.0\n## explicit; go 1.23.0\nexample.org/tags/check\n",
		"vendor/example.org/tags/check/a.go": "package check\nfunc OK()bool{return true}\n",
		"vendor/example.org/tags/LICENSE":    "terms\n",
		"main.go":                            "package main\nimport \"example.org/tags/check\"\nfunc main(){_=check.OK()}\n",
	}
	for name, src := range files {
		editFile(t, dir, name, []byte(src))
	}
	for _, pack := range []bool{false, true} {
		db := model.Catalog{}
		plan, err := PreviewImport(dir, "report", db, pack)
		if err != nil {
			t.Fatal(err)
		}
		v, err := emit.Render(db, plan.Root)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Packages) != 1 || len(plan.Generated) != 1 {
			t.Fatalf("a dependency became a project position: %+v", plan.Packages)
		}
		for k, f := range v.Files {
			if strings.HasPrefix(k, "vendor/") && (f.Generated || f.Owner != "." || string(f.Data) != files[k]) {
				t.Fatalf("unexpected vendor output %s (%s)", k, f.Owner)
			}
		}
		if err = WriteTree(t.TempDir(), v); err != nil {
			t.Fatal(err)
		}
	}
}
