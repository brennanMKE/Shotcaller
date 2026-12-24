package runner

import (
	"context"
	"math/rand/v2"
	"time"
)

const (
	wakeCheck = 2 * time.Second
	wakeGap   = 10 * time.Second // more than a busy computer is late
)

// onWake calls f after the computer has slept: the clock on the wall has gone
// on, and this program has not.
func onWake(ctx context.Context, every time.Duration, now func() time.Time, f func()) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	last := now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		t := now()
		if t.Sub(last) > every+wakeGap {
			f()
		}
		last = t
	}
}

func wallClock() time.Time { return time.Now().Round(0) }

// vary returns between half of d and d, so that runners that lost the app
// together don't come back together.
func vary(d time.Duration) time.Duration { return d/2 + rand.N(d/2+1) }
