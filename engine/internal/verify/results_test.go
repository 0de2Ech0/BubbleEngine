package verify

import (
	"strings"
	"testing"
)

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
