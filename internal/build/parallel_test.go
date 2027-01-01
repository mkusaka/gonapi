package build

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestBoundedTargets(t *testing.T) {
	const count, jobs = 7, 2
	entered := make(chan struct{}, count)
	release := make(chan struct{})
	result := make(chan error, 1)
	var active atomic.Int32
	var maxActive atomic.Int32
	var seen [count]atomic.Int32
	go func() {
		result <- boundedTargets(t.Context(), count, jobs, func(ctx context.Context, i int) error {
			n := active.Add(1)
			for prev := maxActive.Load(); n > prev; prev = maxActive.Load() {
				if maxActive.CompareAndSwap(prev, n) {
					break
				}
			}
			defer active.Add(-1)
			seen[i].Add(1)
			entered <- struct{}{}
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	for range jobs {
		select {
		case <-entered:
		case <-t.Context().Done():
			t.Fatal("workers did not start")
		}
	}
	close(release)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if maxActive.Load() != jobs || active.Load() != 0 {
		t.Fatal("worker limit or drain violated")
	}
	for i := range seen {
		if seen[i].Load() != 1 {
			t.Fatalf("target %d not run exactly once", i)
		}
	}
}

func TestBoundedTargetsCancelsAndDrains(t *testing.T) {
	fail := errors.New("target failed")
	ready := make(chan struct{})
	var both sync.WaitGroup
	both.Add(2)
	if err := boundedTargets(t.Context(), 5, 2, func(ctx context.Context, i int) error {
		defer both.Done()
		switch i {
		case 0:
			<-ready
			return fail
		case 1:
			close(ready)
			<-ctx.Done()
			return ctx.Err()
		default:
			t.Errorf("started target %d after cancellation", i)
			return nil
		}
	}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	both.Wait()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := boundedTargets(ctx, 2, 1, func(context.Context, int) error {
		t.Error("started after parent cancellation")
		return nil
	}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestGoCompatibility(t *testing.T) {
	for _, pair := range [][2]string{{"go1.27.5", "go1.27.4"}, {"go1.26.0", "go1.27.5"}} {
		if err := checkGoCompatibility(pair[0], pair[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := checkGoCompatibility("go1.28.0", "go1.27.5"); err == nil {
		t.Fatal("newer export format accepted without warning")
	}
}
