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

Every language with a frontend has one rule test. The rule must report the
error samples and stay clean on the normal samples.

| Language | Rule | Error samples | Normal samples |
| --- | --- | --- | --- |
| C | `*<uaf()>` | UAF, free-through-alias, double-free, release-after-return | matching normal samples |
| Go | constant index `4` | out-of-bounds read/write | matching normal samples |
| Java | `*<uninitializedRead()>` | uninitialized read | normal uninitialized read |
| LowIR | `*<memLeak()>` | heap leak | heap object released before exit |
| C++ | `*<uaf()>` | use-after-free, double delete | all normal C++ samples |
| Rust | `*<uaf()>` | use-after-drop, use-after-move | all normal Rust samples |

## Sample matrix

| Category | Languages | Test status |
| --- | --- | --- |
| Heap allocate/free, leak, double free, UAF | C | Covered by C rule |
| Fields, nested structs, unions, pointer arithmetic | C | Samples only; alias unit tests cover fields |
| Stack array, buffer, strings | C | Samples only |
| Out-of-bounds, reference count | C, Go, Java | Samples only; no full bounds/refcount analyzer |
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

- `c/`: C samples and one lifetime rule test.
- `cpp/`: C++ samples and one UAF rule test.
- `golang/`: Go samples and one bounds-index rule test.
- `java/`: Java samples and one uninitialized-read rule test.
- `rust/`: Rust samples and one UAF rule test.
- `lowir/`: LowIR samples and one leak rule test.
- `parse_helper.go`: sample loader, parser, and rule runner. Package name is `memtest`.

Alias unit tests live in `common/yak/ssa/alias/store_test.go`.

## Known gaps

- Database reload restores the JSON snapshots stored in `ir_programs`
  (`memory_facts`, `alias_facts`). Old databases without snapshots only recover
  `__HeapAlloc__` markers.
- Field offsets come from type or class member order; binary-recovered offsets
  are not written to `memory.Layout`.
- Cross-procedure summaries cover direct parameter stores only. `memcpy`,
  indirect parameters and unknown calls do not define their destination.
- Go and Java do not emit `Phi` for simple if/else merges.
- Go out-of-bounds tests assert that the indexed constant survives; the
  bounds analyzer is not implemented.
- LowIR call summaries cover direct parameter stores.

## Run

From the worktree root:

```sh
scripts/ssa-test.sh -count=1 ./common/yak/ssaapi/test/memory/...
```
