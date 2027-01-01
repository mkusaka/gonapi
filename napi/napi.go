// Package napi provides explicitly borrowed typed-array inputs for gonapi.
// Synchronous views may only be used during the call. Copy before retaining
// them or starting a goroutine. Async calls always receive a private snapshot.
// Ordinary []byte inputs and all outputs are independently owned copies.
package napi

type BufferView []byte
type Int8Array []int8
type Uint8Array []uint8
type Int16Array []int16
type Uint16Array []uint16
type Int32Array []int32
type Uint32Array []uint32
type Float32Array []float32
type Float64Array []float64
type BigInt64Array []int64
type BigUint64Array []uint64

// Error reports an application error with a stable JavaScript Error.code.
// Use a short upper-case ASCII code, for example ERR_NOT_FOUND. Reserved
// gonapi codes and invalid codes fall back to ERR_GONAPI. Keep Message
// safe for JavaScript callers. Cause remains in Go and supports errors.Is/As.
type Error struct {
	Code, Message string
	Cause         error
}

func (e Error) Error() string      { return e.Message }
func (e Error) GonapiCode() string { return e.Code }
func (e Error) Unwrap() error      { return e.Cause }
