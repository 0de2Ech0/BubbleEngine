package bed

// This file and invoke.go also compile in the isolated Go package. They use
// only the standard library. No engine types, callbacks or receipt paths
// cross into the native process.
import (
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"time"
)

type beDebugFailure struct {
	id   string
	code error
}

type beDebugEvent struct {
	Phase    string            `json:"phase"`
	Site     string            `json:"site,omitempty"`
	Owner    string            `json:"owner,omitempty"`
	Rule     string            `json:"rule,omitempty"`
	Check    string            `json:"check,omitempty"`
	Attempt  int               `json:"attempt,omitempty"`
	Action   string            `json:"action"`
	Observed *int              `json:"observed,omitempty"`
	Want     *int              `json:"want,omitempty"`
	Args     []json.RawMessage `json:"args,omitempty"`
	Values   []json.RawMessage `json:"values,omitempty"`
	Error    string            `json:"error,omitempty"`
	Failure  string            `json:"failure,omitempty"`
	File     string            `json:"file,omitempty"`
	Line     int               `json:"line,omitempty"`
	Variable string            `json:"variable,omitempty"`
	Value    json.RawMessage   `json:"value,omitempty"`
}

type beDebugReport struct {
	Outcome   string            `json:"outcome"`
	Calls     int               `json:"calls"`
	Args      []json.RawMessage `json:"args"`
	Values    []json.RawMessage `json:"values"`
	Error     string            `json:"error,omitempty"`
	Failure   string            `json:"failure,omitempty"`
	ElapsedNS int64             `json:"elapsedNs"`
	Events    []beDebugEvent    `json:"events"`
	Truncated bool              `json:"truncated,omitempty"`
}

var beDebugTrace struct {
	sync.Mutex
	plan    beDebugPlan
	running *beDebugReport
}

func beDebugRecord(e beDebugEvent) {
	beDebugTrace.Lock()
	defer beDebugTrace.Unlock()
	r := beDebugTrace.running
	if r == nil {
		return
	}
	if e.Phase == "implementation" && e.Action == "call" && e.Site == beDebugTrace.plan.Entry {
		r.Calls++
		r.Outcome = "implementation"
	}
	if e.Site == beDebugTrace.plan.Site && (e.Action == "reject" || e.Action == "recovery-failed") {
		r.Outcome = e.Phase
	}
	if len(r.Events) < 1024 {
		r.Events = append(r.Events, e)
	} else {
		r.Truncated = true
	}
}

func beDebugRule(site, owner, id, check, phase string, attempt int, action string) {
	beDebugRecord(beDebugEvent{Site: site, Owner: owner, Rule: id, Check: check, Phase: phase, Attempt: attempt, Action: action})
}

func beDebugRejected(site, owner, id, check, phase string, attempt, observed, want int, rejected bool) bool {
	action := "pass"
	if rejected {
		action = "reject"
	}
	beDebugRecord(beDebugEvent{Site: site, Owner: owner, Rule: id, Check: check, Phase: phase, Attempt: attempt, Action: action, Observed: &observed, Want: &want})
	return rejected
}

func beDebugStart(entry string, attempt int, args []any) {
	beDebugRecord(beDebugEvent{Site: entry, Phase: "implementation", Action: "call", Attempt: attempt, Args: beDebugValues(args)})
}

func beDebugResult(name string, attempt int, values []any, err error, known []beDebugFailure) {
	e := beDebugEvent{Site: name, Phase: "implementation", Action: "return", Attempt: attempt, Values: beDebugValues(values)}
	e.Error, e.Failure = beDebugError(err, known)
	beDebugRecord(e)
}

func beDebugError(err error, known []beDebugFailure) (message, id string) {
	if err == nil {
		return "", ""
	}
	if reflect.ValueOf(err).Comparable() {
		for _, k := range known {
			if err == k.code {
				id = k.id
				break
			}
		}
	}
	defer func() {
		if recover() != nil {
			message = "<error message unavailable>"
		}
	}()
	return err.Error(), id
}

// Do not dispatch to JSON or text methods on user values when collecting
// arguments or results. Unsupported values stay explicit in the trace.
func beDebugValues(values []any) []json.RawMessage {
	out := make([]json.RawMessage, len(values))
	for i, v := range values {
		if v == nil || beDebugPlain(reflect.TypeOf(v), map[reflect.Type]bool{}) {
			if data, err := json.Marshal(v); err == nil {
				out[i] = data
				continue
			}
		}
		out[i], _ = json.Marshal(fmt.Sprintf("<unavailable: %T>", v))
	}
	return out
}

type beDebugScalar interface {
	~bool | ~string | ~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr | ~float32 | ~float64
}

// Even a named scalar can implement String, MarshalJSON or Error. Read the
// underlying value directly. In particular, never call a formatting method.
func beDebugWatch[T beDebugScalar](file string, line int, name string, x T) {
	v := reflect.ValueOf(x)
	var scalar any
	switch v.Kind() {
	case reflect.Bool:
		scalar = v.Bool()
	case reflect.String:
		scalar = v.String()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		scalar = v.Int()
	case reflect.Float32, reflect.Float64:
		scalar = v.Float()
	default:
		scalar = v.Uint()
	}
	data, err := json.Marshal(scalar)
	if err != nil {
		data, _ = json.Marshal(fmt.Sprint(scalar))
	}
	beDebugRecord(beDebugEvent{Phase: "watch", Action: "read", File: file, Line: line, Variable: name, Value: data})
}

func beDebugFinish(r *beDebugReport, start time.Time) {
	beDebugTrace.Lock()
	defer beDebugTrace.Unlock()
	r.ElapsedNS = time.Since(start).Nanoseconds()
	beDebugTrace.running = nil
}
