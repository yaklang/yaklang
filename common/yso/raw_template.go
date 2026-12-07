package yso

import (
	"bytes"
	crand "crypto/rand"
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf8"

	cp "github.com/yaklang/javajive/classparser"
	"github.com/yaklang/javajive/classparser/classfilebuilder"
	"github.com/yaklang/yaklang/common/yserx"
)

var javaSerialMagic = []byte{0xac, 0xed, 0x00, 0x05}

// rawJavaObject is used only for templates that yserx cannot parse (C3P0).
type rawJavaObject struct{ stream []byte }

func (r *rawJavaObject) Marshal(*yserx.MarshalContext) []byte { return r.stream }

// modifiedString reuses javajive's public modified-UTF-8 codec. Validate first:
// converting an invalid Go string to UTF-16 would otherwise silently lose data.
func modifiedString(value, parameter string) ([]byte, error) {
	if !utf8.ValidString(value) {
		return nil, fmt.Errorf("parameter %s: invalid UTF-8", parameter)
	}
	b := cp.NewUtf8FromString(value).Raw
	if len(b) > 65535 {
		return nil, fmt.Errorf("parameter %s: encoded length %d exceeds u2", parameter, len(b))
	}
	return b, nil
}

type templateReplacement struct{ marker, value, parameter string }

func templateReplacements(params map[string]string, args []*ParamConfig, defaultParam string) ([]templateReplacement, error) {
	var out []templateReplacement
	for i, a := range args {
		v, ok := params[string(a.Name)]
		if !ok || v == "" {
			if defaultParam != "" && len(args) == 1 {
				v, ok = defaultParam, true
			} else if a.DefaultValue != "" {
				v, ok = a.DefaultValue, true
			}
		}
		if !ok {
			return nil, fmt.Errorf("missing param: %s", a.Name)
		}
		if _, e := modifiedString(v, string(a.Name)); e != nil {
			return nil, e
		}
		out = append(out, templateReplacement{fmt.Sprintf("{{param%d}}", i), v, string(a.Name)})
	}
	return out, nil
}

// replaceTemplateValues substitutes in one pass: inserted user data is never
// interpreted as another placeholder. The size check includes retained text.
func replaceTemplateValues(s string, replacements []templateReplacement) (string, []string, error) {
	pairs := make([]string, 0, len(replacements)*2)
	var names []string
	for _, r := range replacements {
		if strings.Contains(s, r.marker) {
			names = append(names, r.parameter)
		}
		pairs = append(pairs, r.marker, r.value)
	}
	if len(names) == 0 {
		return "", nil, nil
	}
	replaced := strings.NewReplacer(pairs...).Replace(s)
	if _, err := modifiedString(replaced, strings.Join(names, ",")); err != nil {
		return "", nil, err
	}
	return replaced, names, nil
}

func replaceTemplateString(s string, replacements []templateReplacement) ([]byte, bool, error) {
	replaced, names, err := replaceTemplateValues(s, replacements)
	if err != nil || len(names) == 0 {
		return nil, false, err
	}
	b, err := modifiedString(replaced, strings.Join(names, ","))
	if err != nil {
		return nil, true, err
	}
	return b, true, nil
}

// patchTaggedStrings is a constrained fallback for the shipped C3P0 templates,
// not a general serialization parser. Consume whole TC_STRING frames from left
// to right, so tag-like bytes inside their content are never treated as tags.
// Class-file constants are deliberately handled by the class parser instead.
func patchTaggedStrings(tpl []byte, replacements []templateReplacement) ([]byte, error) {
	var out bytes.Buffer
	found := make(map[string]bool)
	for i := 0; i < len(tpl); {
		if tpl[i] != yserx.TC_STRING || i+3 > len(tpl) {
			out.WriteByte(tpl[i])
			i++
			continue
		}
		n := int(binary.BigEndian.Uint16(tpl[i+1 : i+3]))
		end := i + 3 + n
		if end > len(tpl) {
			out.WriteByte(tpl[i])
			i++
			continue
		}
		s := string(tpl[i+3 : end])
		b, changed, e := replaceTemplateString(s, replacements)
		if e != nil {
			return nil, e
		}
		if changed {
			for _, r := range replacements {
				if strings.Contains(s, r.marker) {
					found[r.marker] = true
				}
			}
			out.WriteByte(yserx.TC_STRING)
			out.Write(yserx.IntTo2Bytes(len(b)))
			out.Write(b)
		} else {
			out.Write(tpl[i:end])
		}
		i = end
	}
	for _, r := range replacements {
		if !found[r.marker] {
			return nil, fmt.Errorf("parameter %s: placeholder %s not found", r.parameter, r.marker)
		}
	}
	return out.Bytes(), nil
}

func patchTCStringPlaceholder(tpl []byte, placeholder string, value []byte) ([]byte, error) {
	return patchTaggedStrings(tpl, []templateReplacement{{placeholder, string(value), placeholder}})
}

func patchTemplateRaw(tpl []byte, params map[string]string, args []*ParamConfig, defaultParam string) ([]byte, error) {
	r, e := templateReplacements(params, args, defaultParam)
	if e != nil {
		return nil, e
	}
	return patchTaggedStrings(tpl, r)
}

// generateRawTemplateGadget retains the config entry point, but prefers parsed
// objects. Only unparseable templates use the constrained raw fallback.
func generateRawTemplateGadget(gadgetName string, cfg *GadgetConfig, template []byte, params map[string]string, args []*ParamConfig, defaultParam string) (*JavaObject, error) {
	if gadgetName == "Jython" {
		if _, ok := params["name"]; ok {
			return nil, fmt.Errorf("Jython: unsupported parameter name; use code")
		}
	}
	replacements, e := templateReplacements(params, args, defaultParam)
	if e != nil {
		return nil, e
	}
	name := ""
	if cfg.RandomizeName != "" {
		var ok bool
		name, ok = params["name"]
		if !ok {
			name = string(randomLetters(len(cfg.RandomizeName)))
		}
		if e = classfilebuilder.ValidateClassInternalName(name); e != nil {
			return nil, fmt.Errorf("parameter name: %w", e)
		}
		if _, e = modifiedString(name, "name"); e != nil {
			return nil, e
		}
	}
	objs, parseErr := yserx.ParseJavaSerialized(template)
	if parseErr != nil {
		if name != "" {
			return nil, fmt.Errorf("randomize-name requires a parseable template: %w", parseErr)
		}
		patched, e := patchTaggedStrings(template, replacements)
		if e != nil {
			return nil, e
		}
		if !bytes.HasPrefix(patched, javaSerialMagic) {
			return nil, fmt.Errorf("invalid raw template for %s", gadgetName)
		}
		return verboseWrapper(&rawJavaObject{stream: patched[4:]}, AllGadgets[GadgetType(gadgetName)]), nil
	}
	if len(objs) == 0 {
		return nil, fmt.Errorf("empty template")
	}
	if name != "" && !patchTemplateName(objs, cfg.RandomizeName, name) {
		return nil, fmt.Errorf("parameter name: template marker %q not found", cfg.RandomizeName)
	}
	found := make(map[string]bool)
	mark := func(names []string) {
		for _, n := range names {
			for _, r := range replacements {
				if r.parameter == n {
					found[r.marker] = true
				}
			}
		}
	}
	for _, root := range objs {
		walkTemplateValues(root, func(v yserx.JavaSerializable) {
			if e != nil {
				return
			}
			switch o := v.(type) {
			case *yserx.JavaString:
				replaced, names, err := replaceTemplateValues(o.Value, replacements)
				if err != nil {
					e = err
					return
				}
				if len(names) > 0 {
					mark(names)
					o.Raw = []byte(replaced)
					o.Value = replaced
					o.Size = uint64(len(replaced))
				}
			case *yserx.JavaArray:
				if !o.Bytescode || len(o.Bytes) < 4 || binary.BigEndian.Uint32(o.Bytes) != 0xcafebabe {
					return
				}
				var c *cp.ClassObject
				c, e = cp.Parse(o.Bytes)
				if e != nil {
					return
				}
				if name != "" {
					if e = c.SetClassName(name); e != nil {
						return
					}
				}
				for _, constant := range c.ConstantPool {
					u, ok := constant.(*cp.ConstantUtf8Info)
					if !ok {
						continue
					}
					replaced, names, err := replaceTemplateValues(u.Value, replacements)
					if err != nil {
						e = err
						return
					}
					if len(names) > 0 {
						mark(names)
						u.SetString(replaced)
						if len(u.Raw) > 65535 {
							e = fmt.Errorf("parameter %s: encoded length %d exceeds u2", strings.Join(names, ","), len(u.Raw))
							return
						}
					}
				}
				b := c.Bytes()
				if uint64(len(b)) > uint64(^uint32(0)) {
					e = fmt.Errorf("class byte array length exceeds u4")
					return
				}
				// The existing helper keeps Bytes and Size synchronized.
				e = ReplaceByteArrayInJavaSerilizable(o, o.Bytes, b, 1)
			}
		})
	}
	if e != nil {
		return nil, e
	}
	for _, r := range replacements {
		if !found[r.marker] {
			return nil, fmt.Errorf("parameter %s: placeholder not found", r.parameter)
		}
	}
	return verboseWrapper(&templateObjects{objects: objs}, AllGadgets[GadgetType(gadgetName)]), nil
}

// patchTemplateName changes only TemplatesImpl._name, matching the field by its
// descriptor. A command that happens to equal the marker is not a name field.
func patchTemplateName(objs []yserx.JavaSerializable, old, new string) bool {
	if old == "" {
		return false
	}
	found := false
	for _, root := range objs {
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
						break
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
					s, ok := field.Object.(*yserx.JavaString)
					if !ok || s.Value != old {
						continue
					}
					s.Raw = []byte(new)
					s.Value = new
					s.Size = uint64(len(new))
					found = true
				}
			}
		})
	}
	return found
}

func classDetailsChain(d *yserx.JavaClassDetails) []*yserx.JavaClassDetails {
	var out []*yserx.JavaClassDetails
	seen := make(map[*yserx.JavaClassDetails]bool)
	for d != nil && !seen[d] {
		seen[d] = true
		out = append(out, d)
		switch s := d.SuperClass.(type) {
		case *yserx.JavaClassDesc:
			d = s.Detail
		case *yserx.JavaReference:
			return out
		default:
			return out
		}
	}
	return out
}

func randomLetters(n int) []byte {
	const letters = "abcdefghijklmnopqrstuvwxyz"
	out := make([]byte, n)
	buf := make([]byte, n)
	if _, err := crand.Read(buf); err != nil {
		for i := range out {
			out[i] = letters[i%len(letters)]
		}
		return out
	}
	for i := range out {
		out[i] = letters[int(buf[i])%len(letters)]
	}
	return out
}

// templateObjects preserves all top-level records (GWT has more than one).
type templateObjects struct{ objects []yserx.JavaSerializable }

func (o *templateObjects) Marshal(ctx *yserx.MarshalContext) []byte {
	var out []byte
	for _, v := range o.objects {
		out = append(out, v.Marshal(ctx)...)
	}
	return out
}

// walkTemplateValues follows containment, not handles or inferred field names.
// The presentation-oriented WalkJavaSerializableObject can stop early on
// Jython's referenced class descriptors; references contain no new wire values.
func walkTemplateValues(v yserx.JavaSerializable, visit func(yserx.JavaSerializable)) {
	visit(v)
	switch o := v.(type) {
	case *yserx.JavaObject:
		walkTemplateValues(o.Class, visit)
		for _, d := range o.ClassData {
			walkTemplateValues(d, visit)
		}
	case *yserx.JavaClassData:
		for _, f := range o.Fields {
			walkTemplateValues(f, visit)
		}
		for _, b := range o.BlockData {
			walkTemplateValues(b, visit)
		}
	case *yserx.JavaFieldValue:
		if o.Object != nil {
			walkTemplateValues(o.Object, visit)
		}
	case *yserx.JavaArray:
		walkTemplateValues(o.ClassDesc, visit)
		for _, f := range o.Values {
			walkTemplateValues(f, visit)
		}
	case *yserx.JavaClassDesc:
		if o.Detail != nil {
			for _, a := range o.Detail.Annotations {
				walkTemplateValues(a, visit)
			}
			if o.Detail.SuperClass != nil {
				walkTemplateValues(o.Detail.SuperClass, visit)
			}
		}
	}
}
