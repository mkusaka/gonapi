// Package ioadapter adapts an ordinary io.Reader to the Node binding surface.
package ioadapter

import (
	"bytes"
	"context"
	"errors"
	"io"

	"github.com/mkusaka/gonapi/napi"
)

const maxChunkBytes = 1024 * 1024

// Reader owns an io.Reader. The native binding serializes calls to its
// methods. Direct Go callers must also avoid concurrent access.
//
//napi:class
type Reader struct {
	source   io.Reader
	terminal error
}

// WrapReader transfers ownership of an existing reader to the adapter.
// A Go wrapper can use it to return an existing file, decompressor, or
// application reader as a native Reader instance.
func WrapReader(source io.Reader) *Reader { return &Reader{source: source} }

// NewReader takes ownership of data. Ordinary []byte binding inputs already
// have independent storage, so a JavaScript caller may reuse its Buffer.
//
//napi:constructor
func NewReader(data []byte) *Reader { return WrapReader(bytes.NewReader(data)) }

// Read returns an independently owned chunk and a done flag. An ordinary
// io.Reader can return both bytes and an error in one call. Deliver bytes
// first, then return EOF or the saved terminal error on the following pull.
// Context cancellation is checked before reading and between empty reads;
// it cannot interrupt a blocking Read that lacks its own cancellation.
//
//napi:method
func (r *Reader) Read(ctx context.Context, limit int32) ([]byte, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if limit < 1 || limit > maxChunkBytes {
		return nil, false, napi.Error{Code: "ERR_READER_LIMIT", Message: "chunk size must be between 1 and 1048576 bytes"}
	}
	if r.source == nil {
		return nil, false, napi.Error{Code: "ERR_READER_CLOSED", Message: "reader is closed"}
	}
	if r.terminal != nil {
		return r.end()
	}
	data := make([]byte, int(limit))
	// io.Reader permits occasional (0, nil) results. Bound consecutive
	// attempts so a broken reader cannot spin indefinitely.
	for range 100 {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		n, err := r.source.Read(data)
		if n < 0 || n > len(data) {
			r.terminal = errors.New("reader returned an invalid byte count")
			return r.end()
		}
		r.terminal = err
		if n > 0 {
			return data[:n:n], false, nil
		}
		if err != nil {
			return r.end()
		}
	}
	r.terminal = io.ErrNoProgress
	return r.end()
}

func (r *Reader) end() ([]byte, bool, error) {
	if errors.Is(r.terminal, io.EOF) {
		return []byte{}, true, nil
	}
	// The Go cause may contain a path or another private diagnostic. Do
	// not copy its message into a JavaScript-visible error.
	return nil, false, napi.Error{Code: "ERR_READER_READ", Message: "reader failed", Cause: r.terminal}
}

// Close explicitly closes the underlying resource if it implements
// io.Closer. Disposal alone only releases a binding handle and does not
// close an arbitrary Go resource. Calling Close again has no effect.
//
//napi:method
func (r *Reader) Close() error {
	source := r.source
	r.source = nil
	r.terminal = nil
	if closer, ok := source.(io.Closer); ok {
		if err := closer.Close(); err != nil {
			return napi.Error{Code: "ERR_READER_CLOSE", Message: "reader could not close", Cause: err}
		}
	}
	return nil
}
