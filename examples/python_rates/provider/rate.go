// Package carrier uses a single local Python child per accepted quote.
// Only BE-generated ports are exported. The child receives no file path.
package carrier

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"example.org/rates/domain"
)

//go:embed tariff.py
var tariff string

//go:embed driver.py
var driver string

//go:embed python.sha256
var interpreterDigest string

func rate(region, grams int) (int, error) {
	return quote(region, grams)
}

func quote(region, grams int) (int, error) {
	if region < 0 || region > math.MaxInt32 || grams < math.MinInt32 || grams > math.MaxInt32 {
		return 0, errors.New("python input outside signed 32-bit domain")
	}
	ready := false
	if region == 2 {
		data, err := os.ReadFile("ready.txt")
		if err != nil && !os.IsNotExist(err) {
			return 7, err
		}
		ready = string(data) == "ready"
	}
	input := fmt.Sprintf("[%d,%d,%t]", region, grams, ready)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exchange(ctx, tariff+"\n"+driver, input)
}

// The installed interpreter, standard library and host are trusted. Hashing
// the executable detects a changed selection, it cannot isolate a process.
func interpreter() (string, error) {
	name := "python3"
	if runtime.GOOS == "windows" {
		name = "python.exe"
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", err
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", err
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != strings.TrimSpace(interpreterDigest) {
		return "", errors.New("interpreter digest changed")
	}
	return path, nil
}

// A named field keeps bytes.Buffer.ReadFrom from bypassing the size check
// when os/exec copies the child's output with io.Copy.
type reply struct{ buf bytes.Buffer }

func (r *reply) Write(b []byte) (int, error) {
	if len(b) > 128-r.buf.Len() {
		return 0, errors.New("python reply too large")
	}
	return r.buf.Write(b)
}

// Keep transfer failures separate from Busy. A failed exchange never causes
// a second attempt. Only the caller's generated policy may handle a tariff error.
func exchange(ctx context.Context, program, input string) (int, error) {
	path, err := interpreter()
	if err != nil {
		return 0, fmt.Errorf("python runtime: %w", err)
	}
	cmd := exec.CommandContext(ctx, path, "-I", "-S", "-B", "-c", program)
	cmd.Env = []string{}
	cmd.Stdin = strings.NewReader(input)
	cmd.WaitDelay = time.Second
	var out reply
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return 0, fmt.Errorf("python transport: %w", ctx.Err())
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			switch exit.ExitCode() {
			case 65, 66:
				return 0, fmt.Errorf("python invalid data: %w", err)
			case 70:
				return 0, fmt.Errorf("python exception: %w", err)
			case 71:
				return 0, fmt.Errorf("python unsupported runtime: %w", err)
			}
		}
		return 0, fmt.Errorf("python transport: %w", err)
	}
	return decode(out.buf.String())
}

func decode(text string) (int, error) {
	raw, tag, ok := strings.Cut(text, " ")
	n, err := strconv.ParseInt(raw, 10, 32)
	if !ok || err != nil || raw != strconv.FormatInt(n, 10) {
		return 0, errors.New("invalid python reply")
	}
	value := int(n)
	switch tag {
	case "ok\n":
		return value, nil
	case "busy\n":
		return value, domain.Busy
	case "no_route\n":
		return value, domain.NoRoute
	case "canceled\n":
		return value, context.Canceled
	case "deadline\n":
		return value, context.DeadlineExceeded
	case "permission\n":
		return value, fs.ErrPermission
	case "busy_and_canceled\n":
		return value, errors.Join(domain.Busy, context.Canceled)
	default:
		return 0, errors.New("unknown python result")
	}
}
