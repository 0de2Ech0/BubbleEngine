package bed

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"

	"example.org/bubbleengine/internal/emit"
)

type volatile int

func (volatile) String() string               { panic("String was called") }
func (volatile) Error() string                { panic("Error was called") }
func (volatile) MarshalJSON() ([]byte, error) { panic("MarshalJSON was called") }
func (*volatile) UnmarshalJSON([]byte) error  { panic("UnmarshalJSON was called") }

func TestDebugScalarReadingDoesNotDispatch(t *testing.T) {
	p := beDebugPlan{Site: "a.Run", Entry: "Run", Direct: true}
	r, err := beDebugInvoke(p, func() {
		beDebugWatch("x.go", 5, "n", volatile(42))
		beDebugWatch("x.go", 6, "ok", true)
		beDebugWatch("x.go", 7, "s", "name")
		beDebugWatch("x.go", 8, "max", uint64(math.MaxUint64))
		beDebugWatch("x.go", 8, "limit", math.Inf(1))
	}, nil, nil)
	if err != nil || r.Outcome != "returned" || r.Calls != 1 || len(r.Events) != 7 {
		t.Fatal(r, err)
	}
	for i, want := range []string{"42", "true", "\"name\"", "18446744073709551615", "\"+Inf\""} {
		if got := r.Events[i+1]; got.File != "x.go" || string(got.Value) != want || got.Phase != "watch" {
			t.Fatal(i, got)
		}
	}
}

func TestDebugInvalidArgumentsAndUnusedStubsFailBeforeCall(t *testing.T) {
	calls := 0
	run := func(x int) { calls++ }
	for _, raw := range []string{"null", "1.5", "\"one\"", "{}"} {
		p := beDebugPlan{Args: []json.RawMessage{[]byte(raw)}}
		if _, err := beDebugInvoke(p, run, nil, nil); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	plan := beDebugPlan{Stubs: map[string]beDebugReply{"Rate": {Values: []json.RawMessage{[]byte("true")}}}}
	if _, err := beDebugInvoke(plan, run, map[string][]any{"Rate": {new(int)}}, nil); err == nil || !strings.Contains(err.Error(), "Rate") {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal(calls)
	}
	if err := beDebugDecode([]json.RawMessage{[]byte("9")}, []any{new(volatile)}); err == nil {
		t.Fatal("custom decoder invoked")
	}
}

type category int

func (category) Error() string { return "busy" }

func TestDebugStubsUseDirectPublicCategories(t *testing.T) {
	known := []beDebugFailure{{"busy", category(1)}}
	p := beDebugPlan{Site: "a.Run", Entry: "Run", Direct: true, Stubs: map[string]beDebugReply{"Load": {Failure: "busy", Values: []json.RawMessage{[]byte("[4]")}}}}
	target := func() (int, error) {
		var a, b []int
		err := beDebugStub("Load", nil, []any{&a}, known)
		a[0]++
		beDebugStub("Load", nil, []any{&b}, known)
		return b[0], err
	}
	r, err := beDebugInvoke(p, target, map[string][]any{"Load": {new([]int)}}, known)
	if err != nil || r.Outcome != "implementation" || r.Failure != "busy" || string(r.Values[0]) != "4" || r.Events[1].Failure != "busy" {
		t.Fatal(r, err)
	}
	for _, x := range []error{category(2), errors.New("busy"), errors.Join(category(1), errors.New("cancelled"))} {
		if _, id := beDebugError(x, known); id != "" {
			t.Errorf("misclassified %v as %s", x, id)
		}
	}
}

func TestDebugTraceBoundsDoNotChangeCountsOrPanics(t *testing.T) {
	p := beDebugPlan{Site: "x.F", Entry: "F"}
	r, err := beDebugInvoke(p, func() {
		var g sync.WaitGroup
		for range 4 {
			g.Go(func() {
				for range 300 {
					beDebugStart("F", 1, nil)
				}
			})
		}
		g.Wait()
		panic("stop")
	}, nil, nil)
	if err != nil || !r.Truncated || r.Calls != 1200 || len(r.Events) != 1024 || r.Outcome != "panic" || r.Error != "stop" {
		t.Fatal(r, err)
	}
}

func TestDebugCallRecordsInputBeforeMutableArgumentsChange(t *testing.T) {
	p := beDebugPlan{Site: "x.F", Entry: "F", Direct: true, Args: []json.RawMessage{[]byte("[2]")}}
	r, err := beDebugInvoke(p, func(xs []int) []int { xs[0]++; return xs }, nil, nil)
	if err != nil || r.Calls != 1 || len(r.Events) != 2 || r.Events[0].Attempt != 1 || string(r.Events[0].Args[0]) != "[2]" || string(r.Events[1].Values[0]) != "[3]" {
		t.Fatal(r, err)
	}
}

func TestDebugReplyShapeAndFrame(t *testing.T) {
	port := emit.Stub{Name: "Rate", Values: 1, Error: true, Failures: []string{"busy"}}
	for _, arg := range []string{`{"failure":"busy","values":[7]}`, `[7]`} {
		if _, err := reply(port, arg); err != nil {
			t.Fatal(err)
		}
	}
	for _, arg := range []string{`{"failure":"missing","values":[7]}`, `[1,2]`, `{"values":[7],"error":"stop","failure":"busy"}`, `null`, `{"values":[7],"Values":[4]}`, `{"values":[1],"extra":1}`} {
		if _, err := reply(port, arg); err == nil {
			t.Errorf("accepted %s", arg)
		}
	}
	frame := prefix + `{"outcome":"returned","calls":1,"values":[7]}` + "\n"
	r, err := Decode([]byte("log\n" + frame + "end\n"))
	if err != nil || r.Calls != 1 {
		t.Fatal(r, err)
	}
	for _, out := range []string{"", frame + frame, prefix + "null", prefix + "{", prefix + "{}"} {
		if _, err := Decode([]byte(out)); err == nil {
			t.Errorf("accepted %q", out)
		}
	}
}
