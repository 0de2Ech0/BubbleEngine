package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"example.org/be-atlas/internal/analysis"
	"example.org/be-atlas/internal/quality"
)

const help = `atlas VIEW [--html PAGE] [--receipt RESULT] [--json REPORT] [--pr NOTE.md] [--checkout DIR]
atlas VIEW --at SLOT|SLOT.PORT|FILE [--guide NOTE.md] [--proposal FILE] [--receipt RESULT] [--checkout DIR]
Use --at for a position-specific JSON guide. A file can have several candidate ports.
atlas VIEW --quality NOTE.md [--checkout DIR] [--max-complexity N] [--negative BINDING]
Optional Go hints (default 12). BINDING is a root coverage binding as used by be bind.
Compare the files of a detached source tree with --checkout (read only).
Use the JSON file from be view --out. Add the unmodified output of
be test or a verified change as an optional, informational receipt.
Only new files are created. The HTML works without a server.
`

func command(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		_, err := io.WriteString(out, help)
		return err
	}
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	html := f.String("html", "", "")
	actual := f.String("receipt", "", "")
	summary := f.String("json", "", "")
	pr := f.String("pr", "", "")
	src := f.String("checkout", "", "")
	at := f.String("at", "", "")
	guideFile := f.String("guide", "", "")
	proposal := f.String("proposal", "", "")
	qualityFile := f.String("quality", "", "")
	negative := f.String("negative", "", "")
	limit := f.Int("max-complexity", 12, "")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return fmt.Errorf("unexpected positional argument")
	}
	if *at == "" && (*guideFile != "" || *proposal != "") {
		return fmt.Errorf("--guide and --proposal need --at")
	}
	v, data, err := readView(args[0], *html != "")
	if err != nil {
		return err
	}
	a, err := readResult(*actual, v.Root, *at != "")
	if err != nil {
		return err
	}
	var q *quality.Survey
	var observe analysis.ObserveSource
	var wanted *quality.Expectation
	if *qualityFile != "" {
		if *limit < 1 {
			return fmt.Errorf("expected positive --max-complexity")
		}
		q = new(quality.Survey)
		observe = q.Observe
		if *negative != "" {
			wanted, err = readExpectation(*negative)
			if err != nil {
				return err
			}
		}
	} else {
		f.Visit(func(arg *flag.Flag) {
			if arg.Name == "negative" || arg.Name == "max-complexity" {
				err = fmt.Errorf("--%s needs --quality", arg.Name)
			}
		})
		if err != nil {
			return err
		}
	}
	r := analysis.Analyze(v, a)
	if *src != "" {
		r.Checkout, err = Inspect(*src, v.Files, observe)
		if err != nil {
			return err
		}
	}
	if *at != "" {
		paths := guidePaths{view: args[0], receipt: *actual, proposal: *proposal, checkout: *src, out: *guideFile}
		if err = paths.checkOutputs(*summary, *html, *pr, *qualityFile); err != nil {
			return err
		}
		r.Guide, err = analysis.Locate(v, r, *at)
		if err != nil {
			return err
		}
		if *proposal != "" {
			if err = checkProposal(*proposal, r.Guide, v, a); err != nil {
				return err
			}
		}
		if *guideFile != "" {
			if err = save(*guideFile, r.Guide.Markdown(paths.links(r.Guide))); err != nil {
				return err
			}
		}
	}
	if q != nil {
		if err := save(*qualityFile, legacyNote(q, v, r, *limit, wanted)); err != nil {
			return err
		}
	}
	if *pr != "" {
		if err := save(*pr, analysis.Note(v, r)); err != nil {
			return err
		}
	}
	if *html != "" {
		page, err := render(data, r)
		if err != nil {
			return err
		}
		if err := save(*html, page); err != nil {
			return err
		}
	}
	if *summary != "" {
		body, err := json.MarshalIndent(r, "", "  ")
		if err != nil {
			return err
		}
		if err := save(*summary, append(body, '\n')); err != nil {
			return err
		}
	}
	result := map[string]any{"version": 1, "root": v.Root, "html": *html, "report": *summary, "pr": *pr,
		"positions": len(v.Positions), "assets": len(v.Assets), "hasForecast": v.Forecast != nil, "hasReceipt": r.Actual != nil}
	if r.Refused {
		result["refused"] = true
	}
	if r.Guide != nil {
		result["guide"] = r.Guide
	}
	if q != nil {
		result["quality"] = *qualityFile
	}
	if v.Previous != nil {
		result["affected"] = len(r.Impact)
	}
	if r.Checkout != nil {
		result["checkout"] = r.Checkout
	}
	return json.NewEncoder(out).Encode(result)
}
