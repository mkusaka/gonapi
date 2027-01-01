package napi

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"testing"
	"time"
)

func TestStreamModel(t *testing.T) {
	r := rand.New(rand.NewPCG(0x6f, 0x617069))
	for capacity := 1; capacity <= 32; capacity++ {
		s, err := NewStream[int](capacity)
		if err != nil {
			t.Fatal(err)
		}
		var model []int
		closed := false
		for i := range 1000 {
			switch r.IntN(8) {
			case 0, 1, 2, 3:
				expected := !closed && len(model) < capacity
				if actual := s.TrySend(i); actual != expected {
					t.Fatalf("enqueue mismatch: capacity=%d step=%d", capacity, i)
				}
				if expected {
					model = append(model, i)
				}
			case 4, 5:
				if len(model) > 0 {
					v, ok, err := s.Next(context.Background())
					if err != nil || !ok || v != model[0] {
						t.Fatalf("dequeue mismatch at step %d", i)
					}
					model = model[1:]
				} else if closed {
					_, ok, err := s.Next(context.Background())
					if ok || err != nil {
						t.Fatal("closed empty queue")
					}
				}
			case 6:
				if i >= 900 {
					s.Close(nil)
					closed = true
				}
			case 7:
				if i >= 950 {
					s.Abort(nil)
					model = nil
					closed = true
				}
			}
		}
	}
}

func TestStreamConcurrentBackpressureAndDrain(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, _ := NewStream[int](3)
	var producers sync.WaitGroup
	for p := range 4 {
		producers.Go(func() {
			for i := range 1000 {
				if err := s.Send(ctx, p*1000+i); err != nil {
					t.Errorf("send: %v", err)
					return
				}
			}
		})
	}
	go func() { producers.Wait(); s.Close(nil) }()
	seen := make(map[int]bool)
	for {
		v, ok, err := s.Next(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		if seen[v] {
			t.Fatal("duplicate item")
		}
		seen[v] = true
	}
	if len(seen) != 4000 {
		t.Fatalf("received %d/4000", len(seen))
	}
	if s.TrySend(9) || !errors.Is(s.Send(ctx, 9), ErrStreamClosed) {
		t.Fatal("closed send succeeded")
	}
}

func TestStreamCancellationAndAbort(t *testing.T) {
	if _, err := NewStream[int](0); err == nil {
		t.Fatal("zero capacity accepted")
	}
	s, _ := NewStream[int](1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := s.Next(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if !s.TrySend(1) {
		t.Fatal("send failed")
	}
	if err := s.Send(ctx, 2); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	terminal := errors.New("terminal")
	s.Close(terminal)
	s.Abort(nil)
	if _, ok, err := s.Next(context.Background()); ok || err != terminal {
		t.Fatalf("abort returned %t, %v", ok, err)
	}

	// A blocked sender and a blocked reader can both be woken by close.
	full, _ := NewStream[int](1)
	full.TrySend(1)
	empty, _ := NewStream[int](1)
	deadline, end := context.WithTimeout(context.Background(), time.Second)
	defer end()
	var group sync.WaitGroup
	group.Go(func() {
		if err := full.Send(deadline, 2); !errors.Is(err, ErrStreamClosed) {
			t.Errorf("send wake: %v", err)
		}
	})
	group.Go(func() {
		_, ok, err := empty.Next(deadline)
		if ok || err != terminal {
			t.Errorf("read wake: %t %v", ok, err)
		}
	})
	full.Close(nil)
	empty.Close(terminal)
	group.Wait()
}
