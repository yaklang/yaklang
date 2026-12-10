package yso

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"sync"

	"github.com/yaklang/yaklang/common/yserx"
	"github.com/yaklang/yaklang/common/yso/resources"
)

// templateLayoutsPath 是描述符布局规则在 XOR 编码资源中的位置。
// 规则放在 resources/static/template_layouts.json，避免 class 名和字段名
// 以明文字符串形式出现在二进制字符串表里。
const templateLayoutsPath = "static/template_layouts.json"

// WriteObjectLayout 名称，对应 yserx 的布局策略。
const (
	layoutAnnotationOnly              = "annotation_only"
	layoutDefaultFieldsThenAnnotation = "default_fields_then_annotation"
)

// templateLayoutField 是描述符字段定义。type 使用 Java 字段类型描述符
// （"I" = int，"L" = object）。
type templateLayoutField struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// templateLayoutRule 描述一个需要特殊 writeObject 布局的类描述符。
// 只有完全匹配 class 名、serialVersionUID 和字段序列时规则才生效，
// 避免影响通用解析路径。
type templateLayoutRule struct {
	ClassName         string                `json:"class_name"`
	SerialVersionUID  uint64                `json:"serial_version_uid"`
	WriteObjectLayout string                `json:"write_object_layout"`
	Fields            []templateLayoutField `json:"fields"`

	serialVersion []byte
	fieldTypes    []byte
}

var (
	templateLayoutsOnce sync.Once
	templateLayouts     []*templateLayoutRule
)

// loadTemplateLayouts 从 XOR 编码的 embed 资源中加载描述符布局规则（只加载一次）。
func loadTemplateLayouts() []*templateLayoutRule {
	templateLayoutsOnce.Do(func() {
		resources.InitEmbedFS()
		raw, err := resources.YsoResourceFS.ReadFile(templateLayoutsPath)
		if err != nil {
			panic("read " + templateLayoutsPath + " failed: " + err.Error())
		}
		var file struct {
			Layouts []*templateLayoutRule `json:"layouts"`
		}
		if err := json.Unmarshal(raw, &file); err != nil {
			panic("unmarshal " + templateLayoutsPath + " failed: " + err.Error())
		}
		for _, rule := range file.Layouts {
			if rule == nil {
				continue
			}
			rule.serialVersion = make([]byte, 8)
			binary.BigEndian.PutUint64(rule.serialVersion, rule.SerialVersionUID)
			rule.fieldTypes = make([]byte, len(rule.Fields))
			for i, field := range rule.Fields {
				code, ok := javaFieldTypeCode(field.Type)
				if !ok {
					panic("unsupported field type " + field.Type + " in " + templateLayoutsPath)
				}
				rule.fieldTypes[i] = code
			}
		}
		templateLayouts = file.Layouts
	})
	return templateLayouts
}

// javaFieldTypeCode 把 Java 字段类型描述符映射成 yserx 的字段类型码。
func javaFieldTypeCode(descriptor string) (byte, bool) {
	switch descriptor {
	case "B":
		return yserx.JT_BYTE, true
	case "C":
		return yserx.JT_CHAR, true
	case "D":
		return yserx.JT_DOUBLE, true
	case "F":
		return yserx.JT_FLOAT, true
	case "I":
		return yserx.JT_INT, true
	case "J":
		return yserx.JT_LONG, true
	case "S":
		return yserx.JT_SHORT, true
	case "Z":
		return yserx.JT_BOOL, true
	case "[":
		return yserx.JT_ARRAY, true
	case "L":
		return yserx.JT_OBJECT, true
	}
	return 0, false
}

// writeObjectLayout 返回规则声明的布局策略，未声明或未知时使用历史默认行为。
func (r *templateLayoutRule) writeObjectLayout() yserx.WriteObjectLayout {
	if r != nil && r.WriteObjectLayout == layoutAnnotationOnly {
		return yserx.AnnotationOnly
	}
	return yserx.DefaultFieldsThenAnnotation
}

// matches 判断描述符是否与规则完全一致。
func (r *templateLayoutRule) matches(details *yserx.JavaClassDetails) bool {
	if r == nil || details == nil || details.IsNull {
		return false
	}
	if details.ClassName != r.ClassName {
		return false
	}
	if !bytes.Equal(details.SerialVersion, r.serialVersion) {
		return false
	}
	if len(r.Fields) == 0 {
		return details.Fields == nil || len(details.Fields.Fields) == 0
	}
	if details.Fields == nil || len(details.Fields.Fields) != len(r.Fields) {
		return false
	}
	for i, expected := range r.Fields {
		field := details.Fields.Fields[i]
		if field == nil || field.Name != expected.Name || field.FieldType != r.fieldTypes[i] {
			return false
		}
	}
	return true
}

// matchTemplateLayout 返回第一个匹配的描述符规则，没有匹配时返回 nil。
func matchTemplateLayout(details *yserx.JavaClassDetails) *templateLayoutRule {
	for _, rule := range loadTemplateLayouts() {
		if rule.matches(details) {
			return rule
		}
	}
	return nil
}

// knownTemplateParseOptions returns the class-layout policy for shipped
// templates. It never affects generic parsing: only descriptors declared in
// resources/static/template_layouts.json (currently the C3P0 data-source
// descriptor family) are switched to AnnotationOnly, because their writeObject
// writes custom block data before any default field values.
func knownTemplateParseOptions() yserx.ParseOptions {
	return yserx.ParseOptions{
		WriteObjectLayout: func(details *yserx.JavaClassDetails) yserx.WriteObjectLayout {
			if rule := matchTemplateLayout(details); rule != nil {
				return rule.writeObjectLayout()
			}
			return yserx.DefaultFieldsThenAnnotation
		},
	}
}

// parseKnownTemplate parses a shipped gadget template with the known layout
// policy. Callers must not use it for arbitrary caller-supplied bytes.
func parseKnownTemplate(raw []byte) ([]yserx.JavaSerializable, error) {
	return yserx.ParseJavaSerializedWithOptions(raw, knownTemplateParseOptions())
}

// useKnownTemplateGenerator reports whether a gadget is generated through the
// structured raw-template pipeline in raw_template.go. Gadgets whose template
// descriptor needs the AnnotationOnly layout declare `raw-template: true` in
// resources/static/config.yaml, so no gadget name is hardcoded here.
// Legacy chains such as CommonsCollections5/6 and URLDNS keep their existing
// generic parse path.
func useKnownTemplateGenerator(gadgetName string, cfg *GadgetConfig) bool {
	return cfg != nil && cfg.RawTemplate
}
