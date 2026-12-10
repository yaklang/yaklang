# SSA memory-analysis corpus

Cross-language memory samples for SSA memory modeling, alias analysis and the
lifetime queries. Each sample is parsed on its own.

## Naming

- `normal-*`: legal memory use. The expected result is no finding.
- `error-*`: memory error or unsafe use. The expected result is a finding, or a
  documented gap when the analyzer does not exist.
- LowIR files also carry `# kind: normal|error` in the header.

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

## Rule tests

Every language has one `memory_test.go` with a rule table. Each rule must
report its error samples and stay clean on the matching normal samples. The same
file also declares every file under `samples/` as either covered by a rule or a
documented gap, so a new sample cannot land untested.

| Language | Rules | Error samples | Normal samples |
| --- | --- | --- | --- |
| C | `uaf()`, `doubleFree()`, `oob()`, `uninitializedRead()` | UAF, free-through-alias, double-free, release-after-return, out-of-bounds read/write, guarded and symbolic OOB, uninitialized field and variable | matching normal samples |
| C++ | `uaf()`, `doubleFree()`, `memLeak()` | use-after-free, double delete, new/delete leak | all normal C++ samples |
| Go | `oob()` | out-of-bounds read/write | all normal Go samples |
| Java | `uninitializedRead()`, `oob()` | uninitialized read, out-of-bounds read | all normal Java samples |
| LowIR | `memLeak()`, `oob()`, `uaf()`, `doubleFree()` | heap leak, array OOB read/write, use-after-free, double free | matching normal samples |
| Rust | `uaf()` | use-after-drop, use-after-move | all normal Rust samples |

## Sample matrix

| Category | Languages | Test status |
| --- | --- | --- |
| Heap allocate/free, leak, double free, UAF | C | Covered by C rule |
| Fields, nested structs, unions, pointer arithmetic | C | Samples only; alias unit tests cover fields |
| Stack array, buffer, strings | C | Samples only |
| Out-of-bounds, reference count | C, Go, Java, LowIR | Constant-index OOB covered by `*<oob()>`; reference count is sample-only |
| Object members, escape, pointer identity | Go | Samples only; alias unit tests cover objects |
| Heap object, alias, nested fields, try-with-resources | Java | Samples only; Java uninitialized rule is covered |
| Resource leak, reference count | Java | Samples only |
| Move, borrow, drop, Box, struct array | Rust | Rust UAF rule plus sample-only cases |
| new/delete, RAII, vector, nested union | C++ | C++ UAF rule plus sample-only cases |
| Stack slots, GEP, call memory, phi, alias | LowIR | LowIR leak rule plus sample-only cases |

## LowIR metadata

Each `.lowir` file starts with `#` metadata lines. The loader strips them before
`lowirtext.Parse`, so the text form stays valid.

| Field | Meaning |
| --- | --- |
| `case` | Stable case name |
| `kind` | `normal` or `error`; matches the file prefix |
| `class` | `leak`, `double-free`, `uaf`, `oob`, `uninit` or `ok` |
| `expect` | `hit` for a finding, `clean` for no finding |
| `supported` | `semantic`, `structural` or `none` |
| `layout` | Optional field offsets |
| `note` | One-line description of the memory shape |

## Layout

- `c/`: C samples, `memory_test.go` (lifetime rules, field places, coverage).
- `cpp/`: C++ samples, `memory_test.go` (lifetime rules, coverage).
- `golang/`: Go samples, `memory_test.go` (bounds rule, coverage).
- `java/`: Java samples, `memory_test.go` (uninitialized and bounds rules, coverage).
- `rust/`: Rust samples, `memory_test.go` (UAF rule, coverage).
- `lowir/`: LowIR samples, `memory_test.go` (lifetime rules, place offsets, forward edges, coverage).
- `facts_test.go`: cross-language memory fact checks (deref facts for Java, Go and Python).
- `parse_helper.go`: sample loader, parser, rule runner and the sample-coverage guard. Package name is `memtest`.

Store and byte-layout unit tests live in
`common/yak/ssa/mem_fact_store_test.go`. The memory rules run against the
relational facts in `ir_mem_objects_v1`, `ir_mem_ops_v1` and
`ir_alias_edges_v1`.

## Known gaps

- `memLeak` is not asserted for C or C++ normal samples: on
  `normal-memory-leak.c` and `normal-two-allocations.c` the finding's use is the
  stored constant, not the leaking pointer.
- LowIR `error-heap-use-after-free.lowir` and `error-uninit-read.lowir` are not
  reported; both are recorded as gaps in the LowIR coverage table.
- Java has no leak or resource rule; `error-resource-leak.java` only produces
  heap-allocation facts.
- Reference counting is not modeled in C or Java (`error-refcount.*`).
- Database reload reads the relational memory tables. Old databases without
  those tables only recover `__HeapAlloc__` markers.
- Field offsets come from type or class member order; binary-recovered offsets
  are not written to the byte layout.
- Out-of-bounds checks only report when the index or pointer offset is a
  compile-time constant and the object capacity is known.
- Cross-procedure summaries cover direct parameter stores only. `memcpy`,
  indirect parameters and unknown calls do not define their destination.
- Go and Java do not emit `Phi` for simple if/else merges.
- LowIR call summaries cover direct parameter stores.

## Run

From the worktree root:

```sh
scripts/ssa-test.sh -count=1 ./common/yak/ssaapi/test/memory/...
```
