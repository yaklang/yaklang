package core

// InstructionLocation is the machine-level origin of one rendered source line.
// Bytes is the encoded instruction exactly as it appears in the input image.
type InstructionLocation struct {
	ID         InstructionID `json:"id"`
	Address    uint64        `json:"address"`
	Size       uint32        `json:"size,omitempty"`
	FileOffset uint64        `json:"file_offset,omitempty"`
	Bytes      []byte        `json:"bytes,omitempty"`
}

// SourceMapLine maps one rendered source line to the LowIR instructions that
// produced it. A line can fold several instructions, so the mapping is a set.
type SourceMapLine struct {
	Line         int                   `json:"line"`
	Text         string                `json:"text"`
	Instructions []InstructionLocation `json:"instructions"`
}

// LocationOf returns the machine location of a LowIR instruction.
func LocationOf(instruction Instruction) InstructionLocation {
	return InstructionLocation{
		ID:         instruction.ID,
		Address:    instruction.Address,
		Size:       instruction.Size,
		FileOffset: instruction.FileOffset,
		Bytes:      instruction.Bytes,
	}
}
