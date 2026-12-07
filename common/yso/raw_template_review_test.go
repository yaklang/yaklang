package yso

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"

	cp "github.com/yaklang/javajive/classparser"
	"github.com/yaklang/yaklang/common/yserx"
)

func reviewTemplate(t *testing.T, name, fun string) []byte {
	t.Helper()
	c := YsoConfigInstance.Gadgets[GadgetType(name)]
	if c.Template != nil {
		return c.Template
	}
	return c.ChainTemplate[fun]
}
func reviewGenerate(t *testing.T, name, fun string, p map[string]string) []byte {
	t.Helper()
	o, e := GenerateGadget(name, fun, p)
	if e != nil {
		t.Fatal(e)
	}
	b, e := ToBytes(o)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func reviewObjects(t *testing.T, b []byte) []yserx.JavaSerializable {
	t.Helper()
	o, e := yserx.ParseJavaSerialized(b)
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(b, yserx.MarshalJavaObjects(o...)) {
		t.Fatal("serialized framing/roundtrip mismatch")
	}
	return o
}
func reviewClass(t *testing.T, b []byte) *cp.ClassObject {
	t.Helper()
	var c *cp.ClassObject
	for _, o := range reviewObjects(t, b) {
		WalkJavaSerializableObject(o, func(_ *yserx.JavaClassDesc, v yserx.JavaSerializable, _ func(yserx.JavaSerializable)) {
			if a, ok := v.(*yserx.JavaArray); ok && a.Bytescode && len(a.Bytes) >= 4 && binary.BigEndian.Uint32(a.Bytes) == 0xcafebabe {
				if a.Size != len(a.Bytes) {
					t.Errorf("array size %d != %d", a.Size, len(a.Bytes))
				}
				var e error
				c, e = cp.Parse(a.Bytes)
				if e != nil {
					t.Error(e)
				}
				if c != nil && !bytes.Equal(c.Bytes(), a.Bytes) {
					t.Error("class framing/roundtrip mismatch")
				}
			}
		})
	}
	if c == nil {
		t.Fatal("no class byte array")
	}
	return c
}
func reviewTC(t *testing.T, b []byte) [][]byte {
	t.Helper()
	var out [][]byte
	for len(b) > 0 {
		if len(b) < 3 || b[0] != 0x74 {
			t.Fatalf("expected TC_STRING: %x", b)
		}
		n := int(binary.BigEndian.Uint16(b[1:3]))
		if n > len(b)-3 {
			t.Fatal("truncated string")
		}
		out = append(out, b[3:3+n])
		b = b[3+n:]
	}
	return out
}
func reviewString(s string) []byte {
	b := []byte{0x74, byte(len(s) >> 8), byte(len(s))}
	return append(b, []byte(s)...)
}
func TestReviewTemplateRoundtrip(t *testing.T) {
	for _, v := range [][2]string{{"GWT", "raw_cmd"}, {"Jython", "python_code"}} {
		t.Run(v[0], func(t *testing.T) { reviewObjects(t, reviewTemplate(t, v[0], v[1])) })
	}
}
func TestReviewGWTLengths(t *testing.T) {
	for _, n := range []int{0, 6, 10, 300} {
		for _, name := range []string{"wxyz", "LongerName"} {
			t.Run(fmt.Sprintf("%d/%s", n, name), func(t *testing.T) {
				c := reviewClass(t, reviewGenerate(t, "GWT", "raw_cmd", map[string]string{"cmd": strings.Repeat("x", n), "name": name}))
				if c.GetClassName() != name {
					t.Fatal(c.GetClassName())
				}
			})
		}
	}
}
func TestReviewNameDoesNotRewriteCommand(t *testing.T) {
	tpl := reviewTemplate(t, "GWT", "raw_cmd")
	original := append([]byte(nil), tpl...)
	for _, cmd := range []string{"Evil", "whoami", "Evil"} {
		b := reviewGenerate(t, "GWT", "raw_cmd", map[string]string{"cmd": cmd, "name": "wxyz"})
		// The old output has broken array framing; inspect its class at the original boundary too.
		c := reviewClass(t, b)
		if c.GetClassName() != "wxyz" {
			t.Fatalf("class name %q", c.GetClassName())
		}
		if got := reviewTemplatesImplNames(t, b); len(got) != 1 || got[0] != "wxyz" {
			t.Fatalf("TemplatesImpl._name %q", got)
		}
		found := false
		for _, v := range c.ConstantPool {
			if s, ok := v.(*cp.ConstantStringInfo); ok {
				u := c.ConstantPool[s.StringIndex-1].(*cp.ConstantUtf8Info)
				if u.Value == cmd {
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("command constant %q lost", cmd)
		}
		for _, v := range c.ConstantPool {
			if classInfo, ok := v.(*cp.ConstantClassInfo); ok {
				u := c.ConstantPool[classInfo.NameIndex-1].(*cp.ConstantUtf8Info)
				if u.Value == "Evil" {
					t.Fatalf("class-name constant still %q", u.Value)
				}
			}
		}
		if !bytes.Equal(tpl, original) {
			t.Fatal("embedded template mutated")
		}
	}
}

func reviewTemplatesImplNames(t *testing.T, b []byte) []string {
	t.Helper()
	var out []string
	for _, root := range reviewObjects(t, b) {
		walkTemplateValues(root, func(v yserx.JavaSerializable) {
			obj, ok := v.(*yserx.JavaObject)
			if !ok {
				return
			}
			desc, ok := obj.Class.(*yserx.JavaClassDesc)
			if !ok || desc.Detail == nil || !strings.Contains(desc.Detail.ClassName, "TemplatesImpl") {
				return
			}
			for _, details := range classDetailsChain(desc.Detail) {
				if details.Fields == nil {
					continue
				}
				index := -1
				for i, f := range details.Fields.Fields {
					if f.Name == "_name" {
						index = i
					}
				}
				if index < 0 {
					continue
				}
				for _, cd := range obj.ClassData {
					data, ok := cd.(*yserx.JavaClassData)
					if !ok || len(data.Fields) != len(details.Fields.Fields) || index >= len(data.Fields) {
						continue
					}
					field, ok := data.Fields[index].(*yserx.JavaFieldValue)
					if !ok {
						continue
					}
					if s, ok := field.Object.(*yserx.JavaString); ok {
						out = append(out, s.Value)
					}
				}
			}
		})
	}
	return out
}
func TestReviewC3P0WholeStrings(t *testing.T) {
	for _, s := range []string{"{{param0}}|{{param1}}", "//{{param0}}|{{param1}}", "{{param0}}{{param0}}", "pre{{param0}}post"} {
		t.Run(fmt.Sprintf("%q", s), func(t *testing.T) {
			b, e := patchTCStringPlaceholder(reviewString(s), "{{param0}}", []byte("value"))
			if e != nil {
				t.Fatal(e)
			}
			got := reviewTC(t, b)
			want := strings.ReplaceAll(s, "{{param0}}", "value")
			if len(got) != 1 || string(got[0]) != want {
				t.Fatalf("got %q want %q", got, want)
			}
		})
	}
	t.Run("fake tag inside string content", func(t *testing.T) {
		inner := string(reviewString("other"))
		s := "pre" + inner + "{{param0}}post"
		b, e := patchTCStringPlaceholder(reviewString(s), "{{param0}}", []byte("value"))
		if e != nil {
			t.Fatal(e)
		}
		got := reviewTC(t, b)
		want := "pret\xc0\x80\x05othervaluepost"
		if len(got) != 1 || string(got[0]) != want {
			t.Fatalf("got %q want %q", got, want)
		}
	})
	for _, name := range []string{"C3P0", "C3P0_LowVer"} {
		for _, fun := range []string{"loadjar", "loadjar_with_args", "bcel_with_args"} {
			t.Run(name+"/"+fun, func(t *testing.T) {
				p := map[string]string{}
				for _, a := range YsoConfigInstance.ReflectChainFunction[fun].Args {
					p[string(a.Name)] = "value"
				}
				tpl := reviewTemplate(t, name, fun)
				raw := reviewGenerate(t, name, fun, p)
				if bytes.Contains(raw, []byte("{{param")) {
					t.Fatal("unresolved placeholder left in C3P0 payload")
				}
				// Walk original TC_STRING frames and compare the entire output,
				// including all unchanged bytes outside the replaced frames.
				var want []byte
				for i := 0; i < len(tpl); {
					if tpl[i] == 0x74 && i+3 <= len(tpl) {
						n := int(binary.BigEndian.Uint16(tpl[i+1 : i+3]))
						end := i + 3 + n
						if end <= len(tpl) {
							s := string(tpl[i+3 : end])
							for j := range YsoConfigInstance.ReflectChainFunction[fun].Args {
								s = strings.ReplaceAll(s, fmt.Sprintf("{{param%d}}", j), "value")
							}
							want = append(want, reviewString(s)...)
							i = end
							continue
						}
					}
					want = append(want, tpl[i])
					i++
				}
				if !bytes.Equal(raw, want) {
					t.Fatal("whole framed stream mismatch")
				}
			})
		}
	}
}
func TestReviewLengthBounds(t *testing.T) {
	for _, name := range []string{"GWT", "C3P0", "Jython"} {
		for _, n := range []int{65535, 65536} {
			t.Run(fmt.Sprintf("%s/%d", name, n), func(t *testing.T) {
				fun, key := "raw_cmd", "cmd"
				if name == "Jython" {
					fun, key = "python_code", "code"
				}
				p := map[string]string{key: strings.Repeat("x", n)}
				_, e := GenerateGadget(name, fun, p)
				if n == 65535 && e == nil {
					raw := reviewGenerate(t, name, fun, p)
					if name == "GWT" {
						reviewClass(t, raw)
					} else if name == "Jython" {
						reviewObjects(t, raw)
					} else {
						tpl := reviewTemplate(t, name, fun)
						pos := bytes.Index(tpl, []byte("{{param0}}"))
						start := pos - 3
						frame := raw[start : start+3+n]
						if len(reviewTC(t, frame)[0]) != n {
							t.Fatal("wrong u2")
						}
					}
				}
				if n == 65535 && e != nil {
					t.Fatal(e)
				}
				if n == 65536 && (e == nil || !strings.Contains(e.Error(), key)) {
					t.Fatalf("expected overflow naming %s, got %v", key, e)
				}
			})
		}
	}
}
func TestReviewModifiedUTF8(t *testing.T) {
	for _, v := range []struct {
		in   string
		want []byte
	}{{"😀", []byte{0xed, 0xa0, 0xbd, 0xed, 0xb8, 0x80}}, {"\x00", []byte{0xc0, 0x80}}, {"中文", []byte("中文")}} {
		t.Run(fmt.Sprintf("%x", v.in), func(t *testing.T) {
			b, e := patchTCStringPlaceholder(reviewString("{{param0}}"), "{{param0}}", []byte(v.in))
			if e != nil {
				t.Fatal(e)
			}
			if got := reviewTC(t, b)[0]; !bytes.Equal(got, v.want) {
				t.Fatalf("got %x want %x", got, v.want)
			}
			c := reviewClass(t, reviewGenerate(t, "GWT", "raw_cmd", map[string]string{"cmd": v.in, "name": "wxyz"}))
			found := false
			for _, v2 := range c.ConstantPool {
				if u, ok := v2.(*cp.ConstantUtf8Info); ok && bytes.Equal(u.Raw, v.want) {
					found = true
				}
			}
			if !found {
				t.Fatal("missing modified UTF-8 constant")
			}
			raw := reviewGenerate(t, "Jython", "python_code", map[string]string{"code": v.in})
			tpl := reviewTemplate(t, "Jython", "python_code")
			start := bytes.Index(tpl, []byte("{{param0}}")) - 3
			frame := raw[start : len(raw)-4]
			if got := reviewTC(t, frame)[0]; !bytes.Equal(got, v.want) {
				t.Fatalf("Jython got %x want %x", got, v.want)
			}
			reviewObjects(t, raw)
		})
	}
	t.Run("invalid", func(t *testing.T) {
		if _, e := patchTCStringPlaceholder(reviewString("{{param0}}"), "{{param0}}", []byte{0xff}); e == nil {
			t.Fatal("raw patcher accepted invalid UTF-8")
		}
		for _, name := range []string{"GWT", "C3P0", "Jython"} {
			fun, key := "raw_cmd", "cmd"
			if name == "Jython" {
				fun, key = "python_code", "code"
			}
			if _, e := GenerateGadget(name, fun, map[string]string{key: string([]byte{0xff})}); e == nil {
				t.Errorf("%s accepted invalid UTF-8", name)
			}
		}
	})
}
func TestReviewJythonNameContract(t *testing.T) {
	args := YsoConfigInstance.ReflectChainFunction["python_code"].Args
	if len(args) != 1 || args[0].Name != "code" {
		t.Fatal("Jython must advertise only code")
	}
	if _, e := GenerateGadget("Jython", "python_code", map[string]string{"code": "pass", "name": "unused"}); e == nil {
		t.Fatal("unsupported name silently ignored")
	}
	reviewObjects(t, reviewGenerate(t, "Jython", "python_code", map[string]string{"code": "pass"}))
}
func TestReviewExplicitName(t *testing.T) {
	for _, name := range []string{"wxyz", "pkg/Valid$Nested", "a.b;", "a//b", "[Bad", ""} {
		t.Run(name, func(t *testing.T) {
			raw, e := GenerateGadget("GWT", "raw_cmd", map[string]string{"cmd": "whoami", "name": name})
			valid := name == "wxyz" || name == "pkg/Valid$Nested"
			if valid != (e == nil) {
				t.Fatalf("name %q: %v", name, e)
			}
			if valid {
				b, err := ToBytes(raw)
				if err != nil {
					t.Fatal(err)
				}
				if got := reviewClass(t, b).GetClassName(); got != name {
					t.Fatalf("class name %q want %q", got, name)
				}
			}
		})
	}
}
func TestReviewLegacyGoldens(t *testing.T) {
	for _, v := range []struct{ name, fun, key, val, hash string }{{"CommonsCollections5", "raw_cmd", "cmd", "whoami", "c2094e0a8ba05a59bc1177adb402432c72da637ce3e9a3f09edcc7cedaaaee88"}, {"CommonsCollections6", "raw_cmd", "cmd", "whoami", "1db6d3228df9ba4c5a453cfb14f6a09019e20d2e734e6e69348feb973f425ade"}, {"URLDNS", "dnslog", "domain", "example.invalid", "23996a1e30d04ae85320da17cee03d611fc30c29b7cf8b904ccf195ce25b3629"}} {
		t.Run(v.name, func(t *testing.T) {
			b := reviewGenerate(t, v.name, v.fun, map[string]string{v.key: v.val, "name": "FixedName"})
			got := fmt.Sprintf("%x", sha256.Sum256(b))
			if got != v.hash {
				t.Fatalf("sha256 = %s", got)
			}
		})
	}
}
