package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
)

const help = `guard VIEW --group NAME --template [OWNER:]ID [--out FILE]
guard VIEW --group NAME --port PORT --check REF --input N --want N
guard VIEW --mode remove --group NAME --port PORT --state FILE [--out FILE]

Use a current be view JSON file. For a candidate supply --from PLAN too.
Filter by --owner . --under SLOT --effect pure|read|unknown|undeclared.
Override --input, --want, --check or --probe to pin an observed regression.
--separate retains an independent responsibility even for an equivalent test.
--upgrade requires exact prior values from --state. Every new proposal
produces FILE.group.json. Retain it only after the corresponding BE change.
Only BE previews, verifies and applies changes. No arguments write in place.
`

func command(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		_, err := io.WriteString(out, help)
		return err
	}
	var o options
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.StringVar(&o.owner, "owner", ".", "")
	f.StringVar(&o.under, "under", "", "")
	f.StringVar(&o.port, "port", "", "")
	f.StringVar(&o.effect, "effect", "", "")
	f.StringVar(&o.group, "group", "", "")
	f.StringVar(&o.mode, "mode", "ensure", "")
	f.StringVar(&o.template, "template", "", "")
	f.StringVar(&o.check, "check", "", "")
	f.StringVar(&o.probe, "probe", "", "")
	f.StringVar(&o.input, "input", "", "")
	f.StringVar(&o.want, "want", "", "")
	f.StringVar(&o.from, "from", "", "")
	f.StringVar(&o.state, "state", "", "")
	f.StringVar(&o.output, "out", "", "")
	f.BoolVar(&o.upgrade, "upgrade", false, "")
	f.BoolVar(&o.separate, "separate", false, "")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return fmt.Errorf("unexpected positional argument")
	}
	v, p, err := openView(args[0], o.from)
	if err != nil {
		return err
	}
	report, plan, state, err := suggest(v, p, o)
	if err != nil {
		return err
	}
	if !report.Blocked && report.Changes > 0 && o.output != "" {
		report.Proposal = o.output
		report.State = o.output + ".group.json"
		if _, err := os.Lstat(o.output); !os.IsNotExist(err) {
			return fmt.Errorf("choose a new proposal file")
		}
		if err = writeNew(report.State, state); err != nil {
			return err
		}
		if err = writeNew(report.Proposal, plan); err != nil {
			return err
		}
	}
	return json.NewEncoder(out).Encode(report)
}
