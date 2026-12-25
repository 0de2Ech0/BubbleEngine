// The probe is overlaid on an already exported package. Each invocation
// has its own Go coverage counters and exactly one public call.
package carrier_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"example.org/rates/domain"
	south "example.org/rates/south"
)

func TestOneCall(t *testing.T) {
	var sample struct {
		Region, Grams, Cents int
		Code, Rule           string
	}
	if err := json.Unmarshal([]byte(os.Getenv("SAMPLE")), &sample); err != nil {
		t.Fatal(err)
	}
	value, err := south.Rate(sample.Region, sample.Grams)
	code := "ok"
	switch {
	case err == domain.NoRoute:
		code = "no_route"
	case err != nil && strings.Contains(err.Error(), "south/"+sample.Rule+" minimum/1"):
		code = "weight"
	case err != nil:
		t.Fatalf("unexpected error %T: %v", err, err)
	}
	if value != sample.Cents || code != sample.Code {
		t.Fatalf("sample %+v got %d %s", sample, value, code)
	}
	t.Logf("observed %d %s", value, code)
}
