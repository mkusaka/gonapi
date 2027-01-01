package advanced

import (
	"context"

	"github.com/mkusaka/gonapi/napi"
)

// Events and EventSink share an explicitly concurrency-safe Go queue. A
// separate sender class lets producers enqueue while an async read is active.
// Neither class starts a background goroutine.

//napi:class
type Events struct{ stream *napi.Stream[string] }

//napi:constructor
func NewEvents(capacity int32) (*Events, error) {
	if capacity < 1 || capacity > 4096 {
		return nil, napi.Error{Code: "ERR_EVENT_CAPACITY", Message: "capacity must be in [1, 4096]"}
	}
	stream, err := napi.NewStream[string](int(capacity))
	if err != nil {
		return nil, err
	}
	return &Events{stream}, nil
}

//napi:method
func (e *Events) Sender() *EventSink { return &EventSink{e.stream} }

//napi:method
func (e *Events) Next(ctx context.Context) (string, bool, error) { return e.stream.Next(ctx) }

//napi:method
func (e *Events) Stop() { e.stream.Abort(nil) }

//napi:class
type EventSink struct{ stream *napi.Stream[string] }

//napi:constructor
func NewEventSink(capacity int32) (*EventSink, error) {
	reader, err := NewEvents(capacity)
	if err != nil {
		return nil, err
	}
	return reader.Sender(), nil
}

//napi:method
func (s *EventSink) Send(value string) bool { return s.stream.TrySend(value) }

//napi:method
func (s *EventSink) SendWait(ctx context.Context, value string) error {
	return s.stream.Send(ctx, value)
}

//napi:method
func (s *EventSink) Finish() { s.stream.Close(nil) }

//napi:method
func (s *EventSink) Fail() {
	s.stream.Close(napi.Error{Code: "ERR_EVENT_PRODUCER", Message: "event producer failed"})
}
