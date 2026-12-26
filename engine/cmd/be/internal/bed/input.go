package bed

import (
	"bytes"
	"fmt"
	"go/format"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

// Request names a give port or a handwritten function at a single site.
// Stubs are per local need or fully qualified recovery endpoint.
type Request struct {
	At, Name             string
	Function, Raw, Bench bool
	Expect               string
	Args                 string
	Stubs                map[string]string
}

// Report is produced by the disposable native test, never by verification.
type Report = beDebugReport

func (q Request) plan(shell emit.DebugShell, n int) (beDebugPlan, error) {
	plan := beDebugPlan{Site: q.At + "." + q.Name, Entry: q.Name, Direct: shell.Direct, Stubs: map[string]beDebugReply{}}
	if q.Args != "" {
		if err := model.Decode([]byte(q.Args), &plan.Args); err != nil {
			return plan, fmt.Errorf("arguments: %w", err)
		}
		if plan.Args == nil || len(plan.Args) != n {
			return plan, fmt.Errorf("expected a JSON array of %d arguments", n)
		}
	}
	for _, name := range model.Keys(q.Stubs) {
		i := slices.IndexFunc(shell.Stubs, func(s emit.Stub) bool { return s.Name == name })
		if i < 0 {
			return plan, fmt.Errorf("unknown stub %q", name)
		}
		spec, err := reply(shell.Stubs[i], q.Stubs[name])
		if err != nil {
			return plan, fmt.Errorf("stub %s: %w", name, err)
		}
		plan.Stubs[name] = spec
	}
	return plan, nil
}

func reply(stub emit.Stub, text string) (beDebugReply, error) {
	var s beDebugReply
	var dest any = &s
	if strings.HasPrefix(strings.TrimSpace(text), "[") {
		dest = &s.Values
	}
	if err := model.Decode([]byte(text), dest); err != nil {
		return s, err
	}
	if s.Values == nil || len(s.Values) != stub.Values {
		return s, fmt.Errorf("expected an array of %d result values", stub.Values)
	}
	if s.Error != "" && s.Failure != "" {
		return s, fmt.Errorf("choose either failure or error")
	}
	if (s.Error != "" || s.Failure != "") && !stub.Error {
		return s, fmt.Errorf("no final error result")
	}
	if s.Failure != "" && !slices.Contains(stub.Failures, s.Failure) {
		return s, fmt.Errorf("%s has no public failure %q", stub.Provider, s.Failure)
	}
	return s, nil
}

const prefix = "BE-Debug/1 "

// Only a validated identifier enters executable syntax. Quote the entire
// JSON scenario as one literal, including newlines and comment delimiters.
func driver(pkg string, plan beDebugPlan) ([]byte, error) {
	return format.Source(fmt.Appendf(nil, `package %s
import ("encoding/json";"fmt";"testing")

func TestBubbleDebug(t *testing.T){
 var input beDebugPlan
 if err:=json.Unmarshal([]byte(%q),&input);err!=nil{t.Fatal(err)}
 report,err:=beDebugInvoke(input,%s,beDebugDestinations(),beDebugKinds())
 if err!=nil{t.Fatal(err)}
 data,err:=json.Marshal(report)
 if err!=nil{t.Fatal(err)}
 fmt.Println("\n"+%q+string(data))
}
`, pkg, model.Encode(plan), plan.Entry, prefix))
}

// Decode one unambiguous frame. A debug process is trusted local code,
// never a source of proof, admission or authenticated events.
func Decode(out []byte) (*Report, error) {
	var report *Report
	for line := range bytes.Lines(out) {
		data, ok := bytes.CutPrefix(line, []byte(prefix))
		if !ok {
			continue
		}
		if report != nil {
			return nil, fmt.Errorf("multiple debug results")
		}
		if err := model.Decode(data, &report); err != nil {
			return nil, fmt.Errorf("debug output: %w", err)
		}
		if report == nil || report.Outcome == "" {
			return nil, fmt.Errorf("empty debug result")
		}
	}
	if report == nil {
		return nil, fmt.Errorf("missing debug result")
	}
	return report, nil
}
