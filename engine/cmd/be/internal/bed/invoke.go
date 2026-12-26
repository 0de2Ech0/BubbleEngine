package bed

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"time"
)

type beDebugReply struct {
	Values  []json.RawMessage `json:"values"`
	Failure string            `json:"failure,omitempty"`
	Error   string            `json:"error,omitempty"`
}
type beDebugPlan struct {
	Site, Entry string
	Direct      bool
	Args        []json.RawMessage
	Stubs       map[string]beDebugReply
}

func beDebugCustomCodec(t reflect.Type) bool {
	for _, name := range []string{"MarshalJSON", "UnmarshalJSON", "MarshalText", "UnmarshalText"} {
		if _, ok := t.MethodByName(name); ok {
			return true
		}
		if _, ok := reflect.PointerTo(t).MethodByName(name); ok {
			return true
		}
	}
	return false
}

// Typed JSON for plain data, with no calls into application decoders.
// Reject nested interfaces and hidden fields instead of feeding partial data.
func beDebugPlain(t reflect.Type, seen map[reflect.Type]bool) bool {
	if seen[t] {
		return true
	}
	seen[t] = true
	if beDebugCustomCodec(t) {
		return false
	}
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return beDebugPlain(t.Elem(), seen)
	case reflect.Map:
		if t.Key().Kind() != reflect.String || beDebugCustomCodec(t.Key()) {
			return false
		}
		return beDebugPlain(t.Elem(), seen)
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			if f := t.Field(i); !f.IsExported() || !beDebugPlain(f.Type, seen) {
				return false
			}
		}
		return true
	case reflect.Bool, reflect.String, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr, reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

func beDebugDecode(src []json.RawMessage, dst []any) error {
	if len(src) != len(dst) {
		return fmt.Errorf("expected %d values, got %d", len(dst), len(src))
	}
	for i, p := range dst {
		t := reflect.TypeOf(p).Elem()
		if !beDebugPlain(t, map[reflect.Type]bool{}) {
			return fmt.Errorf("value %d: unsupported type %v", i, t)
		}
		if bytes.Equal(bytes.TrimSpace(src[i]), []byte("null")) && t.Kind() != reflect.Pointer && t.Kind() != reflect.Map && t.Kind() != reflect.Slice {
			return fmt.Errorf("value %d: null for %v", i, t)
		}
		dec := json.NewDecoder(bytes.NewReader(src[i]))
		dec.DisallowUnknownFields()
		if err := dec.Decode(p); err != nil {
			return fmt.Errorf("value %d: %w", i, err)
		}
	}
	return nil
}

func beDebugStub(name string, args, dst []any, known []beDebugFailure) error {
	beDebugTrace.Lock()
	spec, provided := beDebugTrace.plan.Stubs[name]
	active := beDebugTrace.running != nil
	beDebugTrace.Unlock()
	if !active {
		panic("debug stub called outside the selected invocation: " + name)
	}
	action := "zero"
	var err error
	if provided {
		action = "stub"
		// Checked before invocation. Decode afresh to isolate mutable results.
		if e := beDebugDecode(spec.Values, dst); e != nil {
			panic(e)
		}
		if spec.Error != "" {
			err = fmt.Errorf("%s", spec.Error)
		}
		if spec.Failure != "" {
			for _, k := range known {
				if k.id == spec.Failure {
					err = k.code
					break
				}
			}
			if err == nil {
				panic("unavailable public failure " + spec.Failure)
			}
		}
	}
	values := make([]any, len(dst))
	for i, p := range dst {
		values[i] = reflect.ValueOf(p).Elem().Interface()
	}
	e := beDebugEvent{Phase: "stub", Site: name, Action: action, Args: beDebugValues(args), Values: beDebugValues(values)}
	e.Error, e.Failure = beDebugError(err, known)
	beDebugRecord(e)
	return err
}

func beDebugInputs(plan beDebugPlan, t reflect.Type, stubs map[string][]any) ([]reflect.Value, error) {
	for name, spec := range plan.Stubs {
		if err := beDebugDecode(spec.Values, stubs[name]); err != nil {
			return nil, fmt.Errorf("stub %s: %w", name, err)
		}
	}
	dst := make([]any, t.NumIn())
	args := make([]reflect.Value, t.NumIn())
	for i := range dst {
		p := reflect.New(t.In(i))
		args[i], dst[i] = p.Elem(), p.Interface()
	}
	if plan.Args != nil {
		if err := beDebugDecode(plan.Args, dst); err != nil {
			return nil, fmt.Errorf("arguments: %w", err)
		}
	}
	return args, nil
}

func beDebugUnpack(out []reflect.Value) ([]any, error) {
	var problem error
	if n := len(out); n > 0 && out[n-1].Type() == reflect.TypeFor[error]() {
		problem, _ = out[n-1].Interface().(error)
		out = out[:n-1]
	}
	return beDebugInterfaces(out), problem
}

func beDebugInterfaces(src []reflect.Value) []any {
	a := make([]any, len(src))
	for i, v := range src {
		a[i] = v.Interface()
		if v.Type() == reflect.TypeFor[error]() && !v.IsNil() {
			a[i], _ = beDebugError(a[i].(error), nil)
		}
	}
	return a
}

func beDebugInvoke(plan beDebugPlan, target any, stubs map[string][]any, known []beDebugFailure) (*beDebugReport, error) {
	f := reflect.ValueOf(target)
	args, err := beDebugInputs(plan, f.Type(), stubs)
	if err != nil {
		return nil, err
	}
	input := beDebugInterfaces(args)
	r := &beDebugReport{Args: beDebugValues(input), Values: []json.RawMessage{}, Events: []beDebugEvent{}}
	beDebugTrace.Lock()
	beDebugTrace.plan, beDebugTrace.running = plan, r
	beDebugTrace.Unlock()
	start := time.Now()
	var output []any
	var problem error
	finished := false
	func() {
		defer func() {
			p := recover()
			beDebugFinish(r, start)
			if !finished {
				r.Outcome = "panic"
				r.Error = fmt.Sprint(p)
			}
		}()
		if plan.Direct {
			beDebugStart(plan.Entry, 1, input)
		}
		output, problem = beDebugUnpack(f.Call(args))
		if plan.Direct {
			beDebugResult(plan.Entry, 1, output, problem, known)
		}
		finished = true
	}()
	if finished {
		r.Values = beDebugValues(output)
		r.Error, r.Failure = beDebugError(problem, known)
		if problem == nil {
			r.Outcome = "returned"
		}
	}
	return r, nil
}
