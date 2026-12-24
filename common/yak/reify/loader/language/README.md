# Language layers

A language layer recognizes one language inside a container, recovers the
symbols it owns, and supplies the name and calling conventions that the
generic analysis needs. The layer never decodes instructions and never
registers a file format; the container loader hands it an artifact.

| Package | Language | Scope |
| --- | --- | --- |
| `c` | C | No name mangling. Detection and symbol recovery for C artifacts. |
| `cpp` | C++ | Itanium name demangling. Detection and class recovery grow here. |
| `rust` | Rust | Detection, both Rust symbol manglings, string and plugin models. |
| `golang` | Go | `pclntab` and `moduledata` parsing, function names, ABI facts. |
| `objc` | Objective-C | `__objc_*` Mach-O metadata, class/method/selector/msgSend recovery, method symbols. |
| `swift` | Swift | `__swift5_*` ABI metadata, types/fields/protocols/conformances, Swift symbol demangling. |

## References and provenance

The layers are maintained in this repository. The reference projects below
describe the formats and the algorithms; the code here is adapted to the
interfaces of this package and will keep changing with the analysis.

- **C++**: the Itanium C++ ABI, `https://itanium-cxx-abi.github.io/cxx-abi/`,
  and the reference demangler `github.com/ianlancetaylor/demangle`. The C++
  front end of that demangler is vendored under `cpp/internal/demangle` and
  adapted: the Rust front end is not included, the package is internal, and
  the entry points follow the rules of this layer. The vendored code keeps
  its BSD-3-Clause license in `cpp/internal/demangle/LICENSE`.
- **Rust**: RFC 2603, `rust-lang.github.io/rfcs/2603-rust-symbol-name-mangling-v0.html`,
  and `github.com/rust-lang/rustc-demangle`. The decoder in `rust` is written
  for this package; it is not a copy of the reference implementation.
- **Go**: the runtime `pclntab` and `moduledata` layouts in
  `github.com/golang/go/src/runtime`, plus `debug/gosym`.

## Adding a language

Implement `language.Language` in a new package: `Kind`, `Strings`, `Detect`
and `Recover`. Register the package in `language.go`. Keep the layer free of
container-specific code: it receives `*core.Artifact` and returns
`[]symbol.Symbol`. A layer that also supplies calling conventions can expose
them through the optional interfaces in this package. A layer with structured
metadata implements `RecoverWithDetail`, returning a `core.ReportDetail`
defined in its own package (for example `objc.Report` or `swift.Report`). The
detail owns both its JSON key (`ReportKey`) and its inspect text (`WriteText`);
callers do not switch on concrete language report types.
