package arc

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestLoadWidthAndWritebackDecoding(t *testing.T) {
	cases := []struct {
		code []byte
		want string
	}{
		{[]byte{0x04, 0x11, 0x00, 0x00}, "ld "},
		{[]byte{0x04, 0x11, 0x00, 0x02}, "ld.aw "},
		{[]byte{0x04, 0x11, 0x00, 0x04}, "ld.ab "},
		{[]byte{0x04, 0x11, 0x00, 0x01}, "ldh "},
		{[]byte{0x04, 0x11, 0x00, 0x03}, "ldh.aw "},
		{[]byte{0x04, 0x11, 0x00, 0x05}, "ldh.ab "},
		{[]byte{0x04, 0x11, 0x80, 0x00}, "ldb "},
		{[]byte{0x04, 0x11, 0x80, 0x02}, "ldb.aw "},
		{[]byte{0x04, 0x11, 0x80, 0x04}, "ldb.ab "},
	}
	p := Parser{}
	target := core.Target{OS: core.OSLinux, Architecture: core.ArchARC, Bits: 32, ByteOrder: core.LittleEndian}
	for _, tc := range cases {
		rd, _ := core.NewByteReader("test", bytes.NewReader(tc.code), int64(len(tc.code)))
		rd, _ = rd.WithOrder(core.LittleEndian)
		dis, err := p.Disassemble(context.Background(), core.ParseRequest{Target: target, Address: 0x1000, Reader: rd, WithAssembly: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(dis.Lines) == 0 || !strings.Contains(dis.Lines[0].Text, tc.want) {
			t.Fatalf("code=%x got=%q want=%q", tc.code, dis.Lines[0].Text, tc.want)
		}
	}
}
