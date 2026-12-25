package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
)

const name = "atlas"
const version = "0.7.0-dev"

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, name, diagnostic(err))
		os.Exit(2)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 1 && args[0] == "--version" {
		return json.NewEncoder(out).Encode(map[string]any{"name": name, "version": version, "view": 1})
	}
	return command(args, out)
}
