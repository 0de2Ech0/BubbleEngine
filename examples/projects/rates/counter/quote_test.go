package counter

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"strings"
	"sync"
	"testing"

	"example.org/rates/domain"
)

type record struct {
	bytes.Buffer
	open bool
}

func (r *record) Write(p []byte) (int, error) {
	if r.open && bytes.Contains(p, []byte("/north_observe ")) {
		// A real, read-only service input becomes available between calls.
		r.open = false
		if err := os.WriteFile("ready.txt", []byte("ready"), 0600); err != nil {
			panic(err)
		}
	}
	return r.Buffer.Write(p)
}

func observe(t *testing.T) *record {
	t.Helper()
	r := new(record)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	old, flags := log.Writer(), log.Flags()
	log.SetOutput(r)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(old)
		log.SetFlags(flags)
		if err := os.Chdir(wd); err != nil {
			t.Fatal(err)
		}
	})
	return r
}

func events(t *testing.T, r *record, want string) {
	t.Helper()
	var got []string
	for _, line := range strings.Split(strings.TrimSpace(r.String()), "\n") {
		part := strings.Fields(line)
		if len(part) < 4 {
			t.Fatal("missing event", line)
		}
		_, id, ok := strings.Cut(part[2], "/")
		if !ok {
			t.Fatal("missing holder", line)
		}
		got = append(got, part[0]+"."+id)
	}
	if strings.Join(got, " ") != want {
		t.Fatalf("order %v, want %s\n%s", got, want, r)
	}
	r.Reset()
}

func TestRates(t *testing.T) {
	trace := observe(t)
	const before = "1.north_before 1.enter"
	const after = " 1.result 1.north_after"
	const retry = before + " 1.observe 1.north_observe 1.again 2.north_before 2.enter"
	const cache = retry + " 2.observe 2.north_observe 2.cached"
	const done = " 2.result 2.north_after"
	if v, e := North(0, 0); v != 0 || e == nil || !strings.Contains(e.Error(), "/weight ") {
		t.Fatal("before", v, e)
	}
	events(t, trace, before)
	if v, e := North(0, 300); v != 23 || e != nil {
		t.Fatal("success", v, e)
	}
	events(t, trace, before+after)
	trace.open = true
	if v, e := North(2, 300); v != 22 || e != nil || trace.open {
		t.Fatal("retry success", v, e)
	}
	events(t, trace, retry+done)
	if v, e := North(1, 300); v != 17 || e != nil {
		t.Fatal("expired", v, e)
	}
	events(t, trace, cache+" 2.flat"+done)
	if v, e := North(3, 300); (v != 23 && v != 24) || e != nil {
		t.Fatal("cached", v, e)
	}
	events(t, trace, cache+done)
	if v, e := North(4, 300); v != -4 || e == nil || !strings.Contains(e.Error(), "/nonnegative ") {
		t.Fatal("negative recovery", v, e)
	}
	events(t, trace, cache+" 2.result")
	if v, e := North(5, 300); v != 7 || !errors.Is(e, domain.Busy) || !errors.Is(e, domain.NoRoute) {
		t.Fatal("both failures", v, e)
	}
	events(t, trace, cache)
	if v, e := South(1, 300); v != 7 || e != domain.Busy {
		t.Fatal("south", v, e)
	}
	events(t, trace, "1.south_before 1.enter 1.observe 1.south_observe 1.keep")
	if v, e := North(10, 300); v != -5 || e == nil || !strings.Contains(e.Error(), "/nonnegative ") {
		t.Fatal("negative business result", v, e)
	}
	events(t, trace, before+" 1.result")
	for _, tc := range []struct {
		region int
		reason error
	}{{6, domain.NoRoute}, {7, context.Canceled}, {8, context.DeadlineExceeded}, {9, fs.ErrPermission}, {11, context.Canceled}} {
		v, e := North(tc.region, 300)
		if v != 7 || !errors.Is(e, tc.reason) {
			t.Fatal("terminal", tc, v, e)
		}
		events(t, trace, before+" 1.observe 1.north_observe")
	}
}

func TestIndependentOrders(t *testing.T) {
	trace := observe(t)
	const orders = 24
	var g sync.WaitGroup
	for i := 0; i < orders; i++ {
		g.Add(1)
		go func() {
			defer g.Done()
			if v, e := North(1, 300); v != 17 || e != nil {
				t.Error("order", v, e)
			}
		}()
	}
	g.Wait()
	for id, count := range map[string]int{"enter": 2 * orders, "again": orders, "cached": orders, "flat": orders, "north_after": orders} {
		if n := strings.Count(trace.String(), "/"+id+" "); n != count {
			t.Errorf("%s count %d want %d", id, n, count)
		}
	}
}
