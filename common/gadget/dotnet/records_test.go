package dotnet

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func mustHex(t *testing.T, s string) string {
	t.Helper()

	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("invalid test hex %q: %v", s, err)
	}

	return string(b)
}

func TestSerializationHeaderRecordToRecordBin(t *testing.T) {
	got, err := (SerializationHeaderRecord{RootID: 1, HeaderID: -1}).ToRecordBin()
	if err != nil {
		t.Fatalf("ToRecordBin: %v", err)
	}
	want := mustHex(t, "0001000000ffffffff0100000000000000")
	if got != want {
		t.Fatalf("header = % x, want % x", []byte(got), []byte(want))
	}
}

func TestBinaryObjectStringToRecordBin(t *testing.T) {
	got, err := (BinaryObjectString{ObjectID: 5, Value: "hello"}).ToRecordBin()
	if err != nil {
		t.Fatalf("ToRecordBin: %v", err)
	}
	want := mustHex(t, "06050000000568656c6c6f")
	if got != want {
		t.Fatalf("binary object string = % x, want % x", []byte(got), []byte(want))
	}
}

func TestMemberReferenceAndObjectNullToRecordBin(t *testing.T) {
	ref, err := (MemberReferenceRecord{IDRef: 7}).ToRecordBin()
	if err != nil {
		t.Fatalf("member reference: %v", err)
	}
	if ref != mustHex(t, "0907000000") {
		t.Fatalf("member reference = % x", []byte(ref))
	}

	null, err := (ObjectNullRecord{}).ToRecordBin()
	if err != nil {
		t.Fatalf("object null: %v", err)
	}
	if null != mustHex(t, "0a") {
		t.Fatalf("object null = % x", []byte(null))
	}
}

func TestMemberPrimitiveTypedToRecordBin(t *testing.T) {
	got, err := (MemberPrimitiveTypedRecord{
		PrimitiveTypeEnum: PrimitiveTypeEnum["Int32"],
		Value:             PrimitiveInt32(0x01020304),
	}).ToRecordBin()
	if err != nil {
		t.Fatalf("ToRecordBin: %v", err)
	}
	want := mustHex(t, "080804030201")
	if got != want {
		t.Fatalf("primitive typed = % x, want % x", []byte(got), []byte(want))
	}
}

func TestArraySinglePrimitiveToRecordBin(t *testing.T) {
	got, err := (ArraySinglePrimitiveRecord{
		PrimitiveTypeEnum: PrimitiveTypeEnum["Byte"],
		ArrayInfo:         ArrayInfo{ObjectID: 3, MemberCount: 3},
		Members:           "abc",
	}).ToRecordBin()
	if err != nil {
		t.Fatalf("ToRecordBin: %v", err)
	}
	want := mustHex(t, "0f030000000300000002616263")
	if got != want {
		t.Fatalf("array single primitive = % x, want % x", []byte(got), []byte(want))
	}
}

func TestBinaryLibraryAndClassInfoToBin(t *testing.T) {
	lib, err := (BinaryLibraryRecord{ID: 2, Library: "mscorlib"}).ToRecordBin()
	if err != nil {
		t.Fatalf("library: %v", err)
	}
	wantLib := mustHex(t, "0c02000000086d73636f726c6962")
	if lib != wantLib {
		t.Fatalf("binary library = % x, want % x", []byte(lib), []byte(wantLib))
	}

	classInfo := ClassInfo{ObjectID: 1, Name: "A", MemberNames: []string{"x"}}
	wantClassInfo := mustHex(t, "010000000141010000000178")
	if got := classInfo.ToBin(); got != wantClassInfo {
		t.Fatalf("class info = % x, want % x", []byte(got), []byte(wantClassInfo))
	}
}

func TestGetMemberTypeInfoAndToBin(t *testing.T) {
	info, err := getMemberTypeInfo(
		[]string{BinaryTypeString, BinaryTypePrimitive, BinaryTypeClass, BinaryTypePrimitiveArray},
		[]string{"a", "b", "c", "d"},
		[]any{PrimitiveTypeEnum["Int32"], ClassTypeInfo{TypeName: "System.Foo", LibraryID: 3}, PrimitiveTypeEnum["Byte"]},
	)
	if err != nil {
		t.Fatalf("getMemberTypeInfo: %v", err)
	}
	if len(info.BinaryTypeEnums) != 4 || len(info.AdditionalInfos) != 3 {
		t.Fatalf("unexpected member type info: %+v", info)
	}

	bin, err := info.ToBin()
	if err != nil {
		t.Fatalf("ToBin: %v", err)
	}
	// string, primitive(Int32), class(System.Foo, lib 3), primitive array(Byte)
	want := string([]byte{1, 0, 4, 7}) + string([]byte{byte(PrimitiveTypeEnum["Int32"])}) +
		lengthPrefixedString("System.Foo") + mustHex(t, "03000000") + string([]byte{byte(PrimitiveTypeEnum["Byte"])})
	if bin != want {
		t.Fatalf("member type info = % x, want % x", []byte(bin), []byte(want))
	}
}

func TestGetMemberTypeInfoErrors(t *testing.T) {
	if _, err := getMemberTypeInfo([]string{BinaryTypeString}, []string{"a", "b"}, nil); err == nil {
		t.Fatal("expected length mismatch error")
	}
	if _, err := getMemberTypeInfo([]string{"Bogus"}, []string{"a"}, nil); err == nil {
		t.Fatal("expected invalid member type error")
	}
	if _, err := getMemberTypeInfo([]string{BinaryTypePrimitive}, []string{"a"}, nil); err == nil {
		t.Fatal("expected missing additional info error")
	}

	info := MemberTypeInfo{BinaryTypeEnums: []int{0}, BinaryTypes: []string{BinaryTypePrimitive}, AdditionalInfos: []any{struct{}{}}}
	if _, err := info.ToBin(); err == nil {
		t.Fatal("expected unsupported additional info error")
	}
}

func TestClassWithMembersAndTypesToRecordBin(t *testing.T) {
	memberTypeInfo, err := getMemberTypeInfo([]string{BinaryTypeString}, []string{"x"}, nil)
	if err != nil {
		t.Fatalf("getMemberTypeInfo: %v", err)
	}
	record := ClassWithMembersAndTypesRecord{
		ClassInfo:      ClassInfo{ObjectID: 1, Name: "A", MemberCount: 1, MemberNames: []string{"x"}},
		MemberTypeInfo: memberTypeInfo,
		LibraryID:      2,
		MemberValues:   []any{BinaryObjectString{ObjectID: 3, Value: "hi"}},
	}

	got, err := record.ToRecordBin()
	if err != nil {
		t.Fatalf("ToRecordBin: %v", err)
	}
	want := mustHex(t, "0501000000014101000000017801020000000603000000026869")
	if got != want {
		t.Fatalf("class with members and types = % x, want % x", []byte(got), []byte(want))
	}
}

func TestSystemClassWithMembersAndTypesToRecordBin(t *testing.T) {
	memberTypeInfo, err := getMemberTypeInfo([]string{BinaryTypePrimitive}, []string{"v"}, []any{PrimitiveTypeEnum["Int32"]})
	if err != nil {
		t.Fatalf("getMemberTypeInfo: %v", err)
	}
	record := SystemClassWithMembersAndTypesRecord{
		ClassInfo:      ClassInfo{ObjectID: 9, Name: "S", MemberCount: 1, MemberNames: []string{"v"}},
		MemberTypeInfo: memberTypeInfo,
		MemberValues:   []any{PrimitiveInt32(-1)},
	}
	got, err := record.ToRecordBin()
	if err != nil {
		t.Fatalf("ToRecordBin: %v", err)
	}
	want := mustHex(t, "040900000001530100000001760008ffffffff")
	if got != want {
		t.Fatalf("system class = % x, want % x", []byte(got), []byte(want))
	}
}

func TestObjectNullMultiple256Range(t *testing.T) {
	if _, err := (ObjectNullMultiple256Record{NullCount: 256}).ToRecordBin(); err == nil {
		t.Fatal("expected NullCount out of range error")
	}
	got, err := (ObjectNullMultiple256Record{NullCount: 6}).ToRecordBin()
	if err != nil {
		t.Fatalf("ToRecordBin: %v", err)
	}
	if got != mustHex(t, "0d06") {
		t.Fatalf("object null multiple = % x", []byte(got))
	}
}

func TestRecordToXML(t *testing.T) {
	classInfo := ClassInfo{Name: "Demo", MemberNames: []string{"xml"}}
	memberTypeInfo := MemberTypeInfo{BinaryTypes: []string{BinaryTypeString}}

	node, err := (BinaryObjectString{ObjectID: 4, Value: "<x>"}).ToXML(classInfo, memberTypeInfo, BinaryLibraryRecord{}, 0, "a1")
	if err != nil {
		t.Fatalf("BinaryObjectString.ToXML: %v", err)
	}
	if node.ID != "ref-4" || node.Content != "&lt;x&gt;" {
		t.Fatalf("unexpected XML node: %+v", node)
	}

	ref, err := (MemberReferenceRecord{IDRef: 4}).ToXML(classInfo, memberTypeInfo, BinaryLibraryRecord{}, 0, "a1")
	if err != nil {
		t.Fatalf("MemberReferenceRecord.ToXML: %v", err)
	}
	if ref.HREF != "#ref-4" {
		t.Fatalf("unexpected href: %q", ref.HREF)
	}

	null, err := (ObjectNullRecord{}).ToXML(classInfo, memberTypeInfo, BinaryLibraryRecord{}, 0, "a1")
	if err != nil {
		t.Fatalf("ObjectNullRecord.ToXML: %v", err)
	}
	if null.XsiNull != "1" {
		t.Fatalf("unexpected null node: %+v", null)
	}

	if _, err := (ClassWithIDRecord{}).ToXML(classInfo, memberTypeInfo, BinaryLibraryRecord{}, 0, "a1"); err == nil {
		t.Fatal("expected not-implemented error")
	}
}

func TestNestedRecordErrorPropagation(t *testing.T) {
	record := ClassWithIDRecord{
		ObjectID:     1,
		MetadataID:   2,
		MemberValues: []any{ObjectNullMultiple256Record{NullCount: 999}},
	}
	if _, err := record.ToRecordBin(); err == nil {
		t.Fatal("expected nested NullCount error to propagate")
	}
}

func TestPackLittleEndianPrimitives(t *testing.T) {
	if got := (PrimitiveInt32(0x01020304)).PrimToString(); !bytes.Equal([]byte(got), []byte{0x04, 0x03, 0x02, 0x01}) {
		t.Fatalf("PrimitiveInt32 = % x", []byte(got))
	}
	if got := (PrimitiveInt16(-2)).PrimToString(); !bytes.Equal([]byte(got), []byte{0xfe, 0xff}) {
		t.Fatalf("PrimitiveInt16 = % x", []byte(got))
	}
	if got := (PrimitiveByte(0x7f)).PrimToString(); got != "\x7f" {
		t.Fatalf("PrimitiveByte = % x", []byte(got))
	}
}
