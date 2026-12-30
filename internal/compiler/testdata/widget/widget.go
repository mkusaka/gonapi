package widget

import (
	"context"
	"github.com/mkusaka/gonapi/napi"
)

type Key = int64

type Record struct {
	ID          Key
	DisplayName string `json:"display-name,omitempty"`
	Other       *int32 `json:"different" napi:"label"`
	Omit        func() `napi:"-"`
	unexported  any
}
type Group struct{ Records []Record }

//napi:export
func FetchURL(ctx context.Context, id Key, data []byte) (Group, error) { return Group{}, nil }

//napi:export name=fold
func FoldInto(arr napi.Float64Array, extra ...float64) float64 { return 0 }

//napi:export
func Raw() []byte { return nil }

//napi:export
func Clear() error { return nil }

//napi:class
type Counter struct{ mu chan int }

//napi:constructor
func New(initial int32) (*Counter, error) { return &Counter{}, nil }

//napi:method
func (c *Counter) Increment(delta int32) int32 { return 0 }

func Plain(a, b int32) (map[string][2]bool, error) { return nil, nil }
