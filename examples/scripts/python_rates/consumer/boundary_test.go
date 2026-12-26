// Package acceptance owns the release inventory and order-level regressions.
// Nothing here is provided or editable by a south-only publication.
package acceptance

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.org/rates/counter"
	"example.org/rates/domain"
)

//go:embed approved.json
var approved []byte

func TestEntryInventory(t *testing.T) {
	var choices map[string]map[string]string
	if err := json.Unmarshal(approved, &choices); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir("../south")
	if err != nil {
		t.Fatal(err)
	}
	actual := map[string]string{}
	for _, f := range files {
		if !f.Type().IsRegular() {
			t.Fatalf("south: unreviewed path %s", f.Name())
		}
		data, err := os.ReadFile(filepath.Join("../south", f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		actual[f.Name()] = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	name := "go"
	if _, ok := actual["python.sha256"]; ok {
		name = "python"
	}
	want := choices[name]
	for _, f := range files {
		if actual[f.Name()] != want[f.Name()] {
			t.Errorf("south: unreviewed %s in %s release", f.Name(), name)
		}
	}
	for f := range want {
		if _, ok := actual[f]; !ok {
			t.Errorf("south: missing %s in %s release", f, name)
		}
	}
}

func TestSameOrder(t *testing.T) {
	// The two consumers must retain different Busy policies.
	n, left, s, right := counter.Pair(1, 300)
	if n != 17 || left != nil || s != 7 || right != domain.Busy {
		t.Fatalf("north fallback / south propagate: %d %v / %d %v", n, left, s, right)
	}
	n, left, s, right = counter.Pair(6, 12)
	if n != 7 || s != 7 || left != domain.NoRoute || right != domain.NoRoute {
		t.Fatalf("NoRoute with partial values: %d %v / %d %v", n, left, s, right)
	}
	for _, region := range []int{0, 6} {
		n, left, s, right = counter.Pair(region, 50001)
		if n != 0 || s != 0 || left == nil || right == nil ||
			!strings.Contains(left.Error(), "north/weight ") || !strings.Contains(right.Error(), "south/weight ") {
			t.Fatalf("region %d: expected both weight guards: %d %v / %d %v", region, n, left, s, right)
		}
	}
	if v, err := counter.South(0, 50000); v != 520 || err != nil {
		t.Fatalf("50 kg: %d %v", v, err)
	}
	if v, err := counter.South(10, 1); v != -5 || err == nil || !strings.Contains(err.Error(), "south/nonnegative ") {
		t.Fatalf("postcondition lost the original result: %d %v", v, err)
	}
}

func TestNoImplicitRetry(t *testing.T) {
	var events strings.Builder
	old := log.Writer()
	log.SetOutput(&events)
	defer log.SetOutput(old)
	value, err := counter.South(1, 300)
	if value != 7 || !errors.Is(err, domain.Busy) ||
		strings.Count(events.String(), "south/enter ") != 1 ||
		strings.Count(events.String(), "./keep ") != 1 {
		t.Fatalf("south: want a single attempt and propagate, got %d %v\n%s", value, err, &events)
	}
}
