package yso

import (
	"bytes"

	"github.com/yaklang/yaklang/common/yserx"
)

// knownTemplateParseOptions returns the class-layout policy for shipped
// templates. It never affects generic parsing: only the C3P0
// PoolBackedDataSourceBase descriptor is switched to AnnotationOnly, because
// its writeObject writes custom block data before any default field values.
func knownTemplateParseOptions() yserx.ParseOptions {
	return yserx.ParseOptions{
		WriteObjectLayout: func(details *yserx.JavaClassDetails) yserx.WriteObjectLayout {
			if isC3P0PoolBackedDataSourceBase(details) {
				return yserx.AnnotationOnly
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
// structured raw-template pipeline in raw_template.go. C3P0 templates write a
// custom writeObject payload without calling defaultWriteObject, so they need
// the AnnotationOnly layout plus value walking. cfg.RawTemplate keeps routing
// GWT and Jython through the same structured pipeline. Legacy chains such as
// CommonsCollections5/6 and URLDNS keep their existing generic parse path.
func useKnownTemplateGenerator(gadgetName string, cfg *GadgetConfig) bool {
	switch gadgetName {
	case "C3P0", "C3P0_LowVer":
		return true
	}
	return cfg != nil && cfg.RawTemplate
}

const c3p0PoolBackedDataSourceBase = "com.mchange.v2.c3p0.impl.PoolBackedDataSourceBase"

var c3p0PoolBackedDataSourceBaseUID = []byte{0, 0, 0, 0, 0, 0, 0, 1}

var c3p0PoolBackedDataSourceBaseFields = []struct {
	name string
	typ  byte
}{
	{"numHelperThreads", yserx.JT_INT},
	{"connectionPoolDataSource", yserx.JT_OBJECT},
	{"dataSourceName", yserx.JT_OBJECT},
	{"extensions", yserx.JT_OBJECT},
	{"factoryClassLocation", yserx.JT_OBJECT},
	{"identityToken", yserx.JT_OBJECT},
	{"pcs", yserx.JT_OBJECT},
	{"vcs", yserx.JT_OBJECT},
}

// isC3P0PoolBackedDataSourceBase matches the exact descriptor shared by the
// C3P0 and C3P0_LowVer template families. Both variants only differ in the leaf
// class serialVersionUID, so this single descriptor covers all shipped
// templates. Anything else must keep the historical default-fields-first
// behavior.
func isC3P0PoolBackedDataSourceBase(details *yserx.JavaClassDetails) bool {
	if details == nil || details.IsNull {
		return false
	}
	if details.ClassName != c3p0PoolBackedDataSourceBase {
		return false
	}
	if !bytes.Equal(details.SerialVersion, c3p0PoolBackedDataSourceBaseUID) {
		return false
	}
	if details.Fields == nil || len(details.Fields.Fields) != len(c3p0PoolBackedDataSourceBaseFields) {
		return false
	}
	for i, expected := range c3p0PoolBackedDataSourceBaseFields {
		field := details.Fields.Fields[i]
		if field == nil || field.Name != expected.name || field.FieldType != expected.typ {
			return false
		}
	}
	return true
}
