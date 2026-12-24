package verify

import (
	"strings"
	"testing"
)

func TestActualGoTestResults(t *testing.T) {
	for _, tc := range []struct {
		last   string
		exitOK bool
		want   string
	}{
		{"pass", true, ""}, {"skip", true, "skip"}, {"fail", false, "fail"}, {"run", true, "incomplete"},
	} {
		data := []byte(`{"Action":"run","Package":"shop/fee","Test":"TestRule"}
{"Action":"` + tc.last + `","Package":"shop/fee","Test":"TestRule"}
{"Action":"pass","Package":"shop/fee"}
`)
		report, err := TestResults(data, tc.exitOK)
		if tc.want == "" {
			if err != nil || len(report.Passed) != 1 || report.Passed[0] != "shop/fee::TestRule" {
				t.Errorf("%s: %+v %v", tc.last, report, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "shop/fee::TestRule") {
			t.Errorf("%s: want %s for TestRule, got %v", tc.last, tc.want, err)
		}
	}
}
