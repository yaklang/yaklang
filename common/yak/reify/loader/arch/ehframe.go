package arch

import (
	"encoding/binary"

	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/ehframe"
)

// FrameDescriptionEntry is one raw .eh_frame FDE range.
type FrameDescriptionEntry = ehframe.Entry

// FrameDescriptionEntries parses the raw .eh_frame section without merging
// ranges with symbols or scan boundaries.
func FrameDescriptionEntries(data []byte, base uint64) []FrameDescriptionEntry {
	return ehframe.Entries(data, base)
}

// FrameDescriptionEntriesWithOrder parses raw .eh_frame entries using the
// target's byte order and pointer width (4 or 8 bytes).
func FrameDescriptionEntriesWithOrder(data []byte, base uint64, order binary.ByteOrder, ptrSize int) []FrameDescriptionEntry {
	return ehframe.EntriesWithOrder(data, base, order, ptrSize)
}
