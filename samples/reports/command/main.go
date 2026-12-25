// The operator authorizes exactly one output directory on this invocation.
package main

import (
	"fmt"
	"os"

	"example.org/settlement/ledger"
	"example.org/settlement/reports"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: settle ABSOLUTE_DIRECTORY REPORT.txt")
		os.Exit(2)
	}
	if err := writeStatement(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func writeStatement(dir, name string) error {
	statement := fmt.Sprintf("parcels=3 total=%d cents\n", ledger.Total(17, 3))
	return reports.WriteReport(dir, name, statement)
}
