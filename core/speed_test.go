package core

import (
	"testing"
	"time"
)

func TestSpeedMeter(t *testing.T) {
	var m speedMeter
	start := time.Unix(0, 0)
	if speed, emit := m.sample(start, 100); !emit || speed != 0 {
		t.Fatal("first chunk must establish a baseline")
	}
	if _, emit := m.sample(start.Add(50*time.Millisecond), 200); emit {
		t.Fatal("expected throttling")
	}
	if speed, emit := m.sample(start.Add(time.Second), 1100); !emit || speed != 1000 {
		t.Fatal("wrong speed including throttled chunks", speed)
	}
	if speed, _ := m.sample(start.Add(2*time.Second), 3100); !(speed > 1000 && speed < 2000) {
		t.Fatal("rate was not smoothed", speed)
	}
	m.sample(start.Add(2050*time.Millisecond), 3500)
	if speed, emit := m.sample(start.Add(2100*time.Millisecond), 3200); !emit || speed != 0 {
		t.Fatal("rollback missed between UI samples", speed)
	}
	if speed, _ := m.sample(start.Add(3100*time.Millisecond), 3700); speed != 500 {
		t.Fatal("pre-retry speed leaked", speed)
	}
}

func TestRemainingSeconds(t *testing.T) {
	for _, tc := range []struct{ downloaded, total, speed, want float64 }{
		{100, -1, 500, -1}, {100, 0, 500, -1}, {100, 500, 0, -1},
		{500, 500, 0, 0}, {100, 501, 400, 2}, {500, 501, 400, 1},
	} {
		if got := remainingSeconds(tc.downloaded, tc.total, tc.speed); got != tc.want {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
}
