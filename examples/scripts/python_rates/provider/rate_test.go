package carrier

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"example.org/rates/domain"
)

func TestInterpreter(t *testing.T) {
	if v, err := Rate(0, 350); v != 23 || err != nil {
		t.Fatalf("south.Rate expected 23, got %d, %v", v, err)
	}
	if v, err := Rate(6, 12); v != 7 || err != domain.NoRoute {
		t.Fatalf("south.Rate lost partial value or NoRoute: %d, %v", v, err)
	}
	if v, err := Rate(math.MaxInt32+1, 12); v != 0 || err == nil || !strings.Contains(err.Error(), "32-bit") {
		t.Fatalf("region out of range: %d, %v", v, err)
	}
}

func TestInvalidReplies(t *testing.T) {
	for _, line := range []string{"", "true ok\n", "1.0 ok\n", "-0 ok\n", "0 unexpected\n",
		"0 ok\n1 busy\n", "-2147483649 ok\n", "2147483648 ok\n", "1 ok"} {
		if v, err := decode(line); v != 0 || err == nil || errors.Is(err, domain.Busy) {
			t.Fatalf("invalid reply %q produced %d %v", line, v, err)
		}
	}
}

func TestChildFailures(t *testing.T) {
	const order = "[0,350,false]"
	const start = "def _charge(*args): "
	for _, row := range []struct{ program, input, cause string }{
		{tariff + "\n" + driver, "[true,350,false]", "invalid data"},
		{tariff + "\n" + driver, "[0,2147483648,false]", "invalid data"},
		{start + "return True, 'ok'\n" + driver, order, "invalid data"},
		{start + "return 2147483648, 'ok'\n" + driver, order, "invalid data"},
		{start + "raise ValueError()\n" + driver, order, "exception"},
		{"raise SystemExit(19)", order, "transport"},
		{"print('1 ok' * 80)", order, "transport"},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		value, err := exchange(ctx, row.program, row.input)
		cancel()
		if value != 0 || err == nil || !strings.Contains(err.Error(), row.cause) || errors.Is(err, domain.Busy) {
			t.Fatalf("expected %s, got %d, %v", row.cause, value, err)
		}
	}
}

func TestChildDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	value, err := exchange(ctx, "import time\ntime.sleep(10)", "[]")
	if value != 0 || !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, domain.Busy) {
		t.Fatalf("want deadline error, got %d %v", value, err)
	}
}
