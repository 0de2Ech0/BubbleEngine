package main

import (
	"fmt"

	"example.org/bubbleengine/internal/repository/transfer"
)

func archiveCommand(cmd string, args []string) (any, error) {
	if cmd == "archive" {
		if len(args) == 1 {
			return transfer.InspectArchive(args[0], "")
		}
		if len(args) == 3 && args[1] == "--sha256" && args[2] != "" {
			return transfer.InspectArchive(args[0], args[2])
		}
		return nil, fmt.Errorf("archive FILE [--sha256 DIGEST]")
	}
	if (len(args) == 4 || len(args) == 7 && args[4] == "--owner" && args[5] != "" && args[6] != "") && args[2] == "--sha256" && args[1] != "" {
		owner, profile := "", ""
		if len(args) == 7 {
			owner, profile = args[5], args[6]
		}
		return transfer.Restore(args[0], args[1], args[3], owner, profile)
	}
	return nil, fmt.Errorf("restore FILE NEW_DIR --sha256 DIGEST [--owner NAME NEW_PROFILE]")
}
