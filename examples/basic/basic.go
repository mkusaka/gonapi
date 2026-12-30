// Package basic exercises the public Node binding surface.
package basic

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/mkusaka/gonapi/napi"
)

type User struct {
	ID     int32   `json:"id"`
	Age    int32   `json:"age"`
	Score  float64 `json:"score"`
	Active bool    `json:"active"`
	Name   string  `json:"name"`
}

//napi:export
func Add(a, b float64) float64 { return a + b }

//napi:export
func Noop() {}

//napi:export
func Echo(s string) string { return s }

//napi:export
func CopyBytes(data []byte) []byte { return data }

//napi:export
func Divide(a, b float64) (float64, error) {
	if b == 0 {
		return 0, errors.New("division by zero")
	}
	return a / b, nil
}

//napi:export
func Read(user User) float64 {
	n := float64(user.ID) + float64(user.Age) + user.Score + float64(len(user.Name))
	if user.Active {
		n++
	}
	return n
}

//napi:export
func MakeUser(id int32) User { return User{id, 31, 9.5, true, "Alice"} }

//napi:export
func DoubleAsync(ctx context.Context, n int32) (int32, error) { return n * 2, ctx.Err() }

//napi:export
func Wait(ctx context.Context, ms int32) (int32, error) {
	select {
	case <-time.After(time.Duration(ms) * time.Millisecond):
		return ms, nil
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

//napi:class
type Counter struct{ value atomic.Int32 }

//napi:constructor
func NewCounter() *Counter { return &Counter{} }

//napi:method
func (c *Counter) Increment() int32 { return c.value.Add(1) }

// CopyView borrows the input during this synchronous call. The result is
// independently owned by Node even though the Go function returns its input.
//
//napi:export
func CopyView(data napi.BufferView) []byte { return data }
