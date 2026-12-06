package php

import (
	"bytes"
	"testing"
)

// 冒烟：Laravel 链能生成 PHP 序列化 payload，且包含注入的函数名与参数。
func TestLaravelRCE1(t *testing.T) {
	got := LaravelRCE1("system", "id")
	if len(got) == 0 {
		t.Fatal("empty payload")
	}
	if !bytes.Contains(got, []byte("system")) || !bytes.Contains(got, []byte("id")) {
		t.Fatalf("payload 未包含注入内容: %q", string(got))
	}
	if got[0] != 'O' && got[0] != 'a' {
		t.Fatalf("payload 不以 PHP 序列化标记开头: %q", got[:1])
	}
	t.Logf("LaravelRCE1 payload = %d bytes", len(got))
}

// 冒烟：导出表非空且包含若干已知链名。
func TestExportsContainsKnownChains(t *testing.T) {
	for _, name := range []string{"LaravelRCE1", "MonologRCE1", "SymfonyRCE1", "WordPressRCE1"} {
		if _, ok := Exports[name]; !ok {
			t.Errorf("Exports 缺少 %s", name)
		}
	}
	t.Logf("exports total = %d", len(Exports))
}
