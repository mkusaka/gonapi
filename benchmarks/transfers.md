# Compare native transfers

Use two checkouts with different generator versions. Give both the **same**
`examples/advanced/advanced.go` containing `SetFirst`, `View` and `Doubles`.
Keep Go, Node, the C compiler and build flags fixed. From a directory with
sibling checkouts named `baseline` and `candidate`, build once per checkout.

```sh
(cd baseline && go run ./cmd/gonapi build -source ./examples/advanced -out ./dist-advanced)
(cd candidate && go run ./cmd/gonapi build -source ./examples/advanced -out ./dist-advanced)
node candidate/benchmarks/transfers.cjs baseline/dist-advanced candidate/dist-advanced 65536
```

Both arguments accept a package directory or a native module. The optional
byte count defaults to 65,536. Try 1,016 and 1,024 to exercise both sides of
the typed-array threshold. Each case uses a nonzero offset. Initial checks
verify output type, contents, input mutations and output independence.

- `setFirst` modifies owned bytes before returning a Buffer. Its second
  argument is a scalar, so the first argument can skip C staging.
- `view` modifies a borrowed byte view and returns a separate Uint8Array.
- `doubles` returns an independent Float64Array with the same byte count.

The harness alternates which implementation runs first, discards four
warmups and measures twelve paired batches per case. It reports median
batch cost per call with lower and upper quartiles, the ratio of medians
and the number of pairs favoring the candidate. A ratio above one favors
the candidate. Repeat in fresh processes on an idle host with both garbage
collectors enabled. Wide quartile intervals or unstable paired wins warrant
more measurements before making speed claims.
