// Package generic gives a generic Go algorithm a concrete JavaScript signature.
package generic

import (
	"cmp"
	"errors"
	"slices"
)

type Bounds[T cmp.Ordered] struct {
	Min T
	Max T
}

type IntBounds = Bounds[int32]

func bounds[T cmp.Ordered](values []T) (Bounds[T], error) {
	if len(values) == 0 {
		return Bounds[T]{}, errors.New("empty input")
	}
	return Bounds[T]{Min: slices.Min(values), Max: slices.Max(values)}, nil
}

//napi:export
func Measure(values []int32) (IntBounds, error) { return bounds(values) }

//napi:export
func Contains(b IntBounds, value int32) bool { return b.Min <= value && value <= b.Max }
