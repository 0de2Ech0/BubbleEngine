package verify

import (
	"bytes"
	"encoding/json"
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
