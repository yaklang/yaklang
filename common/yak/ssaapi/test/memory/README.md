# SSA memory-analysis corpus

Memory samples for normal use and for memory errors. Each sample is parsed on its own, so a case stays independent. The corpus supports modeling work: tests assert what SSA keeps (allocation site, call, offset, member name, constant, phi count), not only that a rule reports nothing.

## Naming

- `normal-*`: legal memory use. The expected result is a clean analysis, and the test asserts the modeling facts that make the use legal.
- `error-*`: memory error or unsafe use. The expected result is a finding, or a documented gap when the analyzer does not exist.
- LowIR files also carry `# kind: normal|error` in the header; the metadata test enforces the prefix/kind match.

Counts:

| Language | Total | normal-* | error-* |
| --- | --- | --- | --- |
| C | 28 | 18 | 10 |
| C++ | 7 | 4 | 3 |
| Go | 11 | 9 | 2 |
| Java | 14 | 10 | 4 |
| Rust | 9 | 7 | 2 |
| LowIR | 33 | 25 | 8 |
| Total | 102 | 73 | 29 |

## Coverage matrix

Status: `Supported` = semantic assertion; `Structural` = representation assertion only; `Fixture` = source fixture, no frontend.

| Category | Language | Samples | Status | Assertion |
| --- | --- | --- | --- | --- |
| Heap allocate/free | C | `c/samples/normal-malloc-free.c` | Supported | `heapAlloc()`=1, `freeCall()`=1, `pointsTo()`=1, `memLeak()`=0, `uaf()`=0; `memset`/`memcpy` calls; field names `len`, `data`; size 16 |
| Heap leak | C | `c/samples/error-memory-leak.c`, `normal-memory-leak.c` | Supported | `memLeak()` hit / clean |
| Double free | C | `c/samples/error-double-free.c`, `normal-double-free.c` | Supported | `doubleFree()` hit / clean |
| Use after free | C | `c/samples/error-use-after-free.c`, `normal-use-after-free.c` | Supported | `uaf()` hit / clean |
| Release then return | C | `c/samples/error-release-after-return.c`, `normal-release-after-return.c` | Supported | `uaf()` hit / clean |
| Uninitialized read | C | `c/samples/error-uninitialized-read.c`, `normal-uninitialized-read.c` | Fixture | C lowers locals to zero values |
| Uninitialized member | C | `c/samples/error-uninitialized-member.c`, `normal-initialized-member.c` | Supported | member `y` starts uninitialized; read reports `uninitializedRead()` |
| Object members, layout, accesses | C | `c/samples/normal-struct-fields.c` | Supported | `Members` has `x`/`y`; offsets 0/8; store and load accesses; type layout |
| Pointer object layout | C | `c/samples/normal-struct-pointer.c` | Supported | pointer `@value` payload has `x`/`y`; offsets 0/8; both initialized |
| Escape facts | Go | `golang/samples/normal-escape.go` | Supported | returned object has `EscapeArg` |
| Out-of-bounds read/write | C | `c/samples/error-out-of-bounds-*.c`, `normal-out-of-bounds-*.c` | Fixture | No bounds model |
| Reference count | C | `c/samples/error-refcount.c`, `normal-refcount.c` | Fixture | No reference-count model |
| Stack array | C | `c/samples/normal-stack-array.c` | Structural | No heap calls; indices 0/2/3/4 survive as constants |
| Struct fields, nested struct, union | C | `c/samples/normal-struct-nested-union.c` | Structural | Member names `origin`, `size`, `id`, `x`, `y`, `tag`; nested `struct {struct, struct, any}` layout |
| Pointer alias | C | `c/samples/normal-alias-pointers.c` | Supported | `pointsTo()`=1; `aliases()`=1; leak/UAF clean |
| Distinct allocations | C | `c/samples/normal-two-allocations.c` | Supported | one object each; `aliases()`=0 |
| Free through alias | C | `c/samples/error-free-through-alias.c` | Supported | `q = p; free(p); *q` reports `uaf()` |
| Struct field alias | C | `c/samples/normal-struct-fields.c` | Supported | members `x`/`y` found; `aliases()`=0 |
| Array index alias | C | `c/samples/normal-stack-array.c` | Supported | indexes 0/3 are disjoint; `aliases()`=0 |
| Pointer arithmetic | C | `c/samples/normal-pointer-arith.c` | Structural | Element size 4 and last index 3 survive; leak/UAF clean |
| Strings and buffers | C | `c/samples/normal-buffer-strings.c` | Structural | `memset`/`strcpy`/`memcpy` calls; sizes 16 and 6 |
| Bounds index | Go | `golang/samples/error-out-of-bounds-*.go`, `normal-out-of-bounds-*.go` | Structural | Indexed constant 4 survives |
| Heap allocation | Go | `golang/samples/normal-heap-alloc.go` | Structural | `node` and `[]number` aggregates; `value`/`next` names; size 4 |
| Stack struct | Go | `golang/samples/normal-stack-struct.go` | Structural | `inner`/`outer` aggregates; `in`/`tag`/`a`/`b` names |
| Slice and matrix | Go | `golang/samples/normal-slice-bounds.go` | Structural | `[]number` and `[][]number` aggregates; indices 3 and length 4 |
| Slice alias | Go | `golang/samples/normal-alias-slices.go` | Structural | One `[]number` aggregate for both headers; value 5 |
| Pointer identity | Go | `golang/samples/normal-pointer-alias.go` | Supported | `n` points to one object; `p := n` aliases it |
| Distinct heap objects | Go | `golang/samples/normal-heap-alloc.go` | Supported | `head.next` found; `aliases(head, head.next)`=0 |
| Phi merge | Go | `golang/samples/normal-phi.go` | Structural | Cross-function `pick` call; `Phi` count 0 (gap) |
| Escape | Go | `golang/samples/normal-escape.go` | Structural | `box` aggregate; `makeBox` call |
| Heap object | Java | `java/samples/normal-heap-object.java` | Structural | `ClassBluePrint: Node`; two constructor calls; `value`/`next` names; no uninitialized read |
| Array and matrix | Java | `java/samples/normal-array-bounds.java` | Structural | `[]number` and `[][]number`; length 4 and index 3 |
| Alias | Java | `java/samples/normal-alias.java` | Supported | `first`/`second` point to one heap object; `aliases()`=1 |
| Distinct heap objects | Java | `java/samples/normal-heap-object.java` | Supported | `head.next` found; `aliases(head, head.next)`=0 |
| Nested fields | Java | `java/samples/normal-nested-fields.java` | Supported | members `inner`/`a`/`b`; `aliases(a,b)`=0 |
| Try-with-resources | Java | `java/samples/normal-try-with-resources.java` | Structural | Constructor, `read`, destructor calls; `close` name |
| Phi merge | Java | `java/samples/normal-phi.java` | Structural | Cross-function `pick` call; `Phi` count 0 (gap) |
| Uninitialized read | Java | `java/samples/error-uninitialized-read.java`, `normal-uninitialized-read.java` | Supported | `uninitializedRead()` hit / clean |
| Resource leak | Java | `java/samples/error-resource-leak.java`, `normal-resource-leak.java` | Fixture | No resource-state analyzer |
| Reference count | Java | `java/samples/error-refcount.java`, `normal-refcount.java` | Fixture | Netty fixtures only |
| new/delete | C++ | `cpp/samples/normal-new-delete.cpp`, `error-new-delete-leak.cpp` | Fixture | No C++ frontend; g++ compile check only |
| RAII | C++ | `cpp/samples/normal-raii-unique-ptr.cpp` | Fixture | No C++ frontend |
| Vector index | C++ | `cpp/samples/normal-vector-index.cpp` | Fixture | No C++ frontend |
| Nested union | C++ | `cpp/samples/normal-nested-union.cpp` | Fixture | No C++ frontend |
| delete then use / double delete | C++ | `cpp/samples/error-use-after-free.cpp`, `error-double-delete.cpp` | Fixture | No C++ frontend |
| Ownership move | Rust | `rust/samples/normal-ownership-move.rs`, `normal-ownership-move-basic.rs`, `error-ownership-move.rs` | Fixture | `rustc` E0382 for the error case; no Rust SSA frontend |
| Borrow | Rust | `rust/samples/normal-borrow.rs` | Fixture | No Rust frontend |
| Drop | Rust | `rust/samples/normal-drop.rs`, `normal-drop-use-after-drop.rs`, `error-drop-use-after-drop.rs` | Fixture | `rustc` E0382 for the error case |
| Struct array and Box | Rust | `rust/samples/normal-struct-array.rs`, `normal-box.rs` | Fixture | No Rust frontend |
| Stack alloca | LowIR | `lowir/samples/normal-alloca-load-store.lowir` | Structural | frame slot has `ObjectStack`; stored 17 survives; load resolves |
| GEP and bounds | LowIR | `lowir/samples/normal-gep-array.lowir` | Structural | Element size 4, last offset 12; both loads resolve |
| Call memory | LowIR | `lowir/samples/normal-call-memory.lowir` | Supported | `write_node` call with 1 arg; callee field stores are summarized onto the caller object; caller load resolves |
| Phi load | LowIR | `lowir/samples/normal-phi-load.lowir` | Structural | Branch values 1 and 2 survive; merge load has no phi |
| Alias | LowIR | `lowir/samples/normal-alias.lowir` | Supported | `p+0` points to the malloc object; value 33 survives; load resolves |
| Strings and buffers | LowIR | `lowir/samples/normal-string-buffer.lowir` | Structural | `memset`/`memcpy`/`strcpy` arities; sizes 16 and 6; destination load stays a marker |
| Nested struct | LowIR | `lowir/samples/normal-nested-struct.lowir` | Structural | Offsets 4/8/12; three adds; load resolves |
| Heap leak | LowIR | `lowir/samples/error-heap-leak.lowir` | Structural | One malloc, no free |
| Double free | LowIR | `lowir/samples/error-heap-double-free.lowir` | Structural | One malloc, two frees |
| Use after free / return | LowIR | `lowir/samples/error-heap-use-after-free.lowir`, `error-heap-return-after-free.lowir` | Structural | Free before load/return |
| Out-of-bounds | LowIR | `lowir/samples/error-array-oob-read.lowir`, `error-array-oob-write.lowir` | Structural | 16-byte allocation, byte offset 32 |
| Uninitialized read | LowIR | `lowir/samples/error-uninit-read.lowir` | Structural | Load marker from an unset stack slot |
| Cross-function free | LowIR | `lowir/samples/normal-cross-function-free.lowir`, `error-cross-function-free-missing.lowir` | Structural | Callee owns the free; no summary in the caller |

## LowIR metadata

Each `.lowir` file starts with `#` metadata lines. The loader strips them before `lowirtext.Parse`, so the text form stays valid.

| Field | Meaning |
| --- | --- |
| `case` | Stable case name |
| `kind` | `normal` or `error`; must match the file prefix |
| `class` | `leak`, `double-free`, `uaf`, `oob`, `uninit` or `ok` |
| `expect` | `hit` for a finding, `clean` for no finding |
| `supported` | `structural` or `none` |
| `layout` | Optional field offsets |
| `note` | One-line description of the memory shape |

## Layout

- `c/`: C samples and semantic tests for the lifetime engine.
- `cpp/`: C++ fixtures. No C++ frontend in this branch.
- `golang/`: Go normal-use and bounds samples.
- `java/`: Java object, array, alias, resource and uninitialized samples.
- `rust/`: move, borrow and drop fixtures. No Rust frontend.
- `lowir/`: machine-level fixtures in the Reify LowIR text format.
- `parse_helper.go`: sample loader, `Parse`, `Query`, and the `Facts` collector. Package name is `memtest`.
- `memory_samples_test.go`: error/normal pair inventory.
- `alias_store_test.go`: unit tests for `ssa/alias` and `ssa/memory` (fields, indexes, phi, reference, unknown).
- `*/alias_test.go`: AA tests for C, Go, Java and LowIR.

## Assertion policy

- Assert modeling facts: allocation and free sites, points-to and alias sets, call names and arity, member names, field offsets, array sizes, constants, phi count, load markers, escape facts when available.
- Do not turn a structural assertion into a detection claim. Rows marked `Structural` or `Fixture` are not detectors.
- Every semantic gap carries `TODO(模型)` in the test that documents it.

Known analyzer limitations found by the normal samples:

- `*<memLeak()>` full scan returns stored constants for `normal-alias-pointers.c` (values 11 and 12). The focus form `p as $p; $p<memLeak()>` is clean.
- An early `if (p == 0) return ...` after `malloc` makes `memLeak()` report the allocation. The normal heap sample avoids the early return.
- Returning a value loaded through a freed pointer (`return n` where `n = p->len`) makes `uaf()` report the return. The normal samples write the value back before `free` and return a constant.
- Go and Java do not emit `Phi` for simple if/else merges, so phi assertions stop at `Phi` count 0.
- `Make` keeps `Len=0` for Go slices, Java arrays and `[2][2]` matrices.
- LowIR call summaries cover direct parameter stores; `memcpy` and unknown calls do not define their destination.
- Memory and alias facts are process-local. A database reload recovers `__HeapAlloc__` markers but not alias edges, member values, or accesses.
- Field offsets come from `ObjectType` order or class members; binary-recovered layouts still need explicit offsets.

## Run

From the workspace root:

```sh
scripts/ssa-test.sh -count=1 ./common/yak/ssaapi/test/memory/...
```

Use one source file per case. Keep every error sample paired with a normal sample. For unsupported analyses, keep the gap explicit and do not add a syntax-only assertion that looks like a semantic finding.