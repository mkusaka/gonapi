# Native runtime

The compiler resolves the public API once. It uses the same signatures for the TypeScript declarations and the native glue. A generated Go main package imports the application and a generated C translation unit registers Node-API callbacks. Only the native build needs a C compiler. Consumers of a packaged binary need a matching platform, architecture, libc (where applicable) and Node-API version.

The runtime targets **64-bit platforms and Node-API 8**. It looks up the host's Node-API symbols once per loaded library and publishes the function table atomically. Each Node environment has its own asynchronous dispatcher. A purely synchronous package omits the dispatcher, and a package without classes omits the instance registry callbacks.

## One call

1. Generated C reads positional arguments and validates their types and ranges. It packs numbers, lengths and pointers into a C-owned frame. Nested records, maps and arrays have generated codecs. No JSON serialization or Go reflection is required.
2. A generated Go entry point calls the target using its concrete Go signature. The entry point copies data where the target may retain it. Only synchronous, explicitly borrowed views may point into JavaScript memory.
3. C constructs the JavaScript result or throws an exception and releases the frame. Most calls need one C-to-Go entry. Larger values may also use synchronous Go-to-C helpers to avoid staging copies.

The synchronous frame includes a 1 KiB scratch area. Offsets are multiples of eight. The allocator checks byte counts before multiplication and reuses spare aligned space in its most recent overflow block. Blocks remain chained to the frame until disposal. Empty values use a non-dereferenced address. The byte limit applies to each allocation, not to total memory or CPU per request. Caller-side size limits are advisable for untrusted payloads. Deep collections can allocate much more memory than their wire representation.

## Ownership

| Go type | Input | Output |
| --- | --- | --- |
| `string` | Go-owned UTF-8, with explicit lengths, including NUL | JavaScript string |
| `[]byte` | Independent Go copy, including for a Buffer | Independent Node Buffer |
| `napi.BufferView` or a typed array in `napi` | Eligible for borrowing as the final direct synchronous argument unless the binding accepts a JavaScript callback | Independent JavaScript typed array |
| Structs, slices, arrays, pointers and string-keyed maps | Decoded by value, with owned nested data | Newly constructed JavaScript values |
| Class instance | Retained reference to a typed Go instance | Fresh JS wrapper, preserving shared Go identity |

A borrowed view is valid **only during the synchronous call**. Treat it as read-only unless intentional in-place mutation is part of your API. Copy it before retaining it, storing it in an instance or passing it to a goroutine. Avoid concurrently modifying the backing storage through another worker. A returned slice is copied even if it aliases the input view. To return a Node Buffer while borrowing the input, see `CopyView` in [the basic example](../examples/basic/basic.go).

Earlier typed views, views in any binding accepting a JavaScript callback, nested fields and variadic views are snapshotted because accessing a later property may invoke JavaScript and detach or replace the backing storage. A direct synchronous `[]byte` argument needs only its Go copy when all following arguments are numeric or Boolean. These readers do not coerce inputs or invoke JavaScript getters. A later record or collection still requires an earlier snapshot. Async inputs are snapshotted before returning to JavaScript. Application code still owns synchronization for Go data shared across calls.

### Choosing how to read bytes

Use a view when a synchronous operation only inspects the bytes. Use an ordinary slice when an object must keep them. In this example, changing the JavaScript input after construction cannot affect `Snapshot`. The class stores the copy made by the binding.

```go
package lines

import (
    "bytes"

    "github.com/mkusaka/gonapi/napi"
)

//napi:export
func CountLines(data napi.BufferView) int {
    return bytes.Count(data, []byte{'\n'})
}

//napi:class
type Snapshot struct{ data []byte }

//napi:constructor
func NewSnapshot(data []byte) *Snapshot { return &Snapshot{data: data} }

//napi:method
func (s *Snapshot) CountLines() int { return bytes.Count(s.data, []byte{'\n'}) }
```

```js
const { countLines, Snapshot } = require('./dist')
const input = Buffer.from('one\ntwo\n')
const saved = new Snapshot(input)
input.fill(0)
console.log(countLines(input)) // 0
console.log(saved.countLines()) // 2
```

## String and Buffer paths

Short strings use spare frame storage. A UTF-8 conversion near the end of that storage might have omitted a multibyte code point. The fallback queries the exact length and retries. Large direct synchronous strings can instead be read into a private Go byte slice and frozen as an immutable string.

For a direct synchronous string result, the generator can reuse an input JavaScript string if the output has the same Go data pointer and length as the selected input. It declines reuse when the UTF-8 result contains U+FFFD. This preserves the normal conversion of unmatched UTF-16 surrogates, at the cost of missing some reuse opportunities for genuine replacement characters.

Large synchronous strings, Buffers and typed arrays can be copied directly into Node from Go during the callback. For a typed array the destination is a fresh Node-owned ArrayBuffer, including when the function returns a borrowed input slice. The helper never retains the Go pointer. The current threshold is 1,024 bytes. Smaller results normally stay in the C arena. The threshold is a tuning choice. It is not a guarantee of a speedup on a given application, runtime or machine. Benchmark both owned and borrowed inputs and include allocation and GC cost.

## Asynchronous calls and shutdown

An exported function whose first parameter is `context.Context` runs on a
Go goroutine. The native entry point creates a Promise, reserves admission,
snapshots arguments and registers a cancellable request. Standard validation,
setup, capacity, application and panic failures reject the returned Promise.
Only failure obtaining the original Promise itself (for example a throwing
custom Promise constructor or resource exhaustion) can throw synchronously.

Each addon instance bounds outstanding operations per Node environment,
including preparations and completed requests until delivery. A second,
optional bound controls concurrently executing Go callbacks. The dispatcher
references its Node thread-safe function while requests are pending and
unreferences it when idle. A single notification can drain multiple completed
frames. Workers only enqueue C-owned frames and notify the event loop. The
event loop removes cancellation listeners, converts results and settles
Promises. An exception thrown by a custom signal during listener removal
rejects that call. No Go pointer is retained by C.

### Admission and metrics

An addon with at least one asynchronous binding exposes `$gonapi`. Configure
it at startup while the dispatcher is idle, and monitor its snapshot:

```js
const { $gonapi } = require('./dist')
$gonapi.configure({
  maxPending: 256,
  maxConcurrency: 16,
  maxInputBytes: 4 * 1024 * 1024
})
console.log($gonapi.stats())
```

| Setting | Default | Contract |
| --- | ---: | --- |
| `maxPending` | 4096 | 1–65536; includes setup, queued work, running work and results awaiting delivery |
| `maxConcurrency` | 4096 | 1–65536; must not exceed maxPending; omitted limit is reduced when maxPending is lowered |
| `maxInputBytes` | 0 | Zero disables the bound, otherwise 1–2147483647 rounded requested C arena bytes per async input |

The input budget includes argument slots and snapshots, not reserved block
overhead, Go-owned copies, diagnostics, JS object overhead or results. It is
not a process memory cap. Set additional application limits for large arrays,
records and outputs. Reaching admission or input capacity rejects with
`ERR_GONAPI_CAPACITY` or `ERR_GONAPI_INPUT_LIMIT`. Queued requests are still
cancellable. The default equal limits do not need an extra concurrency
semaphore.

The snapshot contains `pending`, `running` and `waiting` counts and the three
current policy values (numbers), plus cumulative `admitted`,
`setupRejected`, `delivered` and `failed` counters (bigints). These are
per-environment counters, not transactional accounting across Go goroutines:
running and waiting may transition independently during a snapshot. Pending
also includes preparation and queued completions. A long-lived blocking
reader consumes one running slot, so configure sufficient concurrency for
the related async producers or use synchronous nonblocking sends.

A Node-API deferred has no standalone disposal operation. A terminating Worker can lose permission to execute JavaScript before its requests complete. To avoid keeping unresolved deferreds alive, the addon captures `Promise.withResolvers` when loaded, with a constructor fallback for hosts without that function. Each environment tracks deletable references to its resolver functions, signal and listener independently of Go worker frames. Cleanup releases outstanding references without executing user JavaScript.

Non-variadic asynchronous calls accept an optional final `{ signal }` argument. An already aborted signal skips application execution. Later aborts cancel the context cooperatively. When the worker observes cancellation on normal return, it rejects the Promise with an Error whose `name` is `AbortError` and whose `code` is `ABORT_ERR`. The runtime does not forward the signal’s custom reason. Cancellation cannot interrupt an operation that ignores the context. Once the worker has finished, a later abort cannot change its queued result, even if the Promise is still pending. A panic or goroutine exit follows its own error path. Avoid relying on cancellation to roll back side effects.

Environment cleanup cancels outstanding contexts, removes live cancellation tokens and frees queued frames under the dispatcher mutex. A worker that finishes after closure frees its own frame without notifying the closed environment. In-flight work can outlive a Node Worker, so the shared library stays loaded for the process lifetime. Replacing an addon binary requires restarting the process.

## Classes and failure boundaries

A constructor creates a Go handle and wraps it with a class-specific
Node-API type tag. The tag includes an identity local to the loaded library.
Methods and direct class parameters check the tag before unwrapping. A
factory or method may also return a direct class pointer. Returning an
existing pointer creates a new JavaScript wrapper without rerunning its
constructor; aliases share the underlying Go instance and nonblocking lock.
Internally, one synchronous constructor invocation receives a private, scoped
object. Only the active transfer for that class can consume the handle, by
strict object identity. No stack pointer is placed in a JavaScript external.
The originating frame keeps ownership until wrapping succeeds.

A nil pointer becomes `null`. The runtime retains direct class arguments and
receivers before starting async work, so their wrappers can be disposed or
collected while a call is in flight.

Every wrapper has `dispose()`, which idempotently releases that wrapper's
native handle. A later operation on the disposed wrapper fails with
`ERR_GONAPI_CLOSED` (Promise rejection for async operations). Other aliases
and already-retained calls remain valid, and a collected wrapper releases its
handle automatically. Disposal does not call arbitrary application methods
or close external resources. Bind a separate application `close`/ `stop`
method when a resource needs deterministic teardown before disposal. Class
handles are direct values only; nested handles and handles in return tuples
are rejected by the compiler.

A method or direct class argument takes a nonblocking lock per underlying
instance. An overlapping call can fail with `ERR_GONAPI_BUSY`. Await each call
when ordering matters. The lock does not protect data shared with unrelated
objects or background goroutines. Multiple arguments that resolve to the
same Go pointer acquire that instance lock only once.

### Errors

Both sync exceptions and Promise rejections carry stable codes. A Go
application can return `napi.Error{Code: "ERR_NOT_FOUND", Message: "not found"}`
or another error implementing `GonapiCode() string`; wrapping it with
`fmt.Errorf("...: %w", err)` preserves its code. Application codes are
1–64 upper-case ASCII characters (letters, digits and underscores, starting
with a letter); reserved gonapi codes, `ABORT_ERR` and invalid codes fall
back to `ERR_GONAPI`. Include only public information in application error
messages. Go causes remain in Go rather than being serialized.

| Code | Meaning |
| --- | --- |
| `ERR_INVALID_ARG_TYPE` | Invalid argument/receiver; a TypeError, with parameter and nested conversion path where available |
| `ERR_GONAPI` | Unclassified binding or Go application error |
| `ERR_GONAPI_BUSY`, `ERR_GONAPI_CLOSED` | Instance overlap or disposal; busy also applies to configuration |
| `ERR_GONAPI_CAPACITY`, `ERR_GONAPI_INPUT_LIMIT` | Admission or snapshot budget exceeded |
| `ERR_GONAPI_PANIC`, `ERR_GONAPI_EXIT` | Recovered Go callback panic or unexpected async goroutine exit |
| `ERR_GONAPI_RESULT` | A Go value could not be represented as a JavaScript result |
| `ABORT_ERR` | Cooperative cancellation; error name is AbortError |
| `ERR_GONAPI_CALLBACK_SCOPE`, `ERR_GONAPI_CALLBACK_RESULT`, `ERR_GONAPI_CALLBACK_VALUE` | Invalid callback lifetime, result or data conversion |

A JavaScript exception thrown by a getter or callback propagates unchanged
rather than being replaced by a native validation error. A recovered
callback panic reports a generic error without panic details or a stack
trace. An asynchronous callback that calls `runtime.Goexit` rejects with
`Go callback exited`. Never call `runtime.Goexit` on a synchronous callback
thread. Panics in separate application goroutines, process exits and fatal
runtime errors are outside the callback recovery boundary.

## Scoped synchronous callbacks

A synchronous binding may accept an ordinary typed Go function:

```go
//napi:export
func Apply(value int32, fn func(int32) (int32, error)) (int32, error) {
    return fn(value)
}
```

```js
const { apply } = require('./dist')
console.log(apply(4, value => value * 2)) // 8
```

The callback accepts one supported data value and returns one supported data
value plus a Go error. The wrapper snapshots data in both directions. It
does not hand raw JS values to Go, and does not borrow input typed arrays
from a binding that accepts callbacks: callback JavaScript could detach them.
Synchronous reentry into other addon calls is supported, subject to the
same class locks. If the JS callback throws, the original JS exception
reaches the caller even when Go returns another error; the immediate Go
callback error indicates failure but cannot consume that JavaScript exception.

A callback is scoped to its originating Go invocation and owning Node thread.
Retaining the Go function or sending it to a different goroutine cannot
extend that scope. Invalid invocations return a Go binding error with JS
code `ERR_GONAPI_CALLBACK_SCOPE` when propagated out of a binding, without
accessing the saved JavaScript frame. The generated C bridge guards access
with a unique thread-local token. While a nested binding is active, the
outer callback is temporarily out of scope even on the same thread. When
the nested binding returns, the original invocation regains its scope and
may call the callback again.
Callbacks cannot be returned as values, included in aggregate fields or used
from asynchronous bindings. A JavaScript Promise returned by a callback is
rejected as an invalid callback result, even for maps and optional records. For asynchronous events, prefer owned values
with an explicit cancellable pull model.

## Bounded event streams

The generic Go helper `napi.Stream[T]` is a bounded concurrency-safe FIFO
with `TrySend`, cancellable `Send` and `Next`, `Close` (drain), and `Abort`
(discard). It owns no Node handles, starts no goroutines, and does not retain
views. Producers must supply owned Go values or explicitly copy mutable
values before transferring them. It can safely use the implicit async
binding context to cancel a pull or blocked send.

The advanced example exposes independent reader and sender classes around
one queue. Distinct wrappers let a sender enqueue while a reader is blocked,
without disabling the native class locks. Its reusable JavaScript adapter, available in generated root packages
under the `./stream` export, implements AsyncIterator
with one outstanding pull, backpressure, signal cancellation and cleanup on
`return()` or early `for await` exit:

```js
import { Events } from 'advanced'
import { iterate } from 'advanced/stream' // use the installed package name
const reader = new Events(8)
const sender = reader.sender()
const events = iterate(reader)
try {
  sender.send('first')
  sender.send('second')
  sender.finish()
  for await (const event of events) {
    console.log(event)
  }
} finally {
  try { await events.return() } finally { sender.dispose() }
}
```

The adapter takes ownership of its reader and calls `stop()` then
`dispose()` at completion or cancellation. It is a versioned, dependency-free
package subpath with separate CommonJS and ESM TypeScript declarations.
CommonJS callers can use `require('advanced/stream')` inside an async function.
The adapter is
shipped by the root package even for a split native distribution and does
not load a native binary itself. If the iterator
is abandoned without returning or canceling, callers still own cleanup.
There is no background stream goroutine in the helper. A terminating Node
Worker cancels pending native reads and sends; application-owned producers
must independently honor their cancellation and close their streams. For
long-lived sessions use explicit lifetime and bounded memory, not garbage
collection alone.

After building the basic example into `dist`, run `node --test tests/properties.cjs` to check randomly generated string, record and view conversions. Set `GONAPI_TEST_SEED` to an integer from 1 through 4294967295 to repeat a sequence or exercise different inputs.

See [the advanced tests](../tests/advanced.cjs) for ownership, Unicode boundaries, wrong receivers, cancellation cleanup, panic handling and early goroutine exit.
