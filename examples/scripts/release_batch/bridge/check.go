package gate

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"example.org/releases/domain"
)

func check(limit int, batch string) (int, error) {
	items, err := versions(limit, batch)
	if err != nil {
		return 0, err
	}
	w, root, exe, err := locate()
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, append(w.arguments(root), strconv.Itoa(limit), batch)...)
	// In particular, never inherit NODE_OPTIONS, PYTHONPATH or a search path for imports.
	cmd.Env = []string{"SYSTEMROOT=" + os.Getenv("SYSTEMROOT"), "WINDIR=" + os.Getenv("WINDIR")}
	var marks bytes.Buffer
	cmd.Stderr = &marks
	data, err := cmd.Output()
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if err != nil || unix(marks.Bytes()) != "batch/1\n" {
		return 0, errors.New("worker transport failed")
	}
	log.Print("batch/1")
	return decode(data, len(items))
}

func unix(s []byte) string { return strings.ReplaceAll(string(s), "\r\n", "\n") }

func decode(data []byte, size int) (int, error) {
	count, code, _ := strings.Cut(unix(data), " ")
	n, err := strconv.Atoi(count)
	if err == nil && n >= 0 && count == strconv.Itoa(n) {
		if code == "ok\n" && n == size {
			return n, nil
		}
		if code == "old\n" && n < size {
			return n, domain.TooOld
		}
	}
	return 0, errors.New("invalid worker reply")
}
