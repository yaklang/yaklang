package arch

import "github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/ehframe"

// FrameDescriptionEntry is one raw .eh_frame FDE range.
type FrameDescriptionEntry = ehframe.Entry

// FrameDescriptionEntries parses the raw .eh_frame section without merging
// ranges with symbols or scan boundaries.
func FrameDescriptionEntries(data []byte, base uint64) []FrameDescriptionEntry {
	return ehframe.Entries(data, base)
}
