package main

import (
	"bytes"
	"encoding/json"
	"example.org/releases/domain"
	"log"
	"os"
	"strings"
	"testing"
)

func TestBatches(t *testing.T) {
	data, err := os.ReadFile("testdata/batches.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Limit, Count, Calls int
		Batch, Outcome      string
	}
	if err = json.Unmarshal(data, &cases); err != nil || len(cases) != 8 {
		t.Fatal(err)
	}
	old := log.Writer()
	defer log.SetOutput(old)
	for _, c := range cases {
		var notes bytes.Buffer
		log.SetOutput(&notes)
		value, problem := Count(c.Limit, c.Batch)
		s := notes.String()
		calls := strings.Count(s, "batch/1")
		failed := strings.Count(s, "contract on_failure ")
		outcome := "ok"
		switch {
		case problem == domain.TooOld:
			outcome = "old"
		case problem != nil && failed == 1:
			outcome = "input"
		case problem != nil && calls == 0:
			outcome = "before"
		case problem != nil:
			outcome = "after"
		}
		wantFailure := 0
		if c.Outcome == "old" || c.Outcome == "input" {
			wantFailure = 1
		}
		if value != c.Count || calls != c.Calls || outcome != c.Outcome || failed != wantFailure {
			t.Fatalf("batch %+v: got %d %v %s calls=%d, events %s", c, value, problem, outcome, calls, s)
		}
		t.Logf("batch/1 result %s %d %d", outcome, value, calls)
	}
}
