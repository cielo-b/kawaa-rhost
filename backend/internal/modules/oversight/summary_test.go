package oversight

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestInParallel(t *testing.T) {
	var running, most, done atomic.Int32
	err := inParallel(context.Background(), 30, 4, func(context.Context, int) error {
		now := running.Add(1)
		for {
			seen := most.Load()
			if now <= seen || most.CompareAndSwap(seen, now) {
				break
			}
		}
		time.Sleep(time.Millisecond)
		running.Add(-1)
		done.Add(1)
		return nil
	})
	if err != nil || done.Load() != 30 || most.Load() > 4 {
		t.Fatalf("err %v, done %d, most at once %d", err, done.Load(), most.Load())
	}
}

func TestInParallelStopsAtTheFirstFailure(t *testing.T) {
	boom := errors.New("boom")
	var started atomic.Int32
	err := inParallel(context.Background(), 1000, 2, func(ctx context.Context, i int) error {
		started.Add(1)
		if i == 0 {
			return boom
		}
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, boom) || started.Load() > 4 {
		t.Fatalf("err %v after starting %d", err, started.Load())
	}
}
