# SSA memory-analysis corpus

This directory keeps small positive and negative source samples for memory and resource-lifetime analysis.

## Current executable coverage

| Issue | Samples | Assertion status |
|---|---|---|
| Memory leak | `c/samples/memory-leak-*` | C `memLeak()` positive and negative |
| Double free | `c/samples/double-free-*` | C `doubleFree()` positive and negative |
| Use after free | `c/samples/use-after-free-*` | C `uaf(kind="uaf")` positive and negative |
| Release then return | `c/samples/release-after-return-*` | C UAF query positive and negative |
| Uninitialized read | `java/samples/uninitialized-read-*` | `uninitializedRead()` positive and negative for explicit `UndefinedValueValid` |
| Bounds read/write | C, Go, and Java samples | Tests confirm indexed constants survive SSA/SyntaxFlow. They do not yet classify bounds violations. |
| Ownership move/drop | `rust/samples/ownership-*`, `rust/samples/drop-*` | Fixtures only. Rust frontend is not registered. |
| Reference count | C and Java samples | Fixtures only. No reference-count model exists. |
| Java resource close | `java/samples/resource-leak-*` | Fixtures only. Resource leaks are not equivalent to GC heap leaks. |

“Positive” and “negative” describe the source semantics in the sample names. A fixture-only row is not an analyzer assertion. Do not interpret its presence as supported detection.

The Java uninitialized-read positive sample declares a local variable and reads it before an assignment. The test checks this frontend's parser and SSA behavior. It does not check whether the source passes a Java compiler.

## Layout

- `c/`: C samples and semantic tests for the existing lifetime engine.
- `cpp/`: placeholder only. Add samples after the C++ frontend branch is merged.
- `golang/`: Go bounds samples and frontend/SyntaxFlow representation tests.
- `java/`: Java uninitialized-read and bounds samples.
- `rust/`: move/drop samples. The Rust frontend is not available in this branch.
- `parse_helper.go`: shared sample loader and SyntaxFlow assertions.

## Run

From the workspace root:

```sh
scripts/ssa-test.sh -count=1 ./common/yak/ssaapi/test/memory/...
```

Use one source file per case. Keep each positive paired with a safe negative. Tests must assert a positive finding and an empty result for the paired safe case when the relevant analysis exists. For unsupported analyses, keep the gap explicit and do not add a syntax-only assertion that looks like a semantic finding.
