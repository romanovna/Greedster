package ui

import (
	"testing"
	"time"
)

// TestAfterSleep: the window is repainted once, in the frame after the one that follows a jump of the clock, and never as
// frames go as usual or the clock is set back. That this keeps a real window alive is for TestLive (task e2e-live).
func TestAfterSleep(t *testing.T) {
	now, repaints := time.Date(2026, 12, 23, 23, 0, 0, 0, time.UTC), 0
	frame := afterSleep(func() time.Time { return now }, func() { repaints++ })
	for _, c := range []struct {
		name        string
		pause       time.Duration
		first, next int // repaints so far by the first frame after the pause and by the one after it
	}{
		{"as usual", 16 * time.Millisecond, 0, 0},
		{"a slow frame", 2 * time.Second, 0, 0},
		{"a minute's sleep", time.Minute, 0, 1},
		{"the clock set back", -time.Hour, 1, 1},
		{"a night's sleep", 8 * time.Hour, 1, 2},
	} {
		now = now.Add(c.pause)
		frame()
		first := repaints
		for range 100 {
			now = now.Add(16 * time.Millisecond)
			frame()
		}
		if first != c.first || repaints != c.next {
			t.Errorf("%s: %d repaints by the first frame and %d later, want %d and %d", c.name, first, repaints, c.first, c.next)
		}
	}
}
