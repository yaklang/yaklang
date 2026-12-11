// Package pickle generates Python pickle byte streams for exploiting
// unauthenticated pickle.loads sinks.
//
// Portions are ported from vulncheck-oss/go-exploit (Apache-2.0); see
// ../NOTICE.md for attribution.
//
// Two layers: low-level opcode emitters in opcodes.go (named after
// CPython's Lib/pickle.py), and Fragment composition in fragments.go
// where every primitive returns a Fragment that pushes one value onto
// the unpickler stack. Dump wraps a top-level Fragment with PROTO +
// STOP. Disassemble walks a stream back into named opcodes.
//
//		p := pickle.NewProvider()
//		payload, err := p.Generate(chain, &gadget.Request{Cmd: cmd})
//	 --- or compose a stream from the public primitives ---
//	 arg, ok := pickle.Str(cmd)
//	 if ok {
//	   payload := pickle.Dump(pickle.Call(module, attr, arg))
//	 }
//
// Dump and the Fragment composition API target protocol 2: universally
// supported across Python 2.3+ and 3.x, deterministic output, no
// protocol-4-only opcodes needed for the canonical RCE gadgets. The
// low-level opcode emitters and Disassemble cover protocol 0..4 so
// callers that need a higher-protocol opcode can compose it manually
// (Python's pickle.loads accepts opcodes from a higher protocol than
// the PROTO header declares).
//
// Never call pickle.loads on the output of this package on your own
// host; the gadgets are RCE primitives. Use Disassemble to inspect.
package pickle

// Protocol is the pickle wire protocol version Dump writes as the
// PROTO header. Low-level opcode emitters in opcodes.go expose
// protocol 0..4 opcodes independent of this constant.
const Protocol byte = 2
