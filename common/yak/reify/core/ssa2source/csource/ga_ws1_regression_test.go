package csource

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
)

func TestUnalignedRawAccessHelper(t *testing.T) {
	if !unalignedRawAccess(addressInfo{base: "frame", disp: -0x64}, 8) {
		t.Fatal("expected 8-byte access at frame - 0x64 to be flagged unaligned")
	}
	if unalignedRawAccess(addressInfo{base: "frame", disp: -0x68}, 8) {
		t.Fatal("expected 8-byte access at frame - 0x68 to be aligned")
	}
	if !unalignedRawAccess(addressInfo{base: "p0", index: "i", stride: 4, disp: 0}, 8) {
		t.Fatal("expected 8-byte access with stride 4 to be flagged unaligned")
	}
	var _ ssamachine.Frame
}
