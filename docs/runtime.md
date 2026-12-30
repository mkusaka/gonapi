# Native runtime

The compiler resolves the public API once. It uses the same signatures for the TypeScript declarations and the native glue. A generated Go main package imports the application and a generated C translation unit registers Node-API callbacks. Only the native build needs a C compiler. Consumers of a packaged binary need a matching platform, architecture, libc (where applicable) and Node-API version.

The runtime targets **64-bit platforms and Node-API 8**. It looks up the host's Node-API symbols once per loaded library and publishes the function table atomically. Each Node environment has its own asynchronous dispatcher. A purely synchronous package omits the dispatcher, and a package without classes omits the instance registry callbacks.

## One call

1. Generated C reads positional arguments and validates their types and ranges. It packs numbers, lengths and pointers into a C-owned frame. Nested records, maps and arrays have generated codecs. No JSON serialization or Go reflection is required.
2. A generated Go entry point calls the target using its concrete Go signature. The entry point copies data where the target may retain it. Only synchronous, explicitly borrowed views may point into JavaScript memory.
3. C constructs the JavaScript result or throws an exception and releases the frame. Most calls need one C-to-Go entry. Larger values may also use synchronous Go-to-C helpers to avoid staging copies.

The synchronous frame includes a 1 KiB scratch area. Offsets are multiples of eight. The allocator checks byte counts before multiplication and chains overflow blocks to the frame. Empty values use a non-dereferenced address. The byte limit applies to each allocation, not to total memory or CPU per request. Caller-side size limits are advisable for untrusted payloads. Deep collections can allocate much more memory than their wire representation.

## Ownership

| Go type | Input | Output |
| --- | --- | --- |
| `string` | Go-owned UTF-8, with explicit lengths, including NUL | JavaScript string |
| `[]byte` | Independent Go copy, including for a Buffer | Independent Node Buffer |
| `napi.BufferView` or a typed array in `napi` | Eligible for borrowing as the final direct synchronous argument | Independent JavaScript typed array |
| Structs, slices, arrays, pointers and string-keyed maps | Decoded by value, with owned nested data | Newly constructed JavaScript values |
| Class instance | Reference to a typed Go instance | Constructor returns a wrapped JavaScript object |

A borrowed view is valid **only during the synchronous call**. Treat it as read-only unless intentional in-place mutation is part of your API. Copy it before retaining it, storing it in an instance or passing it to a goroutine. Avoid concurrently modifying the backing storage through another worker. A returned slice is copied even if it aliases the input view. To return a Node Buffer while borrowing the input, see `CopyView` in [the basic example](../examples/basic/basic.go).

Earlier typed views, nested fields and variadic views are snapshotted because accessing a later property may invoke JavaScript and detach or replace the backing storage. A direct synchronous `[]byte` argument needs only its Go copy when all following arguments are numeric or Boolean. These readers do not coerce inputs or invoke JavaScript getters. A later record or collection still requires an earlier snapshot. Async inputs are snapshotted before returning to JavaScript. Application code still owns synchronization for Go data shared across calls.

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

For a direct synchronous string result, the generator can reuse an input JavaScript string if the output has the same Go data pointer and length as the selected large input. It declines reuse when the UTF-8 result contains U+FFFD. This preserves the normal conversion of unmatched UTF-16 surrogates, at the cost of missing some reuse opportunities for genuine replacement characters.

Large synchronous strings, Buffers and typed arrays can be copied directly into Node from Go during the callback. For a typed array the destination is a fresh Node-owned ArrayBuffer, including when the function returns a borrowed input slice. The helper never retains the Go pointer. The current threshold is 1,024 bytes. Smaller results normally stay in the C arena. The threshold is a tuning choice. It is not a guarantee of a speedup on a given application, runtime or machine. Benchmark both owned and borrowed inputs and include allocation and GC cost.

## Asynchronous calls and shutdown

An exported function whose first parameter is `context.Context` runs on a Go goroutine. The native entry point snapshots the arguments, registers a cancellable request, creates a Promise and starts the goroutine. Validation and setup can throw synchronously before a Promise is returned. Application errors and panics during the asynchronous operation reject its Promise.

Each addon instance limits outstanding operations to 4,096 per environment, counting completed requests until delivery. Exceeding the limit throws synchronously with `too many pending calls`. The dispatcher references its Node thread-safe function while requests are pending and unreferences it when idle. A single notification can drain multiple completed frames. Workers only enqueue C-owned frames and notify the event loop. The event loop removes cancellation listeners, converts results and settles Promises. An exception thrown by a custom signal during listener removal rejects that call. No Go pointer is retained by C.

A Node-API deferred has no standalone disposal operation. A terminating Worker can lose permission to execute JavaScript before its requests complete. To avoid keeping unresolved deferreds alive, the addon captures `Promise.withResolvers` when loaded, with a constructor fallback for hosts without that function. Each environment tracks deletable references to its resolver functions, signal and listener independently of Go worker frames. Cleanup releases outstanding references without executing user JavaScript.

Non-variadic asynchronous calls accept an optional final `{ signal }` argument. An already aborted signal skips application execution. Later aborts cancel the context cooperatively. When the worker observes cancellation on normal return, it rejects the Promise with an Error whose `name` is `AbortError` and whose `code` is `ABORT_ERR`. The runtime does not forward the signal’s custom reason. Cancellation cannot interrupt an operation that ignores the context. Once the worker has finished, a later abort cannot change its queued result, even if the Promise is still pending. A panic or goroutine exit follows its own error path. Avoid relying on cancellation to roll back side effects.

Environment cleanup cancels outstanding contexts, removes live cancellation tokens and frees queued frames under the dispatcher mutex. A worker that finishes after closure frees its own frame without notifying the closed environment. In-flight work can outlive a Node Worker, so the shared library stays loaded for the process lifetime. Replacing an addon binary requires restarting the process.

## Classes and failure boundaries

A constructor creates a Go handle and wraps it with a class-specific Node-API type tag. The tag includes an identity local to the loaded library. Methods check the tag before unwrapping. An async method resolves its Go reference before the JavaScript call returns so the wrapper can be collected safely while the method runs. The JavaScript finalizer releases the handle.

A method takes a nonblocking lock per instance. An overlapping call can fail with `instance is busy`. Await each call when ordering matters. The lock does not protect data shared with unrelated objects or background goroutines.

Go errors are reported using the error message supplied by the application. Keep secrets and local paths out of those messages. A recovered callback panic reports a generic error without panic details or a stack trace. An asynchronous callback that calls `runtime.Goexit` rejects with `Go callback exited`. Never call `runtime.Goexit` on a synchronous callback thread. Panics in separate application goroutines, process exits and fatal runtime errors are outside the callback recovery boundary.

After building the basic example into `dist`, run `node --test tests/properties.cjs` to check randomly generated string, record and view conversions. Set `GONAPI_TEST_SEED` to an integer from 1 through 4294967295 to repeat a sequence or exercise different inputs.

See [the advanced tests](../tests/advanced.cjs) for ownership, Unicode boundaries, wrong receivers, cancellation cleanup, panic handling and early goroutine exit.
