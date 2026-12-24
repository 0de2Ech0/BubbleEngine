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
	statement := fmt.Sprintf("parcels=3 total=%d cents\n", ledger.Total(17, 3))
	if err := reports.WriteReport(os.Args[1], os.Args[2], statement); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
