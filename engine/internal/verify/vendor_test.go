package verify

import (
	"slices"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

func dependencyProject(t *testing.T, patch map[string]string) (emit.View, Index) {
	t.Helper()
	db := model.Catalog{}
	b := model.Bubble{ID: "app", Files: map[string][]byte{
		"go.mod":                          []byte("module example.org/app\ngo 1.27.5\nrequire example.org/d v1.0.0\n"),
		"go.sum":                          []byte("example.org/d v1.0.0 h1:original\n"),
		"vendor/modules.txt":              []byte("# example.org/d v1.0.0\n## explicit; go 1.23.0\nexample.org/d/jobs\nexample.org/d/inner\n"),
		"vendor/example.org/d/jobs/a.go":  []byte("package jobs\nimport _ \"example.org/d/inner\""),
		"vendor/example.org/d/inner/b.go": []byte("package inner\nimport _ \"os\""),
	}}
	for name, body := range patch {
		b.Files[name] = []byte(body)
	}
	for _, pkg := range []string{"plain", "live", "checks", "caller", "top"} {
		f := map[string][]byte{"x.go": []byte("package " + pkg + "\nfunc OK()bool{return true}")}
		if pkg == "live" || pkg == "checks" {
			name := "use.go"
			if pkg == "checks" {
				name = "use_test.go"
			}
			f[name] = []byte("package " + pkg + "\nimport _ \"example.org/d/jobs\"")
		}
		if pkg == "caller" || pkg == "top" {
			dest := "checks"
			if pkg == "top" {
				dest = "live"
			}
			f["use.go"] = []byte("package " + pkg + "\nimport _ \"example.org/app/" + dest + "\"")
		}
		b.Slots = append(b.Slots, model.Slot{ID: pkg, Ref: db.Put(model.Bubble{ID: pkg, Go: pkg, Files: f})})
	}
	v, err := emit.Render(db, db.Put(b))
	if err != nil {
		t.Fatal(err)
	}
	idx, err := Analyze(v)
	if err != nil {
		t.Fatal(err)
	}
	return v, idx
}

func TestFixedDependencyScope(t *testing.T) {
	v, before := dependencyProject(t, nil)
	const mod = "example.org/app/"
	_, stale := dependencyProject(t, map[string]string{"go.sum": "example.org/d v1.0.0 h1:original\nexample.org/d v0.8.0 h1:unused\n"})
	if diff := Impact(before, stale); len(diff) != 0 || stale.Build == before.Build {
		t.Fatal("stale checksum confused with selected input", diff)
	}
	for _, patch := range []map[string]string{
		{"go.mod": "module example.org/app\ngo 1.27.5\nrequire example.org/d v1.1.0\n",
			"vendor/modules.txt": "# example.org/d v1.1.0\n## explicit; go 1.23.0\nexample.org/d/jobs\nexample.org/d/inner\n"},
		{"go.sum": "example.org/d v1.0.0 h1:changed\n"},
		{"vendor/example.org/d/inner/b.go": "package inner\nimport _ \"os\"\n// extra\n"},
	} {
		_, after := dependencyProject(t, patch)
		if diff := Impact(before, after); !slices.Equal(diff, []string{mod + "checks", mod + "live", mod + "top"}) || after.Build == before.Build {
			t.Errorf("wrong impact %v", diff)
		}
		for _, id := range []string{"live", "checks", "top"} {
			if unstable(after, mod+id) == "" {
				t.Fatal("unknown dependency became reusable", id)
			}
		}
		for _, id := range []string{"plain", "caller"} {
			if unstable(after, mod+id) != "" {
				t.Fatal("unrelated package blocked", id)
			}
		}
	}
	facts := Facts(v, before)
	var got []string
	for _, f := range facts {
		if f["kind"] == "dependency" && f["path"] == "os" {
			got = append(got, f["at"]+" "+f["mode"])
		}
	}
	if !slices.Equal(got, []string{"checks test", "live production", "top production"}) {
		t.Fatal("dependency path missing or crossed test scope", got)
	}
}

func TestFixedEmbeddedInputs(t *testing.T) {
	index := func(s string) Index {
		_, i := dependencyProject(t, map[string]string{
			"vendor/example.org/d/inner/b.go":        "package inner\nimport _ \"embed\"\n//go:embed data/policy\nvar Policy string",
			"vendor/example.org/d/inner/data/policy": s,
		})
		return i
	}
	a, b := index("v1"), index("v2")
	const mod = "example.org/app/"
	if diff := Impact(a, b); !slices.Equal(diff, []string{mod + "checks", mod + "live", mod + "top"}) {
		t.Fatal(diff)
	}
	changes := inputChanges(a, b, mod+"top")
	if len(changes) != 1 || !slices.Equal(changes[0].Via, []string{mod + "top", mod + "live", "example.org/d/jobs", "example.org/d/inner"}) {
		t.Fatal(changes)
	}
}
