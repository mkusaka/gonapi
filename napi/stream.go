package napi

import (
	"context"
	"errors"
	"sync"
)

// ErrStreamClosed indicates an enqueue on a closed Stream.
var ErrStreamClosed = errors.New("stream closed")

// Stream is a bounded, concurrency-safe FIFO of owned Go values. It does not
// start goroutines or retain JavaScript handles. Producers choose how they run
// and must honor their own cancellation. A reader can pass the context from an
// async binding directly to Next.
//
// Streams should not be copied after construction. Sending a reference type
// transfers the caller's ownership by convention; copy mutable values first
// when producers still need to modify them.
type Stream[T any] struct {
	mu          sync.Mutex
	data        []T
	head, count int
	closed      bool
	terminal    error
	changed     chan struct{}
}

// NewStream creates a FIFO with the given fixed, positive capacity.
func NewStream[T any](capacity int) (*Stream[T], error) {
	if capacity <= 0 {
		return nil, errors.New("stream capacity must be positive")
	}
	return &Stream[T]{data: make([]T, capacity)}, nil
}

// signalLocked wakes waiters without allocating when no one is waiting.
func (s *Stream[T]) signalLocked() {
	if s.changed != nil {
		close(s.changed)
		s.changed = nil
	}
}
func (s *Stream[T]) waitLocked() <-chan struct{} {
	if s.changed == nil {
		s.changed = make(chan struct{})
	}
	return s.changed
}
func (s *Stream[T]) enqueueLocked(value T) {
	i := ringIndex(s.head, s.count, len(s.data))
	s.data[i] = value
	s.count++
	s.signalLocked()
}

// TrySend enqueues a value without blocking. It returns false when the FIFO
// is full or closed.
func (s *Stream[T]) TrySend(value T) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.count == len(s.data) {
		return false
	}
	s.enqueueLocked(value)
	return true
}

// Send waits for room or cancellation. It returns ErrStreamClosed when the
// stream closes before accepting the value.
func (s *Stream[T]) Send(ctx context.Context, value T) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return ErrStreamClosed
		}
		if s.count < len(s.data) {
			s.enqueueLocked(value)
			s.mu.Unlock()
			return nil
		}
		changed := s.waitLocked()
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

// Next waits for the next value, closure or cancellation. A closed stream
// first drains queued values and then returns (zero, false, terminal error).
// Canceling a single read leaves the stream open.
func (s *Stream[T]) Next(ctx context.Context) (value T, ok bool, err error) {
	for {
		if err = ctx.Err(); err != nil {
			return value, false, err
		}
		s.mu.Lock()
		if s.count > 0 {
			value = s.data[s.head]
			var zero T
			s.data[s.head] = zero
			s.head = (s.head + 1) % len(s.data)
			s.count--
			s.signalLocked()
			s.mu.Unlock()
			return value, true, nil
		}
		if s.closed {
			err = s.terminal
			s.mu.Unlock()
			return value, false, err
		}
		changed := s.waitLocked()
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return value, false, ctx.Err()
		case <-changed:
		}
	}
}

// Close rejects new sends, wakes waiters and lets readers drain queued
// values. The first close determines the terminal error.
func (s *Stream[T]) Close(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	s.terminal = err
	s.signalLocked()
}

// Abort closes the stream and discards pending values. If the stream had
// already been closed, its first terminal error is preserved.
func (s *Stream[T]) Abort(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		s.terminal = err
	}
	clear(s.data)
	s.head = 0
	s.count = 0
	s.signalLocked()
}
