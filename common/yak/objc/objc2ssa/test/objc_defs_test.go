package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func objcStructFields(t *testing.T, typ ssa.Type) map[string]ssa.Type {
	t.Helper()
	obj := ssa.UnderlyingObjectType(typ)
	require.NotNil(t, obj, "type must be a struct/object")
	fields := make(map[string]ssa.Type, len(obj.Keys))
	for i, key := range obj.Keys {
		if i < len(obj.FieldTypes) {
			fields[key.String()] = obj.FieldTypes[i]
		}
	}
	return fields
}

func TestObjCDefsExpandsInheritedIvarLayout(t *testing.T) {
	src := `
@interface DefsBase : NSObject {
@public
    int baseValue;
    float ratio;
}
@end

@interface DefsChild : DefsBase {
@public
    double extra;
    id ref;
}
@end

@implementation DefsBase
@end

@implementation DefsChild
@end

struct DefsChildLayout {
    @defs(DefsChild);
};

int ReadDefsLayout(struct DefsChildLayout *layout) {
    layout->extra = 7.0;
    return layout->baseValue + (int)layout->ratio + (int)layout->extra;
}

int InlineDefsLayout(DefsChild *child) {
    return ((struct { @defs(DefsChild); } *)child)->baseValue;
}
`
	progs := compileObjCProject(t, map[string]string{"defs.m": src})
	prog := progs[0]
	layout := prog.Program.GetBluePrint("DefsChildLayout")
	require.NotNil(t, layout, "@defs layout struct blueprint must exist")
	fields := objcStructFields(t, layout.Container().GetType())
	for _, name := range []string{"isa", "baseValue", "ratio", "extra", "ref"} {
		require.Containsf(t, fields, name, "field %q must expand from @defs(DefsChild)", name)
	}
	require.Equal(t, ssa.NumberTypeKind, fields["baseValue"].GetTypeKind())
	require.Equal(t, ssa.NumberTypeKind, fields["ratio"].GetTypeKind())
	require.Equal(t, ssa.NumberTypeKind, fields["extra"].GetTypeKind())

	readFn := prog.Program.GetFunction("ReadDefsLayout", "")
	require.NotNil(t, readFn)
	require.True(t, readFn.IsFinished())
	inlineFn := prog.Program.GetFunction("InlineDefsLayout", "")
	require.NotNil(t, inlineFn)
	require.True(t, inlineFn.IsFinished())
}
