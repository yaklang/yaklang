// Package ehframe forwards to core/ehframe for architecture boundary discoverers.
package ehframe

import (
	"encoding/binary"

	coreeh "github.com/yaklang/yaklang/common/yak/reify/core/ehframe"
)

type Entry = coreeh.Entry
type LSDAAction = coreeh.LSDAAction
type LSDACallSite = coreeh.LSDACallSite
type LSDATable = coreeh.LSDATable

func Entries(data []byte, base uint64) []Entry {
	return coreeh.Entries(data, base)
}

func EntriesWithOrder(data []byte, base uint64, order binary.ByteOrder, ptrSize int) []Entry {
	return coreeh.EntriesWithOrder(data, base, order, ptrSize)
}

func ParseLSDA(data []byte, lsdaBase, funcStart uint64, order binary.ByteOrder, ptrSize int, readIndirect func(uint64) (uint64, bool)) (*LSDATable, error) {
	return coreeh.ParseLSDA(data, lsdaBase, funcStart, order, ptrSize, readIndirect)
}
