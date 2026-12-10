# C++ memory samples

C++ fixtures cover legal and unsafe memory use. The C++ frontend parses these files. `rule_test.go` requires UAF hits on the error samples and no hits on all normal samples.

## normal/

- `normal-new-delete.cpp`: `new`/`delete` on a linked struct.
- `normal-raii-unique-ptr.cpp`: `std::unique_ptr` scope release.
- `normal-vector-index.cpp`: `std::vector` first and last element access.
- `normal-nested-union.cpp`: nested struct and union fields on the stack.

## error/

- `error-new-delete-leak.cpp`: `new` without `delete`.
- `error-use-after-free.cpp`: read a field after `delete`.
- `error-double-delete.cpp`: two `delete` calls on one pointer.

The fixtures are checked with `g++ -std=c++17 -fsyntax-only` during review. Do not add a C++ grammar or parser dependency here before the C++ frontend branch is merged.