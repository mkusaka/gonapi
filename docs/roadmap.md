# Delivery plan

A phase closes when its acceptance checks pass. Published releases and support claims require separate evidence.

| Phase | Deliverable | Acceptance |
| --- | --- | --- |
| P0 | Evaluate native call paths | Compare buffer, string and record prototypes |
| P1 | Architecture and repository | Go module, CI and test fixtures |
| P2 | Binding compiler | Load an importable package, generate native wrappers and declarations, invoke from Node |
| P3 | Conversion and performance | Exercise edge cases, allocations and repeatable performance comparisons |
| P4 | Developer tooling | Generate, build, diagnose, cache and select targets without handwritten C |
| P5 | Async and lifetime | Test promises, cancellation, classes and worker teardown |
| P6 | Distribution | Install and load packed artifacts on Linux x64/arm64, macOS arm64 and Windows x64 |
| P7 | Hardening | Sustained load, memory trends, compatibility and regression checks |
| P8 | Stable release | Review API, documentation, maintenance and reproducible release evidence |

## Progress

- P0 prototype comparison completed. The new implementation needs its own measurements.
- P1–P8 in development. Track remaining work as each path is exercised.
