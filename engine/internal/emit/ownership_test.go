package emit

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/selection/model"
)

func TestActiveSourceKeepsConditionalNamesAndHeaders(t *testing.T) {
	const plain = "package local\n"
	for _, target := range []Target{"linux/amd64", "windows/amd64"} {
		linux := target == "linux/amd64"
		for _, tc := range []struct {
			name, data string
			want       bool
		}{
			{"main.go", plain, true},
			{"test/main_test.go", plain, true},
			{"linux.go", plain, true},
			{"main_linux_test.go", plain, linux},
			{"main_windows_amd64.go", plain, !linux},
			{"main_linux.extra.go", plain, linux},
			{"main_arm64.go", plain, false},
			{"main.go", "//go:build windows\n\n" + plain, !linux},
			{"main.go", "\ufeff// +build linux\n\n" + plain, linux},
		} {
			active, err := target.ActiveSource(tc.name, []byte(tc.data))
			if err != nil || active != tc.want {
				t.Errorf("%s %s %q: selected=%v, want %v: %v", target, tc.name, tc.data, active, tc.want, err)
			}
		}
		for name, data := range map[string]string{"testdata/x.go": plain, "_x.go": plain, "x.go": "package \x00", "bad.go": "//go:build (\n\n" + plain} {
			if _, err := target.ActiveSource(name, []byte(data)); err == nil {
				t.Errorf("%s accepted %s", target, name)
			}
		}
	}
}

func TestRenderRejectsSharedGoOwnerBeforeExport(t *testing.T) {
	for _, tc := range []struct {
		name      string
		generated bool
	}{
		{"extra.go", false}, {"extra_test.go", false}, {"extra.go", true},
	} {
		db := model.Catalog{}
		left := model.Bubble{ID: "left", Go: "shared", Files: map[string][]byte{"value.go": []byte("package shared\nfunc Value() int{return 7}\n")}}
		if tc.generated {
			left.Ports = []boundary.Port{{ID: "Value", Dir: "give", Sig: "func() int"}}
			left = model.Bubble{ID: "group", Slots: []model.Slot{{ID: "impl", Ref: db.Put(left)}}, Ports: left.Ports, Links: []model.Link{{Need: "self.Value", Give: "impl.Value"}}}
		}
		extra := db.Put(model.Bubble{ID: "right", Go: "shared", Files: map[string][]byte{tc.name: []byte("package shared\n")}})
		root := db.Put(model.Bubble{ID: "host", Files: map[string][]byte{"go.mod": []byte("module example.org/host\n")}, Slots: []model.Slot{
			{ID: "one", Ref: db.Put(left), Dir: "shared"}, {ID: "two", Ref: extra, Dir: "shared"},
		}})
		for _, target := range []Target{"linux/amd64", "windows/amd64"} {
			_, err := RenderFor(db, root, target)
			if err == nil || !strings.Contains(err.Error(), "mixed position owners one and two") || !strings.Contains(err.Error(), "shared") {
				t.Errorf("%s %s generated=%t: missing both owners and directory: %v", target, tc.name, tc.generated, err)
			}
		}
	}
}
