package reify

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func tableTestArtifact(t *testing.T, payload []byte) *core.Artifact {
	t.Helper()
	reader, err := core.NewByteReader("mem", bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		t.Fatal(err)
	}
	return &core.Artifact{
		Target: core.Target{Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Reader: reader,
		Image: &core.Image{
			Sections: []core.Section{{
				Name: ".data", VirtualAddress: 0x2000, FileOffset: 0,
				FileSize: uint64(len(payload)), MemorySize: uint64(len(payload)),
			}},
		},
	}
}

func TestDecodeTableFieldsTerminationAndErrors(t *testing.T) {
	payload := make([]byte, 32)
	binary.LittleEndian.PutUint32(payload[0:], 7)
	binary.LittleEndian.PutUint32(payload[4:], 9)
	binary.LittleEndian.PutUint32(payload[8:], 11)
	// row 2 (bytes 16..31) stays all zero and terminates the scan.
	artifact := tableTestArtifact(t, payload)
	result, err := DecodeTable(context.Background(), artifact, TableOptions{
		Address: 0x2000, Stride: 8, Count: 4, Fields: []string{"a:u32@0", "b:u32@4"},
	})
	if err != nil {
		t.Fatalf("DecodeTable: %v", err)
	}
	if !result.Terminated || result.Terminator == nil || result.Terminator.Row != 2 {
		t.Fatalf("terminator = %+v", result.Terminator)
	}
	if result.Count != 2 || len(result.Rows) != 2 {
		t.Fatalf("count = %d rows = %d", result.Count, len(result.Rows))
	}
	if result.Rows[0]["a"] != uint64(7) || result.Rows[0]["b"] != uint64(9) || result.Rows[1]["a"] != uint64(11) {
		t.Fatalf("rows = %+v", result.Rows)
	}
	all, err := DecodeTable(context.Background(), artifact, TableOptions{
		Address: 0x2000, Stride: 8, Count: 4, Fields: []string{"a:u32@0"},
		AllowZeroRows: true,
	})
	if err != nil {
		t.Fatalf("DecodeTable allow zero: %v", err)
	}
	if all.Terminated || all.Count != 4 {
		t.Fatalf("allow-zero result = %+v", all)
	}
	if _, err := DecodeTable(context.Background(), artifact, TableOptions{
		Address: 0x2000, Stride: 1 << 60, Count: 32, Fields: []string{"a:u64@0"},
	}); err == nil {
		t.Fatal("overflow stride*count accepted")
	}
	if _, err := DecodeTable(context.Background(), artifact, TableOptions{
		Address: 0x2000, Stride: 4, Count: 1, Fields: []string{"bad:u64@0"},
	}); err == nil {
		t.Fatal("out-of-stride field accepted")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := DecodeTable(canceled, artifact, TableOptions{
		Address: 0x2000, Stride: 8, Count: 2, Fields: []string{"a:u32@0"},
	}); err == nil {
		t.Fatal("canceled context accepted")
	}
}
