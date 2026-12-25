package verify

import (
	"bytes"
	"encoding/json"
	"maps"
	"math"
	"strings"
	"testing"
)

func TestElapsedIsOptionalAndIndependentOfProof(t *testing.T) {
	for _, field := range []string{"", `,"Elapsed":0`, `,"Elapsed":0.025`, `,"Elapsed":null`, `,"Elapsed":-1`, `,"Elapsed":"3"`, `,"Elapsed":1e308`, `,"Elapsed":{}`} {
		data := []byte(`{"Package":"p","Test":"TestX","Action":"run"}
{"Package":"p","Test":"TestX","Action":"pass"` + field + `}
{"Package":"p","Action":"pass"` + field + `}
`)
		var obs Observations
		got, err := testResults(data, true, &obs)
		if err != nil || !bytes.Equal(got.streams["p"], data) {
			t.Fatalf("%q changed events: %v", field, err)
		}
		ms, ok := map[string]float64{`,"Elapsed":0`: 0, `,"Elapsed":0.025`: 25}[field]
		if n, found := obs.PackagesMS["p"]; found != ok || n != ms {
			t.Errorf("%q package: %+v", field, obs)
		}
		if n, found := obs.TestsMS["p::TestX"]; found != ok || n != ms {
			t.Errorf("%q test: %+v", field, obs)
		}
		raw := pack("fixed", data)
		v, valid := replay(raw, "fixed", "p", []string{"p::TestX"})
		if !valid || v.Observations != nil {
			t.Fatalf("%q replay changed verdict or supplied fresh timing", field)
		}
		got.Observations = &obs
		after, _ := json.Marshal(got)
		before, _ := json.Marshal(v)
		if !bytes.Equal(before, after) {
			t.Fatalf("review record changed for %q", field)
		}
	}
}

func TestElapsedKeepsFractionalMilliseconds(t *testing.T) {
	// Go can emit 1.6680000000000001 even for a package rounded to 1668 ms.
	for input, want := range map[string]float64{
		"-0": 0, "1.001": 1001, "1.6680000000000001": 1668,
		"0.000000125": 0.000125, "0.00125": 1.25, "1.0000000001": 1000.0000001,
	} {
		var obs Observations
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
	var obs Observations
	v, err := testResults(data, false, &obs)
	if err == nil || len(v.Failed) != 2 || !maps.Equal(obs.PackagesMS, map[string]float64{"a": 50, "b": 20}) ||
		!maps.Equal(obs.TestsMS, map[string]float64{"b::TestCost": 10, "a::TestCost/x": 30, "a::TestCost": 40}) {
		t.Fatalf("wrong result or attribution: %v %+v", err, obs)
	}
}

func TestEveryRequiredCaseNeedsAFinalEvent(t *testing.T) {
	for _, tc := range []struct {
		events string
		ok     bool
		want   string
	}{
		{"run:TestTotal,pass:TestTotal,pass:", true, ""},
		{"pass:", true, "TestTotal"},
		{"run:TestTotal,pass:TestTotal", true, "incomplete"},
		{"run:TestTotal,skip:TestTotal,pass:", true, "skip"},
		{"run:TestTotal,fail:TestTotal,fail:", false, "TestTotal"},
		{"run:TestTotal,run:TestTotal,pass:TestTotal,pass:", true, "duplicate"},
		{"run:TestTotal,pass:TestTotal,pass:,pass:", true, "after package"},
	} {
		raw := ""
		for _, ev := range strings.Split(tc.events, ",") {
			a, n, _ := strings.Cut(ev, ":")
			raw += "{\"Package\":\"four\",\"Action\":\"" + a + "\",\"Test\":\"" + n + "\"}\n"
		}
		result, err := TestResults([]byte(raw), tc.ok)
		if err == nil {
			err = confirm(result, "four", []string{"four::TestTotal"})
		}
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%v: %v", tc, err)
		}
		if tc.want == "skip" && len(result.Skipped) != 1 {
			t.Error("skip was lost")
		}
		if !tc.ok && len(result.Failed) == 0 {
			t.Error("failed case was lost")
		}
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
	got, err := TestResults(raw, false)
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
	if _, err := TestResults([]byte(stream+stream+"{\"Package\":\"shop\",\"Action\":\"pass\"}\n"), true); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatal(err)
	}
}

func TestCompilerOutputRetainsFileAndCauseWithoutSupplyingEvidence(t *testing.T) {
	raw := []byte(`{"ImportPath":"shop/cmd [shop/cmd.test]","Action":"build-output","Output":"# shop/cmd\n"}
{"ImportPath":"shop/cmd [shop/cmd.test]","Action":"build-output","Output":"cmd/main_test.go:16:12: undefined: writeStatement\n"}
{"ImportPath":"shop/cmd [shop/cmd.test]","Action":"build-fail"}
{"Package":"shop/cmd","Action":"fail","FailedBuild":"shop/cmd [shop/cmd.test]"}
`)
	result, err := TestResults(raw, false)
	if err == nil || !strings.Contains(err.Error(), "cmd/main_test.go:16:12: undefined: writeStatement") ||
		len(result.Failed) != 1 || result.Failed[0] != "shop/cmd" || len(result.Passed) != 0 {
		t.Fatalf("lost compiler diagnostic or package status: %v, %v", err, result.Failed)
	}
	if _, err := TestResults(raw, true); err == nil {
		t.Fatal("accepted a failed compilation as a proof")
	}
}
