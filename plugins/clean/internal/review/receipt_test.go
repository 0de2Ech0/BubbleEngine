package review

import (
	"slices"
	"strings"
	"testing"
)

const event = `{
 "schema":1,"ok":true,
 "data":{"root":"app@A","mode":"all","quick":true,"scope":["east"],"environment":"host",
 "units":{"east":{"slot":"east","version":"quote@B","inputs":"test key"},"old":{"slot":"old","version":"quote@C"}},
 "ran":["east::X","east::X/sub","east::Y","east::Z"],"reused":["old::Cached"]},
 "observations":{"packagesMs":{"east":120,"old":150},"testsMs":{"east::X":100,"east::Y":0,"east::Z":null,"east::X/sub":90,"old::Cached":500,"fake":11}}
}`

func TestWallTimesNeedActualRunsAndTopLevelSuccess(t *testing.T) {
	v := mustView(t)
	decode := func(from, to string) *Cost {
		t.Helper()
		c, err := v.ReadReceipt([]byte(hashes(strings.Replace(event, from, to, 1))))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := decode("", "")
	if !c.OK || !c.Quick || c.Ran != 4 || c.Reused != 1 || len(c.Packages) != 1 || c.Ignored != 4 ||
		!slices.Equal(c.Tests, []Sample{{"east", "east::X", 100}, {"east", "east::X/sub", 90}, {"east", "east::Y", 0}}) {
		t.Fatalf("%+v", c)
	}
	r, err := Analyze(v, nil, c, options())
	if err != nil || len(hints(r, "slow-test")) != 1 || len(hints(r, "slow-package")) != 1 {
		t.Fatal(r, err)
	}
	if !strings.Contains(string(r.Markdown()), "0.000 ms") {
		t.Fatal("observed zero disappeared")
	}
	refused := decode(`"ok":true`, `"ok":false`)
	if refused.OK || len(refused.Tests)+len(refused.Packages) > 0 || refused.Ignored != 8 {
		t.Fatal(refused)
	}
	for _, data := range []string{strings.Split(event, `,"testsMs"`)[0] + "}}", strings.Split(event, ",\n \"observations\"")[0] + "}"} {
		c, err := v.ReadReceipt([]byte(hashes(data)))
		if err != nil || len(c.Tests) != 0 {
			t.Fatal(c, err)
		}
	}
}

func TestForecastIsScopedAndNotATiming(t *testing.T) {
	raw := strings.Replace(sample, `"inputs":"test key"`, `"inputs":"test key","slot":"east","reason":"untracked effects via east -> os"`, 1)
	v, err := Decode([]byte(hashes(raw)))
	if err != nil {
		t.Fatal(err)
	}
	opt := options()
	r, err := Analyze(v, nil, nil, opt)
	if err != nil || r.Cost != nil || r.Forecast.Untracked != 1 || r.Forecast.Units != 1 || r.Forecast.Blockers[0].Dependency != "os" || !strings.Contains(string(r.Markdown()), "east → os") {
		t.Fatal(r, err)
	}
	opt.At = "old"
	if r, err = Analyze(v, nil, nil, opt); err != nil || r.Forecast.Units != 0 {
		t.Fatal(r, err)
	}
	v.Forecast = nil
	if r, err = Analyze(v, nil, nil, opt); err != nil || r.Forecast != nil {
		t.Fatal(r, err)
	}
}

func TestReceiptIdentityAndMode(t *testing.T) {
	v := mustView(t)
	for from, to := range map[string]string{"app@A": "app@D", "quote@B": "quote@C", "test key": "source digest", `"ok":true`: `"success":true`, `"old::Cached"`: `"east::X"`, `"east::Z"`: `"ghost::X"`} {
		if _, err := v.ReadReceipt([]byte(hashes(strings.Replace(event, from, to, 1)))); err == nil {
			t.Errorf("accepted %s", to)
		}
	}
	for from, to := range map[string]string{"host": "other", "all": "external"} {
		altered := strings.Replace(strings.Replace(event, from, to, 1), "test key", "other", 1)
		if _, err := v.ReadReceipt([]byte(hashes(altered))); err != nil {
			t.Fatal(err)
		}
	}
}
