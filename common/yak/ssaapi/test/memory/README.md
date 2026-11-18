# SSA memory-analysis corpus

Small positive and negative samples for memory and resource-lifetime analysis. Each language directory keeps one source file per case; `lowir/` keeps machine-level fixtures in the Reify LowIR text format.

## Coverage index

“Supported” means the test asserts the analyzer result. “Structural” means the test only asserts the representation the current SSA keeps. “Fixture” means the sample is not run through an analyzer.

| Category | Language | Samples | Status | Assertion |
| --- | --- | --- | --- | --- |
| Memory leak | C | `c/samples/memory-leak-*.c` | Supported | `memLeak()` positive and negative |
| Double free | C | `c/samples/double-free-*.c` | Supported | `doubleFree()` positive and negative |
| Use after free | C | `c/samples/use-after-free-*.c` | Supported | `uaf()` positive and negative |
| Release then return | C | `c/samples/release-after-return-*.c` | Supported | `uaf()` positive and negative |
| Uninitialized read | C | `c/samples/uninitialized-read-*.c` | Fixture | C lowers locals to zero values; no explicit undefined marker |
| Out-of-bounds read | C | `c/samples/out-of-bounds-read-*.c` | Fixture | No bounds model |
| Out-of-bounds write | C | `c/samples/out-of-bounds-write-*.c` | Fixture | No bounds model |
| Reference count | C | `c/samples/refcount-error-*.c` | Fixture | No reference-count model |
| Out-of-bounds read | Go | `golang/samples/out-of-bounds-read-*.go` | Structural | Indexed constant survives SSA |
| Out-of-bounds write | Go | `golang/samples/out-of-bounds-write-*.go` | Structural | Indexed constant survives SSA |
| Uninitialized read | Java | `java/samples/uninitialized-read-*.java` | Supported | `uninitializedRead()` positive and negative |
| Out-of-bounds read | Java | `java/samples/out-of-bounds-read-*.java` | Structural | Indexed constant survives SSA |
| Reference count | Java | `java/samples/refcount-error-*.java` | Fixture | Netty `ReferenceCountUtil` fixtures |
| Resource close | Java | `java/samples/resource-leak-*.java` | Fixture | Try-with-resources fixtures |
| Ownership move | Rust | `rust/samples/ownership-move-*.rs` | Fixture | `rustc` rejects the positive sample with E0382; no Rust SSA frontend |
| Drop then use | Rust | `rust/samples/drop-use-after-drop-*.rs` | Fixture | Same as above |
| Struct field read/write | LowIR | `lowir/samples/struct-field-read-write.lowir` | Structural | Offsets and load marker survive conversion |
| Struct pointer pass | LowIR | `lowir/samples/struct-pointer-pass.lowir` | Structural | Call and callee offset survive |
| Struct address-of-local | LowIR | `lowir/samples/struct-local-address.lowir` | Structural | Stack-slot address arithmetic survives |
| Array index read | LowIR | `lowir/samples/array-index-read.lowir` | Structural | Index scale and load marker survive |
| Array index write | LowIR | `lowir/samples/array-index-write.lowir` | Structural | Index scale survives; store is a variable assignment |
| Pointer arithmetic | LowIR | `lowir/samples/array-pointer-arith.lowir` | Structural | `p+1` keeps the 4-byte step |
| Multidimensional array | LowIR | `lowir/samples/array-multidim.lowir` | Structural | Row stride and cell size survive |
| Heap allocate/free | LowIR | `lowir/samples/heap-malloc-free.lowir` | Structural | One malloc, one free |
| Memory leak | LowIR | `lowir/samples/heap-leak.lowir` | Structural | One malloc, no free |
| Memory leak | LowIR | `lowir/samples/heap-leak-negative.lowir` | Structural | One malloc, one free |
| Double free | LowIR | `lowir/samples/heap-double-free.lowir` | Structural | One malloc, two frees |
| Double free | LowIR | `lowir/samples/heap-double-free-negative.lowir` | Structural | One malloc, one free |
| Use after free | LowIR | `lowir/samples/heap-use-after-free.lowir` | Structural | Free followed by load |
| Use after free | LowIR | `lowir/samples/heap-use-after-free-negative.lowir` | Structural | Load before free |
| Release then return | LowIR | `lowir/samples/heap-return-after-free.lowir` | Structural | Freed pointer returned |
| Release then return | LowIR | `lowir/samples/heap-return-after-free-negative.lowir` | Structural | Scalar loaded before free is returned |
| C++ new/delete | LowIR | `lowir/samples/heap-new-delete.lowir` | Structural | Mangled `_Znwm`/`_ZdlPv` calls |
| Out-of-bounds read | LowIR | `lowir/samples/array-oob-read.lowir` | Structural | 16-byte allocation and byte offset 32 survive |
| Out-of-bounds write | LowIR | `lowir/samples/array-oob-write.lowir` | Structural | Same as above |
| In-bounds access | LowIR | `lowir/samples/array-oob-negative.lowir` | Structural | 16-byte allocation and byte offset 8 survive |
| Uninitialized read | LowIR | `lowir/samples/uninit-read.lowir` | Structural | Load marker survives; no store-before-load check |
| Initialized read | LowIR | `lowir/samples/uninit-read-negative.lowir` | Structural | Store resolves the load; no initialization proof |
| Struct array | LowIR | `lowir/samples/struct-array.lowir` | Structural | Element size 16 and allocation size 48 survive |
| Pointer array | LowIR | `lowir/samples/pointer-array.lowir` | Structural | Two allocations and two frees survive |
| Cross-function free | LowIR | `lowir/samples/cross-function-free.lowir` | Structural | Callee owns the free call |
| Cross-function leak | LowIR | `lowir/samples/cross-function-free-missing.lowir` | Structural | No free in either function |

## LowIR samples

Each `.lowir` file starts with `#` metadata lines. The loader strips them before `lowirtext.Parse`, so the text form stays valid.

| Field | Meaning |
| --- | --- |
| `case` | Stable case name |
| `class` | `leak`, `double-free`, `uaf`, `oob`, `uninit` or `ok` |
| `expect` | `hit` for a finding, `clean` for no finding |
| `supported` | `structural` or `none` |
| `layout` | Optional field offsets used by the case |
| `note` | One-line description of the memory shape |

The current converter has no memory SSA, field projection, bounds check or free effect. The tests assert call names, call arity, constants, add/multiply counts and `load:` markers, and every semantic expectation carries a `TODO(模型)` note. Do not read a structural assertion as detection.

## Layout

- `c/`: C samples and semantic tests for the existing lifetime engine.
- `cpp/`: placeholder only. Add samples after the C++ frontend branch is merged.
- `golang/`: Go bounds samples and representation tests.
- `java/`: Java uninitialized-read, bounds and resource samples.
- `rust/`: move/drop samples. The Rust frontend is not available in this branch.
- `lowir/`: machine-level fixtures in the Reify LowIR text format.
- `parse_helper.go`: shared sample loader and SyntaxFlow assertions.

## Run

From the workspace root:

```sh
scripts/ssa-test.sh -count=1 ./common/yak/ssaapi/test/memory/...
```

Use one source file per case. Keep each positive paired with a safe negative. Tests must assert a positive finding and an empty result for the paired safe case when the relevant analysis exists. For unsupported analyses, keep the gap explicit and do not add a syntax-only assertion that looks like a semantic finding.