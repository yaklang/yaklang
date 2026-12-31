package core

// LowIR is the machine-level program representation. It is a concrete value,
// not an interface: every parser produces the same Function, Block and
// Instruction shapes. Function IDs are local to one LowIR; block and value IDs
// are local to one Function. Zero denotes an absent ID. Values have single
// definitions. Registers and memory remain explicit effects rather than
// implicit mutable SSA values.
type LowIR struct {
	Target Target `json:"target"`
	// Frame describes the call frame of the target architecture. A parser fills
	// it so a pass can name the stack and frame registers without matching
	// architecture-specific spellings.
	Frame FrameModel `json:"frame,omitempty"`
	// Registers describes register naming and the argument and return
	// registers of the target ABI.
	Registers RegisterModel `json:"registers,omitempty"`
	// Canary describes how the target reads its stack-protector guard. A lifter
	// that recognizes the read emits the neutral canary intrinsic, so the canary
	// pass stays architecture-neutral.
	Canary    CanaryModel `json:"canary,omitempty"`
	Functions []Function  `json:"functions"`
	// ClassBases records the C++ subobject evidence a class-scope lift
	// discovered, keyed by derived class. A binary without RTTI has no
	// typeinfo, so the constructor calls are the only base-class evidence; the
	// recovery reads this map when the image resolver returns nothing.
	ClassBases map[string][]ClassBase `json:"class_bases,omitempty"`

	// Cached high-water IDs maintained incrementally during merges to avoid
	// O(K^2 * M) full rescans across already-merged functions.
	MaxFunctionID FunctionID `json:"-"`
	MaxBlockID    BlockID    `json:"-"`
	MaxValueID    ValueID    `json:"-"`
}

// ClassBase is one direct base class of a C++ class and the byte offset of
// its subobject inside the derived object.
type ClassBase struct {
	Class  string `json:"class"`
	Offset int64  `json:"offset"`
}

// Function is one decoded unit. Address is its entry address. The current
// parsers create one function for each ParseRequest region.
type Function struct {
	ID       FunctionID     `json:"id"`
	Name     string         `json:"name,omitempty"`
	Address  uint64         `json:"address"`
	Size     uint64         `json:"size,omitempty"`
	Boundary BoundarySource `json:"boundary,omitempty"`
	// MachineInstructions counts the decoded instructions before lifting. It
	// stays with the body when caller/callee expansion merges separate parses.
	MachineInstructions int `json:"machine_instructions,omitempty"`
	// Facts overrides the architecture defaults for this function only. A
	// compiler ABI must not change the conventions of foreign functions.
	Facts        *ArchFacts        `json:"facts,omitempty"`
	FrameRemoved bool              `json:"frame_removed,omitempty"`
	FrameCleanup bool              `json:"frame_cleanup,omitempty"`
	FrameKept    bool              `json:"frame_kept,omitempty"`
	Exceptions   []ExceptionRegion `json:"exceptions,omitempty"`
	Blocks       []Block           `json:"blocks"`
}

// ExceptionAction describes one C++ Itanium ABI action record (catch type or cleanup).
type ExceptionAction struct {
	TypeFilter  int64  `json:"type_filter"`
	TypeAddress uint64 `json:"type_address,omitempty"`
	TypeName    string `json:"type_name,omitempty"`
	IsCleanup   bool   `json:"is_cleanup,omitempty"`
	IsCatchAll  bool   `json:"is_catch_all,omitempty"`
}

// ExceptionRegion maps a protected call-site address range [Start, End) to its
// landing pad address and ordered catch/cleanup actions from .gcc_except_table.
type ExceptionRegion struct {
	Start      uint64            `json:"start"`
	End        uint64            `json:"end"`
	LandingPad uint64            `json:"landing_pad"`
	Actions    []ExceptionAction `json:"actions,omitempty"`
}

// Block contains ordered operations and ends in a control-transfer operation.
// Targets on that operation identify known successors within the same function.
type Block struct {
	ID           BlockID       `json:"id"`
	Address      uint64        `json:"address"`
	Instructions []Instruction `json:"instructions"`
}

type FunctionID uint64
type BlockID uint64
type ValueID uint64

// InstructionID identifies one decoded LowIR instruction inside its function.
// It is assigned from the function entry in block order and never changes when
// later passes remove or reorder instructions.
type InstructionID uint64

// Instruction is a normalized operation. Targets describes control targets, or
// Phi predecessors in operand order. Effects and instruction order must be
// preserved unless a transformation proves a change valid.
type Instruction struct {
	// ID is stable for one function: a fixed decode produces the same IDs in the
	// same order. It is zero for synthetic instructions a pass creates.
	ID       InstructionID `json:"id,omitempty"`
	Kind     Opcode        `json:"kind"`
	Operands []Operand     `json:"operands,omitempty"`
	Results  []Value       `json:"results,omitempty"`
	Targets  []BlockID     `json:"targets,omitempty"`
	// BranchSlots carries explicit ordered (taken, fallthrough) destinations for
	// conditional OpBranch instructions so external and unresolved arms keep
	// their exact slot polarity across passes, cold-fragment merging, and SSA.
	BranchSlots []BranchSlot `json:"branch_slots,omitempty"`
	Effects     Effect       `json:"effects,omitempty"`
	Variadic    bool         `json:"variadic,omitempty"`
	Address     uint64       `json:"address"`
	// Size is the encoded width of the machine instruction at Address. One
	// machine instruction can lift to several LowIR instructions; each carries
	// the same size and bytes. Size is zero for synthetic instructions.
	Size uint32 `json:"size,omitempty"`
	// FileOffset is the offset of Address in the input image. It is filled for
	// file-backed instructions only.
	FileOffset uint64 `json:"file_offset,omitempty"`
	// Bytes is a copy of the encoded machine instruction. It is empty when the
	// instruction was synthesized by a pass.
	Bytes []byte `json:"bytes,omitempty"`
}

type Opcode string

const (
	OpConstant      Opcode = "constant"
	OpCopy          Opcode = "copy"
	OpPhi           Opcode = "phi"
	OpSelect        Opcode = "select"
	OpNop           Opcode = "nop"
	OpReadRegister  Opcode = "read_register"
	OpWriteRegister Opcode = "write_register"
	OpLoad          Opcode = "load"
	OpStore         Opcode = "store"
	OpAdd           Opcode = "add"
	OpSub           Opcode = "sub"
	OpMul           Opcode = "mul"
	OpUDiv          Opcode = "udiv"
	OpSDiv          Opcode = "sdiv"
	OpMod           Opcode = "mod"
	OpNeg           Opcode = "neg"
	OpNot           Opcode = "not"
	OpAnd           Opcode = "and"
	OpOr            Opcode = "or"
	OpXor           Opcode = "xor"
	OpShl           Opcode = "shl"
	OpLShr          Opcode = "lshr"
	OpAShr          Opcode = "ashr"
	OpEqual         Opcode = "eq"
	OpULess         Opcode = "ult"
	OpSLess         Opcode = "slt"
	OpZeroExtend    Opcode = "zext"
	OpSignExtend    Opcode = "sext"
	OpTruncate      Opcode = "trunc"
	OpCall          Opcode = "call"
	OpIntrinsic     Opcode = "intrinsic"
	OpJump          Opcode = "jump"
	OpBranch        Opcode = "branch"
	OpSwitch        Opcode = "switch"
	OpReturn        Opcode = "return"
	OpTrap          Opcode = "trap"
)

type TypeKind string

const (
	TypeInteger TypeKind = "integer"
	TypeFloat   TypeKind = "float"
	TypePointer TypeKind = "pointer"
	TypeOpaque  TypeKind = "opaque"
)

// ValueType retains machine precision. Integer signedness belongs to operations
// (for example SDiv/UDiv), not to every bit pattern.
type ValueType struct {
	Kind TypeKind `json:"kind"`
	Bits uint16   `json:"bits"`
}

type Value struct {
	ID   ValueID   `json:"id"`
	Type ValueType `json:"type"`
}

type OperandKind string

const (
	OperandValue    OperandKind = "value"
	OperandConstant OperandKind = "constant"
	OperandRegister OperandKind = "register"
	OperandSymbol   OperandKind = "symbol"
)

// Operand is a tagged payload. Value is used by OperandValue; Literal contains
// little-endian bits for OperandConstant; Name identifies a register or symbol.
// Literal encoding is independent of the target's memory byte order.
type Operand struct {
	Kind    OperandKind `json:"kind"`
	Type    ValueType   `json:"type"`
	Value   ValueID     `json:"value,omitempty"`
	Literal []byte      `json:"literal,omitempty"`
	Name    string      `json:"name,omitempty"`
}

type Effect uint32

const (
	EffectNone          Effect = 0
	EffectReadMemory    Effect = 1 << 0
	EffectWriteMemory   Effect = 1 << 1
	EffectReadRegister  Effect = 1 << 2
	EffectWriteRegister Effect = 1 << 3
	EffectCall          Effect = 1 << 4
	EffectMayTrap       Effect = 1 << 5
	EffectVolatile      Effect = 1 << 6
	EffectAtomic        Effect = 1 << 7
	EffectUnknown       Effect = 1 << 8
	EffectFrameRestore  Effect = 1 << 9
)
