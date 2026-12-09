package dotnet

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// Primitives are a data type that can be one of a few different types.
// This implemented has been implementede on the ones that we have used so far.
// These are generally added as additionalinfo when there is a BinaryTypeEnum value passed
// as a member type for Primitive.
type Primitive interface {
	PrimToString() string
}

type (
	PrimitiveInt16      int
	PrimitiveInt32      int
	PrimitiveByte       byte
	PrimitiveByteString string
)

// packLittleInt16 packs an integer as a little-endian signed 16-bit value.
func packLittleInt16(n int) string {
	var buf [2]byte
	binary.LittleEndian.PutUint16(buf[:], uint16(int16(n)))

	return string(buf[:])
}

// packLittleInt32 packs an integer as a little-endian signed 32-bit value.
func packLittleInt32(n int) string {
	var buf [4]byte
	binary.LittleEndian.PutUint32(buf[:], uint32(int32(n)))

	return string(buf[:])
}

func (me PrimitiveInt16) PrimToString() string {
	return packLittleInt16(int(me))
}

// A placeholder for lesser-used objects such as Single
// Whatever you give it, will be placed in the stream exactly as given
// Can't just pass a string because it will get 'processed' as a lengthPrefixedString, this avoids that.
func (me PrimitiveByteString) PrimToString() string {
	return string(me)
}

func (me PrimitiveInt32) PrimToString() string {
	return packLittleInt32(int(me))
}

func (me PrimitiveByte) PrimToString() string {
	b := []byte{byte(me)}

	return string(b)
}

// Serialized objects are basically classes that are defined by a series of RecordTypes.
// All existing record types are defined here though all are not used for our purposes.
// ref https://docs.microsoft.com/en-us/openspecs/windows_protocols/ms-nrbf/954a0657-b901-4813-9398-4ec732fe8b32
var RecordTypeEnumMap = map[string]int{
	"SerializedStreamHeader":         0,
	"ClassWithId":                    1,
	"SystemClassWithMembers":         2,
	"ClassWithMembers":               3,
	"SystemClassWithMembersAndTypes": 4,
	"ClassWithMembersAndTypes":       5,
	"BinaryObjectString":             6,
	"BinaryArray":                    7,
	"MemberPrimitiveTyped":           8,
	"MemberReference":                9,
	"ObjectNull":                     10,
	"MessageEnd":                     11,
	"BinaryLibrary":                  12,
	"ObjectNullMultiple256":          13,
	"ObjectNullMultiple":             14,
	"ArraySinglePrimitive":           15,
	"ArraySingleObject":              16,
	"ArraySingleString":              17,
	"MethodCall":                     21,
	"MethodReturn":                   22,
}

// BinaryTypeEnumeration string constants.
const (
	BinaryTypePrimitive      = "Primitive"
	BinaryTypeString         = "String"
	BinaryTypeObject         = "Object"
	BinaryTypeSystemClass    = "SystemClass"
	BinaryTypeClass          = "Class"
	BinaryTypeObjectArray    = "ObjectArray"
	BinaryTypeStringArray    = "StringArray"
	BinaryTypePrimitiveArray = "PrimitiveArray"
)

// Commonly reused .NET assembly and class name strings.
const (
	mscorlibAssembly         = "mscorlib, Version=4.0.0.0, Culture=neutral, PublicKeyToken=b77a5c561934e089"
	systemDataAssembly       = "System.Data, Version=4.0.0.0, Culture=neutral, PublicKeyToken=b77a5c561934e089"
	delegateEntryClass       = "System.DelegateSerializationHolder+DelegateEntry"
	memberInfoHolderClass    = "System.Reflection.MemberInfoSerializationHolder"
	serializationFormatClass = "System.Data.SerializationFormat"
	memberAssemblyName       = "AssemblyName"
	memberClassName          = "ClassName"
	memberValueField         = "value__"
	memberTypeField          = "type"
	jsonTypeField            = "$type"
)

// Binary type information that is used to define the type of each member of the class being defined.
var BinaryTypeEnumerationMap = map[string]int{
	BinaryTypePrimitive:      0, // Needs Add Info
	BinaryTypeString:         1,
	BinaryTypeObject:         2,
	BinaryTypeSystemClass:    3, // Needs Add Info
	BinaryTypeClass:          4, // Needs Add Info
	BinaryTypeObjectArray:    5,
	BinaryTypeStringArray:    6,
	BinaryTypePrimitiveArray: 7, // Needs Add Info
}

// The Primitive Type, must be added to additionalInfo array for each primitive class member that was defined in MemberTypes for a given object.
// https://docs.microsoft.com/en-us/openspecs/windows_protocols/ms-nrbf/4e77849f-89e3-49db-8fb9-e77ee4bc7214
var PrimitiveTypeEnum = map[string]int{
	"Boolean": 1,
	"Byte":    2,
	"Char":    3,
	// there is no 4 per https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-nrbf/4e77849f-89e3-49db-8fb9-e77ee4bc7214
	"Decimal":  5,
	"Double":   6,
	"Int16":    7,
	"Int32":    8,
	"Int64":    9,
	"SByte":    10,
	"Single":   11,
	"TimeSpan": 12,
	"DateTime": 13,
	"UInt16":   14,
	"UInt32":   15,
	"UInt64":   16,
	"Null":     17,
	"String":   18,
}

// Contains metadata about a class, used for ClassWithMembersAndTypesRecords and SystemClassWithMembersAndTypesRecords.
type ClassInfo struct {
	ObjectID int
	// Needs to be length-prefixed when used
	Name string
	// should match len(MemberNames)
	MemberCount int
	// Exactly what it sounds like.
	MemberNames []string
}

// Class library metadata, sometimes used as additionalinfo value to define the library a class belongs to.
// This is used when a Class is a membervalue for another class.
type ClassTypeInfo struct {
	TypeName  string
	LibraryID int
}

// Defines the types and additional info about the members themselves. used for ClassWithMembersAndTypesRecords and SystemClassWithMembersAndTypesRecords
// ref: https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-nrbf/aa509b5a-620a-4592-a5d8-7e9613e0a03e
type MemberTypeInfo struct {
	BinaryTypeEnums []int
	BinaryTypes     []string // for convenience not part of the 'official' data structure per MSDN
	AdditionalInfos []any
}

// Self-explanatory, checks if given BinaryTypeEnum expects additionalInfo so that the function can retrieve a value from that array.
func needsAdditionalInfo(inType string) bool {
	switch inType {
	case BinaryTypeClass:
		return true
	case BinaryTypeSystemClass:
		return true
	case BinaryTypePrimitive:
		return true
	case BinaryTypePrimitiveArray:
		return true
	default:
		return false
	}
}

// This is Basically a constructor to build MemberTypeInfo into a binary string as expected by the serialization format.
// This uses a constructor because there is validation we want to perform such as length checking and ensuring the provided types are valid.
// ref: https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-nrbf/aa509b5a-620a-4592-a5d8-7e9613e0a03e
func getMemberTypeInfo(memberTypes []string, memberNames []string, additionalInfo []any) (MemberTypeInfo, error) {
	// NOTE: the members param is just being used here for length validation since it's a separate object from the corresponding ClassInfo
	if len(memberNames) != len(memberTypes) {
		return MemberTypeInfo{}, fmt.Errorf("dotnet: length mismatch between memberTypes (%d) and members (%d)", len(memberTypes), len(memberNames))
	}
	addInfoIndex := 0
	memberTypeInfo := MemberTypeInfo{}

	// build the binary array string of binarytypeenums, which will basically be of type []byte{type0,type1,typeN}
	for _, memberType := range memberTypes {
		val, ok := BinaryTypeEnumerationMap[memberType] // Ensuring that they're valid types
		if !ok {
			return MemberTypeInfo{}, fmt.Errorf("dotnet: invalid member type %q (names: %q, all types: %v)", memberType, memberNames, memberTypes)
		}

		memberTypeInfo.BinaryTypes = append(memberTypeInfo.BinaryTypes, memberType)
		memberTypeInfo.BinaryTypeEnums = append(memberTypeInfo.BinaryTypeEnums, val)

		if needsAdditionalInfo(memberType) {
			if len(additionalInfo) < addInfoIndex+1 {
				return MemberTypeInfo{}, fmt.Errorf("dotnet: not enough additionalInfo values provided for member type %q (got %d)", memberType, len(additionalInfo))
			}
			addInfo := additionalInfo[addInfoIndex]
			addInfoIndex++
			memberTypeInfo.AdditionalInfos = append(memberTypeInfo.AdditionalInfos, addInfo)
		}
	}

	return memberTypeInfo, nil
}

// Gives us the expected expected binary string representation.
// MemberTypeInfo output order: byteTypeEnums[]byte + []AdditionalInfo.
func (memberTypeInfo MemberTypeInfo) ToBin() (string, error) {
	// build the array of binarytypeenums
	var binTypeEnumsBuilder strings.Builder
	for _, v := range memberTypeInfo.BinaryTypeEnums {
		binTypeEnumsBuilder.WriteString(string(byte(v)))
	}
	dataSequence := binTypeEnumsBuilder.String()

	var dataSequenceSb201 strings.Builder
	for _, addInfo := range memberTypeInfo.AdditionalInfos {
		if addInfo == nil {
			return "", fmt.Errorf("dotnet: nil additional info provided")
		}

		typeInt, ok := addInfo.(int) // it seems these are primitive type enum values
		if ok {
			dataSequenceSb201.WriteString(string(byte(typeInt)))

			continue
		}

		stringInput, ok := addInfo.(string)
		if ok {
			dataSequenceSb201.WriteString(lengthPrefixedString(stringInput))

			continue
		}

		// handling ClassTypeInfo used for 'Class' type
		classTypeInfo, ok := addInfo.(ClassTypeInfo)
		if ok {
			dataSequenceSb201.WriteString(lengthPrefixedString(classTypeInfo.TypeName))
			dataSequenceSb201.WriteString(packLittleInt32(classTypeInfo.LibraryID))

			continue
		}

		return "", fmt.Errorf("dotnet: unsupported additional info type %T", addInfo)
	}
	dataSequence += dataSequenceSb201.String()

	return dataSequence, nil
}

// returns all but the last item in the class name
// obj.Name = "Microsoft.VisualStudio.Text.Formatting.TextFormattingRunProperties"
// obj.GetLeadingClassName(className) == "Microsoft.VisualStudio.Text.Formatting".
func (classInfo ClassInfo) GetLeadingClassName() string {
	split := strings.Split(classInfo.Name, ".")
	sLen := len(split)
	if sLen < 2 {
		return classInfo.Name
	}

	return strings.Join(split[:len(split)-1], ".")
}

// returns only the last item in the class name
// obj.Name = "Microsoft.VisualStudio.Text.Formatting.TextFormattingRunProperties"
// obj.GetLeadingClassName(className) == "TextFormattingRunProperties".
func (classInfo ClassInfo) GetBaseClassName() string {
	split := strings.Split(classInfo.Name, ".")
	sLen := len(split)
	if sLen == 0 {
		return classInfo.Name
	}

	return split[sLen-1]
}

// Gives us the expected expected binary string representation.
// ref: https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-nrbf/0a192be0-58a1-41d0-8a54-9c91db0ab7bf
func (classInfo ClassInfo) ToBin() string {
	objectIDString := packLittleInt32(classInfo.ObjectID)
	memberCountString := packLittleInt32(len(classInfo.MemberNames))

	var memberNamesStringBuilder strings.Builder
	for _, memberName := range classInfo.MemberNames {
		memberNamesStringBuilder.WriteString(lengthPrefixedString(memberName))
	}
	memberNamesString := memberNamesStringBuilder.String()

	return objectIDString + lengthPrefixedString(classInfo.Name) + memberCountString + memberNamesString
}
