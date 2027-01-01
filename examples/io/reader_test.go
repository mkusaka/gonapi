package ioadapter

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/mkusaka/gonapi/napi"
)

type readFunc func([]byte) (int, error)

func (f readFunc) Read(p []byte) (int, error) { return f(p) }

func TestReadDeliversDataBeforeTerminalError(t *testing.T) {
	failure := errors.New("private cause")
	for _, terminal := range []error{io.EOF, failure} {
		t.Run(terminal.Error(), func(t *testing.T) {
			calls := 0
			r := WrapReader(readFunc(func(p []byte) (int, error) {
				calls++
				return copy(p, "last bytes"), terminal
			}))
			chunk, done, err := r.Read(t.Context(), 32)
			if err != nil || done || string(chunk) != "last bytes" {
				t.Fatalf("first pull = %q, %v, %v", chunk, done, err)
			}
			chunk[0] = 'L'
			chunk, done, err = r.Read(t.Context(), 32)
			if len(chunk) != 0 {
				t.Fatalf("terminal pull returned bytes: %q", chunk)
			}
			if terminal == io.EOF {
				if !done || err != nil {
					t.Fatalf("EOF pull = %v, %v", done, err)
				}
			} else {
				var public napi.Error
				if done || !errors.Is(err, failure) || !errors.As(err, &public) ||
					public.Code != "ERR_READER_READ" || strings.Contains(err.Error(), failure.Error()) {
					t.Fatalf("failure pull = %v, %v", done, err)
				}
			}
			if calls != 1 {
				t.Fatalf("read after terminal error: %d calls", calls)
			}
		})
	}
}

func TestReadOwnedChunks(t *testing.T) {
	r := NewReader([]byte("abcdef"))
	first, done, err := r.Read(t.Context(), 3)
	if err != nil || done || !bytes.Equal(first, []byte("abc")) {
		t.Fatalf("first = %q, %v, %v", first, done, err)
	}
	second, done, err := r.Read(t.Context(), 3)
	if err != nil || done || !bytes.Equal(second, []byte("def")) {
		t.Fatalf("second = %q, %v, %v", second, done, err)
	}
	first[0] = 'x'
	second[0] = 'y'
	if string(first) != "xbc" || string(second) != "yef" {
		t.Fatal("returned chunks alias each other")
	}
	if chunk, done, err := r.Read(t.Context(), 3); err != nil || !done || len(chunk) != 0 {
		t.Fatalf("EOF = %q, %v, %v", chunk, done, err)
	}
}

func TestReadLimitCancellationAndNoProgress(t *testing.T) {
	calls := 0
	r := WrapReader(readFunc(func([]byte) (int, error) { calls++; return 0, nil }))
	for _, limit := range []int32{0, -1, maxChunkBytes + 1} {
		if _, _, err := r.Read(t.Context(), limit); err == nil {
			t.Fatalf("accepted chunk limit %d", limit)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := r.Read(ctx, 1); !errors.Is(err, context.Canceled) || calls != 0 {
		t.Fatalf("canceled before reads: %v, %d calls", err, calls)
	}
	if _, _, err := r.Read(t.Context(), 1); !errors.Is(err, io.ErrNoProgress) || calls != 100 {
		t.Fatalf("no progress: %v, %d calls", err, calls)
	}
}

func TestOrdinaryReaderOwnsBlockingBehavior(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	started := make(chan struct{})
	unblock := make(chan struct{})
	type result struct {
		chunk []byte
		err   error
	}
	completed := make(chan result, 1)
	r := WrapReader(readFunc(func(p []byte) (int, error) {
		close(started)
		<-unblock
		return copy(p, "a"), nil
	}))
	go func() {
		chunk, _, err := r.Read(ctx, 1)
		completed <- result{chunk, err}
	}()
	<-started
	cancel()
	// Cancellation does not interrupt an ordinary blocking Read.
	select {
	case <-completed:
		t.Fatal("blocking reader unexpectedly interrupted")
	default:
	}
	close(unblock)
	res := <-completed
	if string(res.chunk) != "a" || res.err != nil {
		t.Fatalf("ordinary reader returned %q, %v", res.chunk, res.err)
	}
}

type failingCloser struct {
	io.Reader
	err    error
	closed int
}

func (c *failingCloser) Close() error { c.closed++; return c.err }

func TestCloseIsExplicitAndIdempotent(t *testing.T) {
	cause := errors.New("private close failure")
	source := &failingCloser{Reader: strings.NewReader("data"), err: cause}
	r := WrapReader(source)
	var public napi.Error
	if err := r.Close(); !errors.Is(err, cause) || !errors.As(err, &public) || public.Code != "ERR_READER_CLOSE" || strings.Contains(err.Error(), cause.Error()) {
		t.Fatalf("Close = %v", err)
	}
	if err := r.Close(); err != nil || source.closed != 1 {
		t.Fatalf("second Close = %v, %d calls", err, source.closed)
	}
	if _, _, err := r.Read(t.Context(), 1); !errors.As(err, &public) || public.Code != "ERR_READER_CLOSED" {
		t.Fatalf("Read after Close = %v", err)
	}
}

func FuzzReaderChunks(f *testing.F) {
	f.Add([]byte("abc"), uint16(1))
	f.Add([]byte{}, uint16(0))
	f.Add([]byte{0, 255, 1, 0}, uint16(65535))
	f.Fuzz(func(t *testing.T, data []byte, selector uint16) {
		if len(data) > 64*1024 {
			t.Skip()
		}
		limit := int32(1 + selector%1024)
		r := NewReader(bytes.Clone(data))
		var collected []byte
		for i := 0; ; i++ {
			if i > len(data)+1 {
				t.Fatal("reader did not reach EOF")
			}
			chunk, done, err := r.Read(t.Context(), limit)
			if err != nil || len(chunk) > int(limit) {
				t.Fatalf("invalid chunk: %d bytes, %v", len(chunk), err)
			}
			if done {
				if len(chunk) != 0 {
					t.Fatal("EOF included additional bytes")
				}
				break
			}
			if len(chunk) == 0 {
				t.Fatal("empty non-terminal chunk")
			}
			collected = append(collected, chunk...)
			clear(chunk)
		}
		if !bytes.Equal(collected, data) {
			t.Fatal("chunking or caller mutation changed the source bytes")
		}
	})
}
