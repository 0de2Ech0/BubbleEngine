package gate

import (
	"example.org/releases/domain"
	"testing"
)

func TestWorker(t *testing.T) {
	for _, bad := range []string{"true ok\n", "1.1 old\n", "0 busy\n", "0 old\n1 ok\n", "01 old\n", "-0 old\n", "2 old\n", "1 ok\n", "1 old", "1 release below minimum\n"} {
		if n, err := decode([]byte(bad), 2); err == nil || err == domain.TooOld || n != 0 {
			t.Fatal(bad, n, err)
		}
	}
	if n, err := Check(2, "1.2.0,0.1.0"); n != 1 || err != domain.TooOld {
		t.Fatal("worker failed", n, err)
	}
}
