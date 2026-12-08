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
	"github.com/yaklang/yaklang/common/yso/resources"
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
	o, e := parseKnownTemplate(b)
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

func reviewReplacements(values ...string) []templateReplacement {
	out := make([]templateReplacement, 0, len(values))
	for i, v := range values {
		out = append(out, templateReplacement{
			marker:    fmt.Sprintf("{{param%d}}", i),
			value:     v,
			parameter: fmt.Sprintf("param%d", i),
		})
	}
	return out
}

// TestReviewTemplateReplacementOnePass preserves the whole-string substitution
// coverage that previously lived in patchTaggedStrings, without the byte scanner.
func TestReviewTemplateReplacementOnePass(t *testing.T) {
	cases := []struct {
		name   string
		input  string
		values []string
		want   string
		names  string
	}{
		{"multi", "{{param0}}|{{param1}}", []string{"A", "B"}, "A|B", "param0,param1"},
		{"prefixed", "//{{param0}}|{{param1}}", []string{"A", "B"}, "//A|B", "param0,param1"},
		{"repeated", "{{param0}}{{param0}}", []string{"A"}, "AA", "param0"},
		{"wrapped", "pre{{param0}}post", []string{"A"}, "preApost", "param0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, names, err := replaceTemplateValues(c.input, reviewReplacements(c.values...))
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("got %q want %q", got, c.want)
			}
			if joined := strings.Join(names, ","); joined != c.names {
				t.Fatalf("names %q want %q", joined, c.names)
			}
			if _, err := modifiedString(got, c.names); err != nil {
				t.Fatal(err)
			}
		})
	}

	t.Run("inserted data is never reinterpreted", func(t *testing.T) {
		got, names, err := replaceTemplateValues("{{param0}}", []templateReplacement{
			{marker: "{{param0}}", value: "{{param1}}", parameter: "param0"},
			{marker: "{{param1}}", value: "B", parameter: "param1"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got != "{{param1}}" {
			t.Fatalf("inserted marker was re-expanded: %q", got)
		}
		if strings.Join(names, ",") != "param0" {
			t.Fatalf("names %q", names)
		}
	})

	t.Run("fake tag inside string content stays literal", func(t *testing.T) {
		inner := string(reviewString("other"))
		got, names, err := replaceTemplateValues("pre"+inner+"{{param0}}post", reviewReplacements("value"))
		if err != nil {
			t.Fatal(err)
		}
		if got != "pre"+inner+"valuepost" {
			t.Fatalf("got %q", got)
		}
		if strings.Join(names, ",") != "param0" {
			t.Fatalf("names %q", names)
		}
		encoded, err := modifiedString(got, "param0")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(string(encoded), "valuepost") {
			t.Fatalf("encoding lost replacement suffix: %q", encoded)
		}
	})
}

func reviewClassDataSlot(t *testing.T, root *yserx.JavaObject, className string) *yserx.JavaClassData {
	t.Helper()
	desc, ok := root.Class.(*yserx.JavaClassDesc)
	if !ok || desc.Detail == nil {
		t.Fatalf("root class is %T", root.Class)
	}
	details := classDetailsChain(desc.Detail)
	for i, d := range details {
		if d.ClassName != className {
			continue
		}
		// Class data is emitted deepest-superclass first, while the chain above
		// is leaf first, so the leaf is always the last class-data slot.
		slot := len(root.ClassData) - 1 - i
		if slot < 0 || slot >= len(root.ClassData) {
			t.Fatalf("class %q maps to slot %d of %d", className, slot, len(root.ClassData))
		}
		data, ok := root.ClassData[slot].(*yserx.JavaClassData)
		if !ok {
			t.Fatalf("class %q slot is %T", className, root.ClassData[slot])
		}
		return data
	}
	t.Fatalf("class %q not found in descriptor chain", className)
	return nil
}

func reviewStringsIn(v yserx.JavaSerializable) []*yserx.JavaString {
	var out []*yserx.JavaString
	walkTemplateValues(v, func(v yserx.JavaSerializable) {
		if s, ok := v.(*yserx.JavaString); ok {
			out = append(out, s)
		}
	})
	return out
}

// reviewC3P0Layout returns the descriptor rule loaded from the XOR-encoded
// resources/static/template_layouts.json. The test derives the class name,
// serialVersionUID and field definitions from that data file instead of
// duplicating the static Java descriptors in Go source.
func reviewC3P0Layout(t *testing.T) *templateLayoutRule {
	t.Helper()
	rules := loadTemplateLayouts()
	if len(rules) == 0 {
		t.Fatal("template_layouts.json loaded no layout rules")
	}
	return rules[0]
}

// reviewPatchRawTemplate builds the expected legacy output by scanning whole
// TC_STRING frames. It is a test oracle only; production generation never scans
// raw bytes anymore.
func reviewPatchRawTemplate(t *testing.T, tpl []byte, replacements []templateReplacement) []byte {
	t.Helper()
	var out bytes.Buffer
	for i := 0; i < len(tpl); {
		if tpl[i] == yserx.TC_STRING && i+3 <= len(tpl) {
			n := int(binary.BigEndian.Uint16(tpl[i+1 : i+3]))
			end := i + 3 + n
			if end <= len(tpl) {
				s := string(tpl[i+3 : end])
				replaced, names, err := replaceTemplateValues(s, replacements)
				if err != nil {
					t.Fatal(err)
				}
				if len(names) > 0 {
					b, err := modifiedString(replaced, strings.Join(names, ","))
					if err != nil {
						t.Fatal(err)
					}
					out.WriteByte(yserx.TC_STRING)
					out.Write(yserx.IntTo2Bytes(len(b)))
					out.Write(b)
				} else {
					out.Write(tpl[i:end])
				}
				i = end
				continue
			}
		}
		out.WriteByte(tpl[i])
		i++
	}
	return out.Bytes()
}

// TestReviewAllC3P0TemplatesParse verifies every shipped C3P0 / C3P0_LowVer
// template becomes a real object tree. The PoolBackedDataSourceBase slot must
// have no default fields and keep its custom writeObject payload in BlockData.
func TestReviewAllC3P0TemplatesParse(t *testing.T) {
	// The script chain has no ReflectChainFunction entry, so it is not registered
	// in config.yaml, but its .ser files still ship and must parse as well.
	funs := []string{"bcel", "bcel_with_args", "dnslog", "httplog", "jndi", "linux_cmd", "loadjar", "loadjar_with_args", "raw_cmd", "script", "win_cmd"}
	count := 0
	for _, name := range []string{"C3P0", "C3P0_LowVer"} {
		cfg := YsoConfigInstance.Gadgets[GadgetType(name)]
		if cfg == nil {
			t.Fatalf("missing gadget %s", name)
		}
		for _, fun := range funs {
			tpl, err := resources.YsoResourceFS.ReadFile("static/gadgets/transform_" + fun + "_" + name + ".ser")
			if err != nil {
				t.Fatalf("read %s/%s: %v", name, fun, err)
			}
			if registered, ok := cfg.ChainTemplate[fun]; ok && !bytes.Equal(registered, tpl) {
				t.Fatalf("%s/%s registered template differs from shipped file", name, fun)
			}
			count++
			t.Run(name+"/"+fun, func(t *testing.T) {
				objs, err := parseKnownTemplate(tpl)
				if err != nil {
					t.Fatal(err)
				}
				if len(objs) != 1 {
					t.Fatalf("top-level objects = %d", len(objs))
				}
				root, ok := objs[0].(*yserx.JavaObject)
				if !ok {
					t.Fatalf("root is %T, want *yserx.JavaObject", objs[0])
				}
				if got := yserx.MarshalJavaObjects(objs...); !bytes.Equal(got, tpl) {
					t.Fatal("template parse/roundtrip mismatch")
				}

				base := reviewClassDataSlot(t, root, reviewC3P0Layout(t).ClassName)
				if len(base.Fields) != 0 {
					t.Fatalf("PoolBackedDataSourceBase default fields = %d, want 0", len(base.Fields))
				}
				if len(base.BlockData) == 0 {
					t.Fatal("PoolBackedDataSourceBase has no custom BlockData")
				}

				leaf := reviewClassDataSlot(t, root, "com.mchange.v2.c3p0.PoolBackedDataSource")
				if len(leaf.Fields) != 0 || len(leaf.BlockData) != 0 {
					t.Fatalf("leaf slot owns fields=%d block=%d", len(leaf.Fields), len(leaf.BlockData))
				}
				abstract := reviewClassDataSlot(t, root, "com.mchange.v2.c3p0.impl.AbstractPoolBackedDataSource")
				if len(abstract.Fields) != 0 {
					t.Fatalf("AbstractPoolBackedDataSource default fields = %d", len(abstract.Fields))
				}
			})
		}
	}
	if count != 22 {
		t.Fatalf("C3P0 templates checked = %d, want 22", count)
	}
}

// TestReviewC3P0GeneratedPayloads checks the structured generation path: real
// object trees, replaced JavaString values inside PoolBackedDataSourceBase
// BlockData, byte-for-byte re-parse, and template immutability.
func TestReviewC3P0GeneratedPayloads(t *testing.T) {
	for _, name := range []string{"C3P0", "C3P0_LowVer"} {
		for _, fun := range []string{"loadjar", "loadjar_with_args", "bcel_with_args"} {
			t.Run(name+"/"+fun, func(t *testing.T) {
				params := map[string]string{}
				for i, arg := range YsoConfigInstance.ReflectChainFunction[fun].Args {
					params[string(arg.Name)] = fmt.Sprintf("value%d", i)
				}

				tpl := reviewTemplate(t, name, fun)
				original := append([]byte(nil), tpl...)

				gadget, err := GenerateGadget(name, fun, params)
				if err != nil {
					t.Fatal(err)
				}
				holders, ok := gadget.JavaSerializable.(*templateObjects)
				if !ok {
					t.Fatalf("generated holder is %T, want *templateObjects", gadget.JavaSerializable)
				}
				for _, o := range holders.objects {
					if _, ok := o.(*yserx.JavaObject); !ok {
						t.Fatalf("generated record is %T, want *yserx.JavaObject", o)
					}
				}

				raw := reviewGenerate(t, name, fun, params)
				if bytes.Contains(raw, []byte("{{param")) {
					t.Fatal("unresolved placeholder left in C3P0 payload")
				}
				if !bytes.Equal(tpl, original) {
					t.Fatal("embedded template mutated")
				}

				replacements, err := templateReplacements(params, YsoConfigInstance.ReflectChainFunction[fun].Args, "")
				if err != nil {
					t.Fatal(err)
				}
				if want := reviewPatchRawTemplate(t, tpl, replacements); !bytes.Equal(raw, want) {
					t.Fatal("structured payload differs from whole-frame substitution")
				}
				expected := map[string]bool{}
				tplObjs, err := parseKnownTemplate(tpl)
				if err != nil {
					t.Fatal(err)
				}
				walkTemplateValues(tplObjs[0], func(v yserx.JavaSerializable) {
					s, ok := v.(*yserx.JavaString)
					if !ok {
						return
					}
					replaced, names, e := replaceTemplateValues(s.Value, replacements)
					if e != nil {
						t.Fatal(e)
					}
					if len(names) > 0 {
						expected[replaced] = true
					}
				})
				if len(expected) == 0 {
					t.Fatal("template has no replaceable strings")
				}

				objs := reviewObjects(t, raw)
				root, ok := objs[0].(*yserx.JavaObject)
				if !ok {
					t.Fatalf("generated payload root is %T, want *yserx.JavaObject", objs[0])
				}
				base := reviewClassDataSlot(t, root, reviewC3P0Layout(t).ClassName)
				if len(base.Fields) != 0 {
					t.Fatalf("PoolBackedDataSourceBase default fields = %d", len(base.Fields))
				}
				if len(base.BlockData) == 0 {
					t.Fatal("PoolBackedDataSourceBase has no custom BlockData")
				}
				strs := reviewStringsIn(base)
				for want := range expected {
					found := false
					for _, s := range strs {
						if s.Value == want {
							found = true
							break
						}
					}
					if !found {
						t.Fatalf("replaced value %q missing from BlockData strings", want)
					}
				}
			})
		}
	}
}

// TestReviewKnownTemplatePolicy guards the descriptor rules loaded from
// template_layouts.json (only those may select AnnotationOnly), and proves
// generic parsing does not apply that heuristic.
func TestReviewKnownTemplatePolicy(t *testing.T) {
	rule := reviewC3P0Layout(t)
	fields := func() *yserx.JavaClassFields {
		var out []*yserx.JavaClassField
		for i, f := range rule.Fields {
			out = append(out, yserx.NewJavaClassField(f.Name, rule.fieldTypes[i], nil))
		}
		return yserx.NewJavaClassFields(out...)
	}
	uid := func() []byte { return append([]byte(nil), rule.serialVersion...) }
	exact := &yserx.JavaClassDetails{
		ClassName:     rule.ClassName,
		SerialVersion: uid(),
		Fields:        fields(),
	}
	opts := knownTemplateParseOptions()
	if got := opts.WriteObjectLayout(exact); got != yserx.AnnotationOnly {
		t.Fatalf("exact descriptor layout = %v, want AnnotationOnly", got)
	}

	variants := map[string]*yserx.JavaClassDetails{
		"other class":   {ClassName: "com.example.Other", SerialVersion: uid(), Fields: fields()},
		"other uid":     {ClassName: rule.ClassName, SerialVersion: make([]byte, 8), Fields: fields()},
		"no fields":     {ClassName: rule.ClassName, SerialVersion: uid()},
		"nil":           nil,
		"empty details": {},
	}
	for name, d := range variants {
		if got := opts.WriteObjectLayout(d); got != yserx.DefaultFieldsThenAnnotation {
			t.Fatalf("%s layout = %v, want DefaultFieldsThenAnnotation", name, got)
		}
	}
	for name, mutate := range map[string]func(*yserx.JavaClassDetails){
		"reordered fields": func(d *yserx.JavaClassDetails) {
			d.Fields.Fields[0], d.Fields.Fields[1] = d.Fields.Fields[1], d.Fields.Fields[0]
		},
		"wrong field type": func(d *yserx.JavaClassDetails) {
			d.Fields.Fields[0].FieldType = yserx.JT_OBJECT
		},
		"missing field": func(d *yserx.JavaClassDetails) {
			d.Fields.Fields = d.Fields.Fields[:len(d.Fields.Fields)-1]
		},
	} {
		d := &yserx.JavaClassDetails{
			ClassName:     rule.ClassName,
			SerialVersion: uid(),
			Fields:        fields(),
		}
		mutate(d)
		if got := opts.WriteObjectLayout(d); got != yserx.DefaultFieldsThenAnnotation {
			t.Fatalf("%s layout = %v, want DefaultFieldsThenAnnotation", name, got)
		}
	}

	if _, err := yserx.ParseJavaSerialized(reviewTemplate(t, "C3P0", "raw_cmd")); err == nil {
		t.Fatal("generic parser silently accepted the C3P0 AnnotationOnly layout")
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
					switch name {
					case "GWT":
						reviewClass(t, raw)
					case "Jython":
						reviewObjects(t, raw)
					default:
						objs := reviewObjects(t, raw)
						base := reviewClassDataSlot(t, objs[0].(*yserx.JavaObject), reviewC3P0Layout(t).ClassName)
						found := false
						for _, s := range reviewStringsIn(base) {
							if s.Value == p[key] {
								if len(s.Raw) != n {
									t.Fatalf("encoded length = %d, want %d", len(s.Raw), n)
								}
								found = true
							}
						}
						if !found {
							t.Fatal("replaced value missing")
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
			encoded, e := modifiedString(v.in, "value")
			if e != nil {
				t.Fatal(e)
			}
			if !bytes.Equal(encoded, v.want) {
				t.Fatalf("got %x want %x", encoded, v.want)
			}
			replaced, names, e := replaceTemplateValues("{{param0}}", reviewReplacements(v.in))
			if e != nil {
				t.Fatal(e)
			}
			if replaced != v.in || strings.Join(names, ",") != "param0" {
				t.Fatalf("replacement %q names %q", replaced, names)
			}
			if encoded, e = modifiedString(replaced, "param0"); e != nil || !bytes.Equal(encoded, v.want) {
				t.Fatalf("got %x err %v want %x", encoded, e, v.want)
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

			c3p0 := reviewGenerate(t, "C3P0", "raw_cmd", map[string]string{"cmd": v.in})
			objs := reviewObjects(t, c3p0)
			base := reviewClassDataSlot(t, objs[0].(*yserx.JavaObject), reviewC3P0Layout(t).ClassName)
			found = false
			for _, s := range reviewStringsIn(base) {
				if s.Value == v.in && bytes.Equal(s.Raw, v.want) {
					found = true
				}
			}
			if !found {
				t.Fatalf("C3P0 replacement %q with raw %x missing", v.in, v.want)
			}
		})
	}
	t.Run("invalid", func(t *testing.T) {
		if _, e := modifiedString(string([]byte{0xff}), "cmd"); e == nil {
			t.Fatal("modifiedString accepted invalid UTF-8")
		}
		if _, _, e := replaceTemplateValues("{{param0}}", reviewReplacements(string([]byte{0xff}))); e == nil {
			t.Fatal("replacement accepted invalid UTF-8")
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
