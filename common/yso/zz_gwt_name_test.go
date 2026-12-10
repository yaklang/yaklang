package yso

import (
	"bytes"
	"testing"
)

func genGWT(t *testing.T, extra map[string]string) []byte {
	t.Helper()
	params := map[string]string{"cmd": "whoami"}
	for k, v := range extra {
		params[k] = v
	}
	obj, err := GenerateGadget("GWT", "raw_cmd", params)
	if err != nil {
		t.Fatalf("generate failed: %v", err)
	}
	raw, err := ToBytes(obj)
	if err != nil {
		t.Fatalf("ToBytes failed: %v", err)
	}
	return raw
}

// 默认：每次生成 _name 都不同，且模板里的固定值不再出现。
func TestGWTRandomizedName(t *testing.T) {
	a := genGWT(t, nil)
	b := genGWT(t, nil)
	if bytes.Equal(a, b) {
		t.Fatal("两次生成的 payload 完全相同，随机未生效")
	}
	if bytes.Contains(a, []byte("Evil")) {
		t.Fatal("payload 中仍包含固定的 Evil 标记")
	}
	t.Logf("a=%d b=%d bytes, 内容不同", len(a), len(b))
}

// 指定 name 时使用固定值，且多次生成一致。
func TestGWTExplicitName(t *testing.T) {
	a := genGWT(t, map[string]string{"name": "wxyz"})
	b := genGWT(t, map[string]string{"name": "wxyz"})
	if !bytes.Contains(a, []byte("wxyz")) {
		t.Fatal("payload 未包含指定的 name")
	}
	if !bytes.Equal(a, b) {
		t.Fatal("指定 name 后两次生成不一致")
	}
	t.Logf("explicit name ok, %d bytes", len(a))
}
