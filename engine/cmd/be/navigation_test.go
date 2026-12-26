package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/tree"
)

func shopRepo(t *testing.T) (*store.Repo, emit.View) {
	t.Helper()
	db, root := fixture.NativeMinimal()
	app := db[root]
	app.Bindings = []model.Binding{{ID: "region", Target: "north.Quote", Timing: "test", Check: "equal/1"}}
	return initShop(t, db, db.Put(app))
}

// Start each CLI scenario with its own populated checkout. Commit verifies
// those bytes and creates the independent history used by the commands.
func initShop(t *testing.T, db model.Catalog, root string) (*store.Repo, emit.View) {
	t.Helper()
	r := store.NewRepo(t.TempDir())
	r.DB = db
	v, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := tree.WriteTree(r.Dir, v); err != nil {
		t.Fatal(err)
	}
	if err := r.Commit("init", root, root, emit.View{}, v); err != nil {
		t.Fatal(err)
	}
	return r, v
}

func TestNavigateByPositionFileAndVersion(t *testing.T) {
	r, v := shopRepo(t)
	ref := v.Root.Children["north"].Ref
	raw := func(want []string, args ...string) {
		t.Helper()
		data, err := Run(r.Dir, args)
		if err != nil {
			t.Error(args, err)
			return
		}
		out, _ := json.Marshal(data)
		for _, s := range want {
			if !strings.Contains(string(out), s) {
				t.Errorf("missing %s in %s", s, out)
			}
		}
	}
	raw([]string{"BubbleEngine", "format", "platform", "sha256"}, "version")
	raw([]string{ref, "north.Rate", "rate.Charge", "hooks", "region", "directory"}, "inspect", "north")
	raw([]string{ref, "generated", "true", "north", "zz_bubble.go"}, "where", "north/zz_bubble.go")
	raw([]string{ref, "north", r.State.Published[ref]}, "releases", "shipping")
	for _, args := range [][]string{{"inspect", "north", "south"}, {"history", "extra"}, {"where", "../fee.go"}, {"releases", "unknown"}} {
		if _, err := Run(r.Dir, args); err == nil {
			t.Errorf("silently ignored arguments: %v", args)
		}
	}
	for _, args := range [][]string{
		{"test", "--at", "missing", "--at", "north"},
		{"test", "--at", "north", "--at", "rate", "--quick"},
		{"test", "--quick", "--at", "north", "--at", "north"},
	} {
		if data, err := Run(r.Dir, args); data != nil || err == nil || !strings.Contains(err.Error(), "duplicate --at") {
			t.Errorf("expected a scope error before verification for %v, got %T, %v", args, data, err)
		}
	}
}

func TestForecastLeavesPublishedStateAndEvidenceUntouched(t *testing.T) {
	r, _ := shopRepo(t)
	path := filepath.Join(r.Dir, "north", "fee.go")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(body, []byte("// ready for review\n")...), 0644); err != nil {
		t.Fatal(err)
	}
	stateFile := filepath.Join(r.Dir, ".bubble", "state.json")
	proof := filepath.Join(r.Dir, ".bubble", "evidence.json")
	before, err := os.ReadFile(stateFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"publish", "north", "--preview"}, {"unbind", ".", "region", "--preview", "--force"}} {
		data, err := Run(r.Dir, args)
		if err != nil {
			t.Error(args, err)
			continue
		}
		out, _ := json.Marshal(data)
		text := string(out)
		for _, key := range []string{"forecast", "wouldRun", "required", "changes", "shipping@", "north"} {
			if !strings.Contains(text, key) {
				t.Errorf("preview missing %s", key)
			}
		}
		if strings.Contains(text, "\"passed\"") || strings.Contains(text, "\"operation\"") {
			t.Errorf("preview claimed a result %s", text)
		}
		after, err := os.ReadFile(stateFile)
		if err != nil || string(before) != string(after) {
			t.Fatal("preview changed state", err)
		}
		if _, err := os.Stat(proof); !os.IsNotExist(err) {
			t.Fatal("preview reserved evidence", err)
		}
	}
}

func TestDerivationReservesUnselectedIdentity(t *testing.T) {
	r, v := shopRepo(t)
	provider := r.DB[v.Root.Children["rate"].Ref]
	provider.ID = "regional"
	ref := r.DB.Put(provider)
	if err := r.Commit("publish", r.State.Root, ref, v, v); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"derive", "north", "regional", "--preview"}, {"derive", "north", "regional"}} {
		if _, err := Run(r.Dir, args); err == nil || !strings.Contains(err.Error(), "identity regional already exists") {
			t.Fatal("ignored released but unselected asset", err)
		}
	}
}

func TestHelpDescribesSourcesForSingleSlotPublication(t *testing.T) {
	for _, arg := range []string{"--snapshot FILE", "--from RECIPE", "--add SLOT:FILE", "--tree", "--preview"} {
		if !strings.Contains(usage, arg) {
			t.Errorf("missing publish option %s", arg)
		}
	}
}
