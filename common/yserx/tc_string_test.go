package yserx

import (
	"bytes"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
	"testing"
)

func TestJavaStringMarshalUsesModifiedUTF8(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []byte
	}{
		{"nul", "\x00", []byte{0x74, 0x00, 0x02, 0xc0, 0x80}},
		{"astral", "😀", []byte{0x74, 0x00, 0x06, 0xed, 0xa0, 0xbd, 0xed, 0xb8, 0x80}},
		{"bmp", "中文", []byte{0x74, 0x00, 0x06, 0xe4, 0xb8, 0xad, 0xe6, 0x96, 0x87}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NewJavaString(tc.in).Marshal(NewMarshalContext()); !bytes.Equal(got, tc.want) {
				t.Fatalf("got %x want %x", got, tc.want)
			}
			stream := append([]byte{0xac, 0xed, 0x00, 0x05}, tc.want...)
			objs, err := ParseJavaSerialized(stream)
			if err != nil {
				t.Fatal(err)
			}
			if got := objs[0].(*JavaString).Marshal(NewMarshalContext()); !bytes.Equal(got, tc.want) {
				t.Fatalf("roundtrip bytes %x want %x", got, tc.want)
			}
		})
	}
}

func TestNewJavaString(t *testing.T) {
	tcString := NewJavaString("testjavastring")
	raw, err := ToJson(tcString)
	if err != nil {
		t.Error(err)
		return
	}
	println(string(raw))
	cfg := NewMarshalContext()
	println(codec.EncodeToHex(tcString.Marshal(cfg)))
	objs, err := FromJson(raw)
	if err != nil {
		t.Error(err)
		return
	}
	println(codec.EncodeToHex(objs[0].Marshal(cfg)))

	println(codec.EncodeToHex(MarshalJavaObjects(NewJavaString("hello"))))
}
