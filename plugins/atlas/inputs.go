package main

import (
	"encoding/json"
	"os"
	"strings"

	"example.org/be-atlas/internal/analysis"
	"example.org/be-atlas/internal/quality"
)

func readView(name string, withPage bool) (analysis.View, json.RawMessage, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return analysis.View{}, nil, err
	}
	return analysis.DecodeView(data, withPage)
}

func readResult(name, root string, allowRefusal bool) (*analysis.Receipt, error) {
	if name == "" {
		return nil, nil
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	return analysis.DecodeReceipt(data, root, allowRefusal)
}

func readExpectation(name string) (*quality.Expectation, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	return quality.DecodeExpectation(data)
}

func checkProposal(name string, g *analysis.Guide, v analysis.View, a *analysis.Receipt) error {
	data, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	return g.CheckProposal(data, v, a)
}

// Keep v1 CLI diagnostics stable. Only translate the type at the end of a
// decoder error. The field path can contain arbitrary user-supplied text.
func diagnostic(err error) string {
	if e, ok := err.(*json.UnmarshalTypeError); ok {
		typ := e.Type.String()
		if prefix, ok := strings.CutSuffix(e.Error(), typ); ok {
			return prefix + strings.NewReplacer("analysis.", "main.", "quality.", "main.").Replace(typ)
		}
	}
	return err.Error()
}
