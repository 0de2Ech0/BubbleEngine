package events

import (
	"encoding/json"
	"maps"
	"math"
	"strings"
	"testing"
)

func TestElapsedKeepsFractionalMilliseconds(t *testing.T) {
	// Go can emit 1.6680000000000001 even for a package rounded to 1668 ms.
	for input, want := range map[string]float64{
		"-0": 0, "1.001": 1001, "1.6680000000000001": 1668,
		"0.000000125": 0.000125, "0.00125": 1.25, "1.0000000001": 1000.0000001,
	} {
		var obs Timings
		obs.observe(event{Package: "p", Action: "pass", Elapsed: json.RawMessage(input)})
		got, ok := obs.PackagesMS["p"]
		if !ok || math.Signbit(got) || got != want {
			t.Errorf("Elapsed %s: got %v ms (present %v), want %v ms", input, got, ok, want)
		}
	}
}

func TestTimingsKeepConcurrentPackagesAndFailedSubtestsSeparate(t *testing.T) {
	data := []byte(`{"Package":"a","Test":"TestCost","Action":"run","Elapsed":77}
{"Package":"b","Test":"TestCost","Action":"run"}
{"Package":"a","Test":"TestCost/x","Action":"run"}
{"Package":"b","Test":"TestCost","Action":"pass","Elapsed":0.01}
{"Package":"b","Action":"pass","Elapsed":0.02}
{"Package":"a","Test":"TestCost/x","Action":"fail","Elapsed":0.03}
{"Package":"a","Test":"TestCost","Action":"fail","Elapsed":0.04}
{"Package":"a","Action":"fail","Elapsed":0.05}
{"Package":"none","Action":"skip","Elapsed":0}
`)
	v, err := Parse(data, false, true)
	obs := v.Timings
	if err == nil || len(v.Failed) != 2 || !maps.Equal(obs.PackagesMS, map[string]float64{"a": 50, "b": 20}) ||
		!maps.Equal(obs.TestsMS, map[string]float64{"b::TestCost": 10, "a::TestCost/x": 30, "a::TestCost": 40}) {
		t.Fatalf("wrong result or attribution: %v %+v", err, obs)
	}
}

func TestFailurePointsToEachRelevantPackage(t *testing.T) {
	raw := []byte(
		"{\"Package\":\"shop/stock\",\"Action\":\"output\",\"Output\":\"unrelated report\"}\n" +
			"{\"Package\":\"shop/stock\",\"Action\":\"pass\"}\n" +
			"{\"Package\":\"shop/cart\",\"Action\":\"run\",\"Test\":\"TestFee\"}\n" +
			"{\"Package\":\"shop/cart\",\"Action\":\"output\",\"Test\":\"TestFee\",\"Output\":\"wrong fee 900\"}\n" +
			"{\"Package\":\"shop/cart\",\"Action\":\"fail\",\"Test\":\"TestFee\"}\n" +
			"{\"Package\":\"shop/cart\",\"Action\":\"fail\"}\n" +
			"{\"Package\":\"shop/dep\",\"Action\":\"output\",\"Output\":\"build error\"}\n" +
			"{\"Package\":\"shop/dep\",\"Action\":\"fail\"}\n")
	got, err := Parse(raw, false, false)
	if err == nil || strings.Contains(err.Error(), "unrelated report") || len(got.Failed) != 2 {
		t.Fatalf("want only two failures: %v %v", got.Failed, err)
	}
	for _, want := range []string{"shop/cart::TestFee", "wrong fee 900", "shop/dep", "build error"} {
		if !strings.Contains(err.Error(), want) {
			t.Error(want, err)
		}
	}
}

func TestDuplicateCompletedTestCannotSupplyTwoProofs(t *testing.T) {
	stream := "{\"Package\":\"shop\",\"Action\":\"run\",\"Test\":\"TestFee\"}\n" +
		"{\"Package\":\"shop\",\"Action\":\"pass\",\"Test\":\"TestFee\"}\n"
	if _, err := Parse([]byte(stream+stream+"{\"Package\":\"shop\",\"Action\":\"pass\"}\n"), true, false); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatal(err)
	}
}

func TestCompilerOutputRetainsFileAndCauseWithoutSupplyingEvidence(t *testing.T) {
	raw := []byte(`{"ImportPath":"shop/cmd [shop/cmd.test]","Action":"build-output","Output":"# shop/cmd\n"}
{"ImportPath":"shop/cmd [shop/cmd.test]","Action":"build-output","Output":"cmd/main_test.go:16:12: undefined: writeStatement\n"}
{"ImportPath":"shop/cmd [shop/cmd.test]","Action":"build-fail"}
{"Package":"shop/cmd","Action":"fail","FailedBuild":"shop/cmd [shop/cmd.test]"}
`)
	result, err := Parse(raw, false, false)
	if err == nil || !strings.Contains(err.Error(), "cmd/main_test.go:16:12: undefined: writeStatement") ||
		len(result.Failed) != 1 || result.Failed[0] != "shop/cmd" || len(result.Passed) != 0 {
		t.Fatalf("lost compiler diagnostic or package status: %v, %v", err, result.Failed)
	}
	if _, err := Parse(raw, true, false); err == nil {
		t.Fatal("accepted a failed compilation as a proof")
	}
}

func TestOmittedFieldsNeverInheritThePreviousEvent(t *testing.T) {
	data := []byte(`{"Package":"p","Test":"TestOne","Action":"run"}
{"Package":"p","Test":"TestOne","Action":"pass","Elapsed":1}
{"Package":"p","Action":"pass"}`)
	v, err := Parse(data, true, true)
	if err != nil || !v.Finished["p"] || len(v.Timings.PackagesMS) != 0 || v.Timings.TestsMS["p::TestOne"] != 1000 {
		t.Fatal(v, err)
	}
	if _, err := Parse(append(data, []byte("\n{\"Action\":\"pass\"}")...), true, false); err == nil || !strings.Contains(err.Error(), "invalid test output") {
		t.Fatal("accepted missing package", err)
	}
}
