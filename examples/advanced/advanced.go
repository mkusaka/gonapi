// Package advanced illustrates aggregates, snapshots and asynchronous methods.
package advanced

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mkusaka/gonapi/napi"
)

type User struct {
	Labels     []string
	Maybe      *int32
	Attributes map[string][]byte
	Enabled    bool `json:"yes,omitempty"`
}

//napi:export
func List(xs []User) []User { return xs }

//napi:export
func Big(x int64) int64 { return x }

//napi:export
func EchoArray(x [2]napi.Float32Array) [2]napi.Float32Array { return x }

//napi:export
func Sum(nums ...int32) (r int32) {
	for _, n := range nums {
		r += n
	}
	return
}

//napi:export
func View(data napi.BufferView) napi.BufferView {
	if len(data) > 0 {
		data[0] = 42
	}
	return data
}

//napi:export
func Snapshot(ctx context.Context, x napi.Uint8Array) napi.Uint8Array { return x }

//napi:class
type Accumulator struct{ n int32 }

//napi:constructor
func NewAccumulator(n int32) *Accumulator { return &Accumulator{n} }

//napi:method
func (t *Accumulator) Increment(ctx context.Context, i int32) int32 { t.n += i; return t.n }

//napi:class
type Label struct{ text string }

//napi:constructor
func NewLabel(text string) *Label { return &Label{text} }

//napi:method
func (l *Label) Text() string { return l.text }

//napi:export
func Panic() { panic("private details") }

//napi:export
func PanicAsync(ctx context.Context) { Panic() }

//napi:export
func ExitAsync(ctx context.Context) { runtime.Goexit() }

//napi:export
func SetFirst(data []byte, value uint8) []byte {
	if len(data) > 0 {
		data[0] = value
	}
	return data
}

//napi:export
func Doubles(data napi.Float64Array) napi.Float64Array { return data }

//napi:export
func WithUser(data []byte, user User) []byte { return data }

type UserID string
type Scores map[string]int32
type Pair [2]UserID

//napi:export
func EchoID(id UserID) UserID { return id }

//napi:export
func EchoPlainID(id string) UserID { return UserID(id) }

//napi:export
func Named(id UserID, pair Pair, scores Scores, data json.RawMessage) (UserID, Pair, Scores, json.RawMessage) {
	return id, pair, scores, data
}

//napi:export
func Rect(rect image.Rectangle) image.Rectangle { return rect }

//napi:export
func ShiftDate(at time.Time, delta time.Duration) time.Time { return at.Add(delta) }

//napi:export
func Tuple(ctx context.Context, x int32) (int32, string, error) {
	if x < 0 {
		return 0, "", errors.New("negative value")
	}
	return x, "ok", ctx.Err()
}

//napi:export
func Lookup() error {
	return fmt.Errorf("lookup failed: %w", napi.Error{Code: "ERR_NOT_FOUND", Message: "missing\x00record"})
}

//napi:export
func LookupAsync(ctx context.Context) error { return Lookup() }

//napi:export
func Factory(n int32) *Accumulator { return &Accumulator{n} }

//napi:export
func Alias(a *Accumulator) *Accumulator { return a }

//napi:export
func ReadBoth(a, b *Accumulator) int32 {
	var result int32
	if a != nil {
		result += a.n
	}
	if b != nil {
		result += b.n
	}
	return result
}

//napi:export
func WithAccumulator(a *Accumulator, _ User) *Accumulator { return a }

var holdRelease = make(chan struct{}, 1)
var holding atomic.Bool

//napi:export
func Hold(ctx context.Context, a *Accumulator) (*Accumulator, error) {
	if a == nil {
		return nil, nil
	}
	holding.Store(true)
	defer holding.Store(false)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-holdRelease:
		a.n++
		return a, nil
	}
}

//napi:export
func Holding() bool { return holding.Load() }

//napi:export
func ReleaseHold() {
	select {
	case holdRelease <- struct{}{}:
	default:
	}
}

//napi:export
func Apply(value int32, fn func(int32) (int32, error)) (int32, error) {
	return fn(value)
}

//napi:export
func ApplyRecord(value User, fn func(User) (User, error)) (User, error) {
	return fn(value)
}

//napi:export
func ApplyView(fn func(int32) (int32, error), view napi.BufferView) ([]byte, error) {
	_, err := fn(0)
	return []byte(view), err
}

//napi:export
func ApplyOffThread(value int32, fn func(int32) (int32, error)) (int32, error) {
	type response struct {
		value int32
		err   error
	}
	ch := make(chan response, 1)
	go func() { v, err := fn(value); ch <- response{v, err} }()
	res := <-ch
	return res.value, res.err
}

var retainedCallback struct {
	mu sync.Mutex
	fn func(int32) (int32, error)
}

//napi:export
func SaveCallback(fn func(int32) (int32, error)) {
	retainedCallback.mu.Lock()
	retainedCallback.fn = fn
	retainedCallback.mu.Unlock()
}

//napi:export
func CallSavedCallback(value int32) (int32, error) {
	retainedCallback.mu.Lock()
	fn := retainedCallback.fn
	retainedCallback.mu.Unlock()
	if fn == nil {
		return 0, errors.New("no callback")
	}
	return fn(value)
}

//napi:export
func ApplyMap(value map[string]int32, fn func(map[string]int32) (map[string]int32, error)) (map[string]int32, error) {
	return fn(value)
}

//napi:export
func ApplySavedTwice(value int32, fn func(int32) (int32, error)) (int32, error) {
	SaveCallback(fn)
	result, err := fn(value)
	if err != nil {
		return 0, err
	}
	return fn(result)
}
