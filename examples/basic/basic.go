// Package basic exercises the public Node binding surface.
package basic

import (
	"context"
	"crypto/subtle"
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

// ReadMany represents a bulk record crossing, with the same arithmetic as Read.
//
//napi:export
func ReadMany(users []User) float64 {
	var total float64
	for _, user := range users {
		total += Read(user)
	}
	return total
}

//napi:export
func MakeMany(count int32) []User {
	if count < 0 || count > 10000 {
		return nil
	}
	users := make([]User, count)
	for i := range users {
		users[i] = MakeUser(int32(i))
	}
	return users
}

// XorBytes transforms an owned input in place; the binding must preserve the
// JavaScript caller's original data.
//
//napi:export
func XorBytes(input []byte) []byte {
	xor(input)
	return input
}

// The constant mask stays private to the application. Go's standard
// library uses a word/vector implementation on supported architectures.
var xorMask = func() [4096]byte {
	var mask [4096]byte
	for i := range mask {
		mask[i] = 0x5a
	}
	return mask
}()

func xor(input []byte) {
	for len(input) > 0 {
		n := min(len(input), len(xorMask))
		subtle.XORBytes(input[:n], input[:n], xorMask[:n])
		input = input[n:]
	}
}

// XorInPlace explicitly modifies the last direct synchronous view.
// The caller must keep the backing memory alive and avoid concurrent mutation.
//
//napi:export
func XorInPlace(input napi.BufferView) { xor(input) }

// CounterAlias exposes a second JavaScript handle to the same Go object.
//
//napi:export
func CounterAlias(counter *Counter) *Counter { return counter }

//napi:method
func (c *Counter) Delay(ctx context.Context, ms int32) (int32, error) {
	if _, err := Wait(ctx, ms); err != nil {
		return 0, err
	}
	return c.value.Load(), nil
}
