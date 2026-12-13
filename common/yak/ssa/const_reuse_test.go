package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func TestPlaceholderConstantsReuseWithinSourceOccurrence(t *testing.T) {
	p := newResidentDeltaProgram(t)
	defer closeUnsavedFlushFixture(t, p)()
	b := p.GetAndCreateFunctionBuilder("", "placeholder-reuse")
	ed := memedit.NewMemEditor("object.field; other.field")
	b.CurrentRange = memedit.NewRangeFromOffsets(ed, 0, 12)
	first := b.EmitConstInstPlaceholder("field")
	before := len(b.CurrentBlock.Insts)
	for i := 0; i < 100; i++ {
		b.CurrentRange = memedit.NewRangeFromOffsets(ed, 0, 12)
		require.Same(t, first, b.EmitConstInstPlaceholder("field"))
	}
	require.Len(t, b.CurrentBlock.Insts, before, "reuse must not append the same instruction repeatedly")
	require.NotSame(t, first, b.EmitConstInst("field"), "a source literal has a separate identity from an internal key")
	first.SetExtern(true)
	require.NotSame(t, first, b.EmitConstInstPlaceholder("field"), "mutated placeholders must not be reused")
	b.CurrentRange = memedit.NewRangeFromOffsets(ed, 14, 25)
	other := b.EmitConstInstPlaceholder("field")
	require.NotEqual(t, first.GetId(), other.GetId(), "different source occurrences must retain precise ranges")
	require.Equal(t, 0, first.GetRange().GetStartOffset())
	require.Equal(t, 14, other.GetRange().GetStartOffset())
	otherBuilder := p.GetAndCreateFunctionBuilder("", "other")
	otherBuilder.CurrentRange = memedit.NewRangeFromOffsets(ed, 0, 12)
	require.NotEqual(t, first.GetId(), otherBuilder.EmitConstInstPlaceholder("field").GetId(), "owners must remain distinct")
	otherBuilder.Finish()
	b.Finish()
}

func TestProgramLineCountCountsSourceOnce(t *testing.T) {
	p := newResidentDeltaProgram(t)
	defer closeUnsavedFlushFixture(t, p)()
	ed := memedit.NewMemEditor("package main\nfunc main() {}\n")
	ed.SetUrl("main.go")
	for i := 0; i < 3; i++ {
		p.PushEditor(ed)
		p.PopEditor(true)
	}
	require.Equal(t, ed.GetLineCount(), p.LineCount, "lazy import linking must not count the same source a second time")
}

func TestReloadedConstantKeepsClassificationAndUnary(t *testing.T) {
	p := newResidentDeltaProgram(t)
	defer closeUnsavedFlushFixture(t, p)()
	b := p.GetAndCreateFunctionBuilder("", "const-codec")
	placeholder := b.EmitConstInstPlaceholder("field")
	normal := b.EmitConstInstWithUnary(42, -1)
	b.Finish()
	require.NoError(t, p.Cache.instructions.residentCache.Flush(false))
	for _, v := range []*ConstInst{placeholder, normal} {
		loaded, ok := ToConstInst(p.Cache.GetInstruction(v.GetId()))
		require.True(t, ok)
		require.Equal(t, v.ConstType, loaded.ConstType)
		require.Equal(t, v.Unary, loaded.Unary)
		loaded.SetExtern(true)
	}
	require.NoError(t, p.Cache.instructions.residentCache.Flush(false))
	row := ssadb.GetIrCodeItemById(ssadb.GetDB(), p.Name, placeholder.GetId())
	require.Equal(t, string(ConstTypePlaceholder), row.ConstType, "late updates must not erase classification")
}

func TestEntryPlaceholdersSurviveUnitRelease(t *testing.T) {
	for _, entry := range []FunctionName{MainFunctionName, InitFunctionName} {
		t.Run(string(entry), func(t *testing.T) {
			p := newSplitWriteProgram(t)
			b := p.GetAndCreateFunctionBuilder("", string(entry))
			ed := memedit.NewMemEditor("alpha.entry\nbeta.entry")
			for _, span := range [][2]int{{0, 0}, {0, 11}, {12, 22}} {
				b.CurrentRange = memedit.NewRangeFromOffsets(ed, span[0], span[1])
				first := b.EmitConstInstPlaceholder("entry")
				other := b.EmitConstInstPlaceholder("other")
				for i := 0; i < 2; i++ {
					p.Cache.FlushCompileUnit("wave")
					p.Cache.FlushInstructionSaver()
					p.ReleasePersistedOrdinaryValues()
					b.CurrentRange = memedit.NewRangeFromOffsets(ed, span[0], span[1])
					require.Same(t, first, b.EmitConstInstPlaceholder("entry"))
					require.Same(t, other, b.EmitConstInstPlaceholder("other"))
				}
				first.SetExtern(true)
				require.NotSame(t, first, b.EmitConstInstPlaceholder("entry"))
			}
			b.Finish()
			require.Nil(t, b.placeholderConstants.Load())
			require.NoError(t, p.Cache.SaveToDatabase())
		})
	}
}

func TestNumericConstantRoundTrip(t *testing.T) {
	p := newResidentDeltaProgram(t)
	defer closeUnsavedFlushFixture(t, p)()
	b := p.GetAndCreateFunctionBuilder("", "numeric-round-trip")
	var values []*ConstInst
	for _, raw := range []any{
		int(116), byte('t'), rune('t'), int64(116), uint64(116), "116",
		int8(-128), int16(-1234), int32(-2147483648), int64(-1 << 63),
		uint(42), uint16(65535), uint32(1<<32 - 1), uint64(1 << 63), ^uint64(0),
		float32(0.1), float64(0.1), true, "", "\x00", "a\x00b", "\xff\x80",
	} {
		for _, value := range []*ConstInst{b.EmitConstInst(raw), b.EmitConstInstPlaceholder(raw)} {
			require.Equal(t, raw, value.GetRawValue())
			values = append(values, value)
		}
	}
	b.Finish()
	for pass := 0; pass < 2; pass++ {
		require.NoError(t, p.Cache.instructions.residentCache.Flush(false))
		for _, v := range values {
			loaded, ok := ToConstInst(p.Cache.GetInstruction(v.GetId()))
			require.True(t, ok)
			require.Equal(t, v.GetRawValue(), loaded.GetRawValue(), "%T / %s", v.GetRawValue(), v.ConstType)
			require.Equal(t, v.ConstType, loaded.ConstType)
			loaded.SetExtern(pass == 0)
		}
	}
}
func TestNumericConstantLegacyAndInvalidWidth(t *testing.T) {
	for _, tc := range []struct {
		text string
		want any
	}{
		{"42", int64(42)}, {"18446744073709551615", ^uint64(0)}, {"18446744073709551616", "18446744073709551616"}, {"broken", "broken"},
	} {
		v := &ssadb.IrConstValue{Kind: ssadb.IrConstKindInt64, Text: tc.text}
		require.Equal(t, tc.want, v.Raw())
	}
	for _, tc := range []struct {
		text, kind string
		want       any
	}{
		{"-1", "uint8", int64(-1)}, {"256", "uint8", int64(256)}, {"128", "int8", int64(128)},
		{"32768", "int16", int64(32768)}, {"1", "future", int64(1)}, {"18446744073709551615", "int32", ^uint64(0)},
	} {
		row := &ssadb.IrCode{ConstType: string(ConstTypePlaceholder)}
		row.SetExtraInfo(map[string]any{"const_integer": tc.text, "const_number_type": tc.kind})
		restored := &ConstInst{}
		unmarshalExtraInformation(nil, restored, row)
		require.Equal(t, tc.want, restored.GetRawValue())
	}
}


func TestEmitConstInstWithBasicType(t *testing.T) {
	p := newProgramWithTTL(t.Name(), 0, ProgramCacheMemory, filesys.NewVirtualFs())
	defer p.Cache.CloseWithoutSave()
	b := p.GetAndCreateFunctionBuilder("", "typed")
	narrow := NewBasicType(NumberTypeKind, "i16")
	wide := NewBasicType(NumberTypeKind, "i64")
	x := b.EmitConstInstWithBasicType(int64(17), narrow)
	y := b.EmitConstInstWithBasicType(int64(17), wide)
	require.True(t, x.IsNormalConst())
	require.True(t, y.IsNormalConst())
	require.NotEqual(t, x.GetId(), y.GetId())
	require.Same(t, narrow, x.GetType())
	require.Same(t, wide, y.GetType())
	require.Equal(t, int64(17), x.GetRawValue())
	ids, ok := p.Cache.indexes.consts.Get(x.String())
	require.True(t, ok)
	require.Contains(t, ids, x.GetId())
	require.Contains(t, ids, y.GetId())
	x.SetTypeExact(wide)
	require.Same(t, wide, y.GetType())
	z := b.EmitConstInstWithBasicType("text", nil)
	require.Equal(t, StringTypeKind, z.GetType().GetTypeKind())
	b.Finish()
}

