package xmath

import (
	"testing"
	"time"
)

func TestFloorDiv(t *testing.T) {
	for _, c := range []struct{ a, b, want int64 }{
		{7, 2, 3}, {-7, 2, -4}, {7, -2, -4}, {-7, -2, 3}, {-6, 2, -3}, {0, 3, 0},
	} {
		if got := FloorDiv(c.a, c.b); got != c.want {
			t.Errorf("FloorDiv(%d, %d) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	if got := FloorDiv(int32(-1), 4); got != -1 {
		t.Errorf("FloorDiv(int32(-1), 4) = %d, want -1", got)
	}
}

func TestMaxMinTime(t *testing.T) {
	a, b := time.Unix(1, 0), time.Unix(2, 0)
	if MaxTime(a, b) != b || MaxTime(b, a) != b || MinTime(a, b) != a || MinTime(b, a) != a {
		t.Fatal("MaxTime・MinTime が遅い方・早い方を返さない")
	}
}
