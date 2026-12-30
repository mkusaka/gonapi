# Verification

The proof checks the production identifier classifier and the allocation guard
that the generator embeds into each addon's Go wrapper. The script stages the
two sources in one package, adding only a package clause to the wrapper fragment.
Gobra runs with overflow checking enabled. The v26.09 image is pinned by digest.

Run from the repository root:

```sh
bash verification/prove.sh
python3 verification/mutate.py
FUZZ_SECONDS=15 bash verification/fuzz.sh
go test -race ./...
```

The proof script uses Docker by default. Alternatively set GOBRA_JAR and Z3_EXE
to absolute file names for a local Gobra and Z3 installation. No solver is needed
to build or use gonapi.

## Scope

- For each possible byte, the first identifier character belongs to ASCII
  letters, dollar sign or underscore. Later characters may additionally be
  decimal digits. Both predicates exclude NUL and non-ASCII bytes. Reserved
  words and complete strings are tested separately in the compiler.
- A successful allocation size is exactly the product of a nonnegative count
  and a positive width and fits in a signed 32-bit byte count. Rejected input
  returns a zero size and a false status. The proof uses Gobra's 64-bit int mode.
- These contracts do not establish memory safety of C pointers, V8 lifetimes,
  concurrent cleanup or any external runtime. Those require integration tests.

## Regression checks

The mutation runner creates a disposable module for the exact two sources,
executes the unmodified tests, then changes one expression at a time. A mutant
counts as killed only when the selected test fails. A stale search pattern,
surviving change or compilation failure fails the run. The score covers this
curated mutant set only.

The byte classifier is checked exhaustively. A deterministic property test
compares size calculations to arbitrary-precision arithmetic, including inputs
near the legal allocation limit. Set FUZZ_SECONDS when running the mutation
runner to fuzz the same oracle. The compiler also compares its complete
identifier parser with a regular expression and round-trips parsed directives.
Each CI run has a short fuzz budget. Scheduled runs use a longer budget.

The native matrix loads real addons on each runner. Benchmarks are diagnostic
because shared runners introduce timing variance. Compare repeated samples
on a fixed host before changing performance-sensitive code.
