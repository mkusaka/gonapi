// Package advanced illustrates aggregates, snapshots and asynchronous methods.
package advanced

import (
	"context"
	"runtime"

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
