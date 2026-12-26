// Command clean reviews a BE view and optional detached evidence.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"example.org/be-clean/internal/quality"
	"example.org/be-clean/internal/review"
)

const usage = `clean VIEW [--at SLOT] [--checkout DIR] [--receipt TEST.json] [--negative BINDING]
           [--json NEW.json] [--md NEW.md] [--max-complexity 12] [--max-lines 80]
           [--fan 8] [--slow-ms 100]
VIEW comes from be view --out. Supply an unmodified be test receipt.
JSON goes to stdout if no output is named. Use --md - for a Markdown note.
Findings are advisory. Exit 2 means invalid input or an I/O error.
`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "clean:", err)
		os.Exit(2)
	}
}

type options struct {
	view, checkout, receipt, negative, report, note string
	review.Options
}

func parse(args []string) (options, error) {
	o := options{view: args[0], Options: review.Options{At: ".", Complexity: 12, Lines: 80, Fan: 8, SlowMS: 100}}
	paths := map[string]*string{"--at": &o.At, "--checkout": &o.checkout, "--receipt": &o.receipt, "--negative": &o.negative, "--json": &o.report, "--md": &o.note}
	numbers := map[string]*int{"--max-complexity": &o.Complexity, "--max-lines": &o.Lines, "--fan": &o.Fan, "--slow-ms": &o.SlowMS}
	seen := map[string]bool{}
	for i := 1; i < len(args); i += 2 {
		k := args[i]
		if seen[k] || i+1 == len(args) || args[i+1] == "" || strings.HasPrefix(args[i+1], "--") {
			return o, fmt.Errorf("expected one value for %q", k)
		}
		seen[k] = true
		v := args[i+1]
		if dst := paths[k]; dst != nil {
			*dst = v
			continue
		}
		if dst := numbers[k]; dst != nil {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return o, fmt.Errorf("%s needs a positive integer", k)
			}
			*dst = n
			continue
		}
		return o, fmt.Errorf("unknown option %q", k)
	}
	if err := o.outputs(); err != nil {
		return o, err
	}
	return o, nil
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 || len(args) == 1 && (args[0] == "--help" || args[0] == "help") {
		_, err := io.WriteString(out, usage)
		return err
	}
	if len(args) == 1 && args[0] == "--version" {
		return json.NewEncoder(out).Encode(map[string]any{"name": "clean", "version": "0.7.0-dev", "view": 1, "report": 1})
	}
	o, err := parse(args)
	if err != nil {
		return err
	}
	report, err := o.analyze()
	if err != nil {
		return err
	}
	var body, note []byte
	if o.report != "" {
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		body = append(data, '\n')
	}
	if o.note != "" {
		note = report.Markdown()
	}
	return writeReports(out, o.checkout, output{o.report, body}, output{o.note, note})
}

func (o options) analyze() (review.Report, error) {
	raw, err := input(o.view)
	if err != nil {
		return review.Report{}, err
	}
	v, err := review.Decode(raw)
	if err != nil {
		return review.Report{}, err
	}
	var cost *review.Cost
	if o.receipt != "" {
		data, err := input(o.receipt)
		if err != nil {
			return review.Report{}, err
		}
		cost, err = v.ReadReceipt(data)
		if err != nil {
			return review.Report{}, err
		}
	}
	if err := o.negativeRule(); err != nil {
		return review.Report{}, err
	}
	var c *review.Checkout
	if o.checkout != "" {
		c, err = Inspect(o.checkout, v.Files)
		if err != nil {
			return review.Report{}, err
		}
	}
	return review.Analyze(v, c, cost, o.Options)
}

func (o *options) negativeRule() error {
	if o.negative != "" {
		data, err := input(o.negative)
		if err != nil {
			return err
		}
		e, err := quality.DecodeExpectation(data)
		if err != nil {
			return err
		}
		w := e.With
		o.Negative = &review.Expectation{Rule: e.ID, Check: e.Check, Offer: w["offer"], Input: w["case"], Want: w["want"], Probe: w["probe"], Verifier: w["check"], Matches: e.Matches, BoundBy: e.BoundBy}
	}
	return nil
}

func (o *options) outputs() error {
	if o.report == "" && o.note == "" {
		o.report = "-"
	}
	if o.report == "-" && o.note == "-" {
		return fmt.Errorf("choose one stdout format")
	}
	return nil
}
