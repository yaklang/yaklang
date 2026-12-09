package dotnet

import (
	"encoding/base64"
	"fmt"
	"strings"
)

type Record interface {
	GetRecordType() int
	ToRecordBin() (string, error)
	// TOXML impls, exist to convert a given record into the expected SOAP XML element for the SOAP formatter. Not all records have been implemented.
	ToXML(ClassInfo, MemberTypeInfo, BinaryLibraryRecord, int, string) (MemberNode, error)
}

type MemberPrimitiveTypedRecord struct {
	PrimitiveTypeEnum int
	Value             Primitive
}

type BinaryArrayRecord struct {
	ObjectID            int
	BinaryArrayTypeEnum int // 1byte
	Rank                int
	Lengths             []int
	LowerBounds         []int
	TypeEnum            int // 1byte
	AdditionalTypeInfo  []any
}

type ClassWithIDRecord struct {
	ObjectID     int
	MetadataID   int
	MemberValues []any
}

type BinaryLibraryRecord struct {
	ID      int
	Library string
}

type SystemClassWithMembersAndTypesRecord struct {
	ClassInfo      ClassInfo
	MemberTypeInfo MemberTypeInfo
	MemberValues   []any
}

type ClassWithMembersAndTypesRecord struct {
	ClassInfo      ClassInfo
	MemberTypeInfo MemberTypeInfo
	LibraryID      int
	MemberValues   []any
	BinaryLibrary  BinaryLibraryRecord // Not _really_ supposed to be here per MSDN but I placed it here for convenience
}

type SerializationHeaderRecord struct {
	HeaderID int
	RootID   int
}

type MemberReferenceRecord struct {
	IDRef int
}

type ObjectNullMultiple256Record struct {
	NullCount int
}

type ObjectNullRecord struct{}

type BinaryObjectString struct {
	ObjectID int
	Value    string
}

type ArrayInfo struct {
	ObjectID    int
	MemberCount int
}

type ArraySinglePrimitiveRecord struct {
	PrimitiveTypeEnum int
	ArrayInfo         ArrayInfo
	Members           string // this will be a hex byte string "\x00\xwhatever"
}

type ArraySingleStringRecord struct {
	ArrayInfo ArrayInfo
	Members   []any
}

type ArraySingleObjectRecord struct {
	ArrayInfo ArrayInfo
	Members   []any
}

func (objectNullMultiple256Record ObjectNullMultiple256Record) GetRecordType() int {
	return RecordTypeEnumMap["ObjectNullMultiple256"]
}

func (arraySinglePrimitiveRecord ArraySinglePrimitiveRecord) GetRecordType() int {
	return RecordTypeEnumMap["ArraySinglePrimitive"]
}

func (binaryArrayRecord BinaryArrayRecord) GetRecordType() int {
	return RecordTypeEnumMap["BinaryArray"]
}

func (arraySingleObjectRecord ArraySingleObjectRecord) GetRecordType() int {
	return RecordTypeEnumMap["ArraySingleObject"]
}

func (arraySingleStringRecord ArraySingleStringRecord) GetRecordType() int {
	return RecordTypeEnumMap["ArraySingleString"]
}

func (classWithIDRecord ClassWithIDRecord) GetRecordType() int {
	return RecordTypeEnumMap["ClassWithId"]
}

func (binaryObjectString BinaryObjectString) GetRecordType() int {
	return RecordTypeEnumMap["BinaryObjectString"]
}

func (classWithMembersAndTypesRecord ClassWithMembersAndTypesRecord) GetRecordType() int {
	return RecordTypeEnumMap["ClassWithMembersAndTypes"]
}

func (systemClassWithMembersAndTypesRecord SystemClassWithMembersAndTypesRecord) GetRecordType() int {
	return RecordTypeEnumMap["SystemClassWithMembersAndTypes"]
}

func (serializationHeaderRecord SerializationHeaderRecord) GetRecordType() int {
	return RecordTypeEnumMap["SerializedStreamHeader"]
}

func (binaryLibraryRecord BinaryLibraryRecord) GetRecordType() int {
	return RecordTypeEnumMap["BinaryLibrary"]
}

func (memberReferenceRecord MemberReferenceRecord) GetRecordType() int {
	return RecordTypeEnumMap["MemberReference"]
}

func (memberPrimitiveTypedRecord MemberPrimitiveTypedRecord) GetRecordType() int {
	return RecordTypeEnumMap["MemberPrimitiveTyped"]
}

func (objectNullRecord ObjectNullRecord) GetRecordType() int {
	return RecordTypeEnumMap["ObjectNull"]
}

// This one is different from the other recordbecause it usually is not processed within the 'context' of the member values, and needs to be called with information that is not present.
// These records are usually appended outside of the membervalues.
func (arraySinglePrimitiveRecord ArraySinglePrimitiveRecord) ToXMLBespoke() (ClassDataNode, error) {
	classDataNode := ClassDataNode{}
	classDataNode.XMLName.Local = "SOAP-ENC:Array"
	classDataNode.ID = fmt.Sprintf("ref-%d", arraySinglePrimitiveRecord.ArrayInfo.ObjectID)
	classDataNode.addAttribute("xsi:type", "SOAP-ENC:base64")

	// encode to match xsi:type
	classDataNode.Content = base64.StdEncoding.EncodeToString([]byte(arraySinglePrimitiveRecord.Members))

	return classDataNode, nil
}

func (arraySinglePrimitiveRecord ArraySinglePrimitiveRecord) ToXML(_ ClassInfo, _ MemberTypeInfo, _ BinaryLibraryRecord, _ int, _ string) (MemberNode, error) {
	return MemberNode{}, fmt.Errorf("dotnet: ToXML for ArraySinglePrimitiveRecord cannot be used, call ToXMLBespoke() instead")
}

func (objectNullMultiple256Record ObjectNullMultiple256Record) ToXML(_ ClassInfo, _ MemberTypeInfo, _ BinaryLibraryRecord, _ int, _ string) (MemberNode, error) {
	return MemberNode{}, fmt.Errorf("dotnet: ToXML for ObjectNullMultiple256Record not implemented")
}

func (memberPrimitiveTypedRecord MemberPrimitiveTypedRecord) ToXML(_ ClassInfo, _ MemberTypeInfo, _ BinaryLibraryRecord, _ int, _ string) (MemberNode, error) {
	return MemberNode{}, fmt.Errorf("dotnet: ToXML for MemberPrimitiveTypedRecord not implemented")
}

func (binaryArrayRecord BinaryArrayRecord) ToXML(_ ClassInfo, _ MemberTypeInfo, _ BinaryLibraryRecord, _ int, _ string) (MemberNode, error) {
	return MemberNode{}, fmt.Errorf("dotnet: ToXML for BinaryArrayRecord not implemented")
}

func (arraySingleObjectRecord ArraySingleObjectRecord) ToXML(_ ClassInfo, _ MemberTypeInfo, _ BinaryLibraryRecord, _ int, _ string) (MemberNode, error) {
	return MemberNode{}, fmt.Errorf("dotnet: ToXML for ArraySingleObjectRecord not implemented")
}

func (arraySingleStringRecord ArraySingleStringRecord) ToXML(_ ClassInfo, _ MemberTypeInfo, _ BinaryLibraryRecord, _ int, _ string) (MemberNode, error) {
	return MemberNode{}, fmt.Errorf("dotnet: ToXML for ArraySingleStringRecord not implemented")
}

func (classWithIDRecord ClassWithIDRecord) ToXML(_ ClassInfo, _ MemberTypeInfo, _ BinaryLibraryRecord, _ int, _ string) (MemberNode, error) {
	return MemberNode{}, fmt.Errorf("dotnet: ToXML for ClassWithIDRecord not implemented")
}

func (binaryObjectString BinaryObjectString) ToXML(classInfo ClassInfo, memberTypeInfo MemberTypeInfo, _ BinaryLibraryRecord, currentIndex int, _ string) (MemberNode, error) {
	memberNode := MemberNode{}
	memberNode.XMLName.Local = classInfo.MemberNames[currentIndex]
	memberNode.ID = fmt.Sprintf("ref-%d", binaryObjectString.ObjectID)
	memberNode.XsiType = "xsd:" + strings.ToLower(memberTypeInfo.BinaryTypes[currentIndex])
	memberNode.Content = escapeTags(binaryObjectString.Value)

	return memberNode, nil
}

func (classWithMembersAndTypesRecord ClassWithMembersAndTypesRecord) ToXML(classInfo ClassInfo, _ MemberTypeInfo, binaryLibraryRecord BinaryLibraryRecord, currentIndex int, ns string) (MemberNode, error) {
	memberNode := MemberNode{}
	memberNode.XMLName.Local = classInfo.MemberNames[currentIndex]
	memberNode.XsiType = "a1:" + classWithMembersAndTypesRecord.ClassInfo.GetBaseClassName()
	libURL := fmt.Sprintf(lookupTypeFormat("clr_nsassem"), classInfo.GetLeadingClassName(), binaryLibraryRecord.Library)
	memberNode.addAttribute("xmlns:"+ns, libURL)
	memberNode.Content = lookupValue("soap_binary_literal") // NOT 100% sure this is always the case but it was for DataSet. Once we find out if/when/why this is the case we can implement that logic

	return memberNode, nil
}

func (systemClassWithMembersAndTypesRecord SystemClassWithMembersAndTypesRecord) ToXML(_ ClassInfo, _ MemberTypeInfo, _ BinaryLibraryRecord, _ int, _ string) (MemberNode, error) {
	return MemberNode{}, fmt.Errorf("dotnet: ToXML for SystemClassWithMembersAndTypesRecord not implemented")
}

func (serializationHeaderRecord SerializationHeaderRecord) ToXML(_ ClassInfo, _ MemberTypeInfo, _ BinaryLibraryRecord, _ int, _ string) (MemberNode, error) {
	return MemberNode{}, fmt.Errorf("dotnet: ToXML for SerializationHeaderRecord not implemented")
}

func (binaryLibraryRecord BinaryLibraryRecord) ToXML(_ ClassInfo, _ MemberTypeInfo, _ BinaryLibraryRecord, _ int, _ string) (MemberNode, error) {
	return MemberNode{}, fmt.Errorf("dotnet: ToXML for BinaryLibraryRecord not implemented")
}

func (memberReferenceRecord MemberReferenceRecord) ToXML(classInfo ClassInfo, _ MemberTypeInfo, _ BinaryLibraryRecord, currentIndex int, _ string) (MemberNode, error) {
	memberNode := MemberNode{}
	memberNode.XMLName.Local = classInfo.MemberNames[currentIndex]
	memberNode.HREF = fmt.Sprintf("#ref-%d", memberReferenceRecord.IDRef)

	return memberNode, nil
}

func (objectNullRecord ObjectNullRecord) ToXML(classInfo ClassInfo, _ MemberTypeInfo, _ BinaryLibraryRecord, currentIndex int, _ string) (MemberNode, error) {
	memberNode := MemberNode{}
	memberNode.XMLName.Local = classInfo.MemberNames[currentIndex]
	memberNode.XsiType = "xsi:anyType"
	memberNode.XsiNull = "1"

	return memberNode, nil
}

// ToRecordBin impls these exist to convert the struct into the binary stream that is expected by the serialized object format.
func (arraySingleStringRecord ArraySingleStringRecord) ToRecordBin() (string, error) {
	recordByteString := string(byte(arraySingleStringRecord.GetRecordType()))
	objectIDString := packLittleInt32(arraySingleStringRecord.ArrayInfo.ObjectID)
	memberCount := packLittleInt32(arraySingleStringRecord.ArrayInfo.MemberCount)
	var memberValuesStringSb277 strings.Builder
	for _, member := range arraySingleStringRecord.Members {
		memberRecord, ok := member.(Record)
		if ok {
			recordBinString, err := memberRecord.ToRecordBin()
			if err != nil {
				return "", err
			}
			memberValuesStringSb277.WriteString(recordBinString)

			continue
		}
		memberString, ok := member.(string)
		if ok {
			memberValuesStringSb277.WriteString(memberString)

			continue
		}
	}

	return recordByteString + objectIDString + memberCount + memberValuesStringSb277.String(), nil
}

func (binaryArrayRecord BinaryArrayRecord) ToRecordBin() (string, error) {
	recordByteString := string(byte(binaryArrayRecord.GetRecordType()))
	objectIDString := packLittleInt32(binaryArrayRecord.ObjectID)
	binTypeEnumString := string(byte(binaryArrayRecord.BinaryArrayTypeEnum))
	rankString := packLittleInt32(binaryArrayRecord.Rank)
	var lengthsStringSb305 strings.Builder
	for _, length := range binaryArrayRecord.Lengths {
		lengthsStringSb305.WriteString(packLittleInt32(length))
	}
	lengthsString := lengthsStringSb305.String()

	var lowerBoundsString string // only necessary for certain types
	if binaryArrayRecord.BinaryArrayTypeEnum > 2 {
		var lowerBoundsStringSb311 strings.Builder
		for _, bound := range binaryArrayRecord.LowerBounds {
			lowerBoundsStringSb311.WriteString(packLittleInt32(bound))
		}
		lowerBoundsString += lowerBoundsStringSb311.String()
	}

	var addInfoStringSb317 strings.Builder
	for _, addInfo := range binaryArrayRecord.AdditionalTypeInfo {
		if addInfo == nil {
			return "", fmt.Errorf("dotnet: nil additional info provided for BinaryArrayRecord")
		}

		typeInt, ok := addInfo.(int)
		if ok {
			addInfoStringSb317.WriteString(string(byte(typeInt)))

			continue
		}

		stringInput, ok := addInfo.(string)
		if ok {
			addInfoStringSb317.WriteString(lengthPrefixedString(stringInput))

			continue
		}

		// handling ClassTypeInfo used for 'Class' type
		classTypeInfo, ok := addInfo.(ClassTypeInfo)
		if ok {
			addInfoStringSb317.WriteString(lengthPrefixedString(classTypeInfo.TypeName))
			addInfoStringSb317.WriteString(packLittleInt32(classTypeInfo.LibraryID))

			continue
		}

		return "", fmt.Errorf("dotnet: unsupported additional info type %T for BinaryArrayRecord", addInfo)
	}
	addInfoString := addInfoStringSb317.String()

	return recordByteString + objectIDString + binTypeEnumString + rankString + lengthsString + lowerBoundsString + string(byte(binaryArrayRecord.TypeEnum)) + addInfoString, nil
}

func (arraySingleObjectRecord ArraySingleObjectRecord) ToRecordBin() (string, error) {
	recordByteString := string(byte(arraySingleObjectRecord.GetRecordType()))
	objectIDString := packLittleInt32(arraySingleObjectRecord.ArrayInfo.ObjectID)
	memberCount := packLittleInt32(arraySingleObjectRecord.ArrayInfo.MemberCount)

	// handle member values
	var memberValuesStringSb361 strings.Builder
	for _, member := range arraySingleObjectRecord.Members {
		memberRecord, ok := member.(Record)
		if ok {
			recordBinString, err := memberRecord.ToRecordBin()
			if err != nil {
				return "", err
			}
			memberValuesStringSb361.WriteString(recordBinString)

			continue
		}
	}

	return recordByteString + objectIDString + memberCount + memberValuesStringSb361.String(), nil
}

func (arraySinglePrimitiveRecord ArraySinglePrimitiveRecord) ToRecordBin() (string, error) {
	recordByteString := string(byte(arraySinglePrimitiveRecord.GetRecordType()))
	objectIDString := packLittleInt32(arraySinglePrimitiveRecord.ArrayInfo.ObjectID)
	memberCount := packLittleInt32(arraySinglePrimitiveRecord.ArrayInfo.MemberCount)
	primitiveTypeString := string(byte(arraySinglePrimitiveRecord.PrimitiveTypeEnum))

	return recordByteString + objectIDString + memberCount + primitiveTypeString + arraySinglePrimitiveRecord.Members, nil
}

func (objectNullMultiple256Record ObjectNullMultiple256Record) ToRecordBin() (string, error) {
	if objectNullMultiple256Record.NullCount > 255 || objectNullMultiple256Record.NullCount < 0 {
		return "", fmt.Errorf("dotnet: invalid ObjectNullMultiple256Record.NullCount %d, must be between 0-255 (inclusive)", objectNullMultiple256Record.NullCount)
	}
	recordByteString := string(byte(objectNullMultiple256Record.GetRecordType()))
	nullCountString := string(byte(objectNullMultiple256Record.NullCount))

	return recordByteString + nullCountString, nil
}

func (memberPrimitiveTypedRecord MemberPrimitiveTypedRecord) ToRecordBin() (string, error) {
	recordByteString := string(byte(memberPrimitiveTypedRecord.GetRecordType()))
	typeEnumString := string([]byte{byte(memberPrimitiveTypedRecord.PrimitiveTypeEnum)})
	valueString := memberPrimitiveTypedRecord.Value.PrimToString()

	return recordByteString + typeEnumString + valueString, nil
}

func (memberReferenceRecord MemberReferenceRecord) ToRecordBin() (string, error) {
	recordByteString := string(byte(memberReferenceRecord.GetRecordType()))
	idRefString := packLittleInt32(memberReferenceRecord.IDRef)

	return recordByteString + idRefString, nil
}

func (objectNullRecord ObjectNullRecord) ToRecordBin() (string, error) {
	return string(byte(objectNullRecord.GetRecordType())), nil
}

// https://docs.microsoft.com/en-us/openspecs/windows_protocols/ms-nrbf/a7e578d3-400a-4249-9424-7529d10d1b3c
func (serializationHeaderRecord SerializationHeaderRecord) ToRecordBin() (string, error) {
	recordTypeEnumString := string(byte(serializationHeaderRecord.GetRecordType())) // 0
	rootIDString := packLittleInt32(serializationHeaderRecord.RootID)
	headerIDString := packLittleInt32(serializationHeaderRecord.HeaderID)
	majorVersion := packLittleInt32(1) // MUST be 1
	minorVersion := packLittleInt32(0) // MUST be 0

	return recordTypeEnumString + rootIDString + headerIDString + majorVersion + minorVersion, nil
}

func (binaryLibraryRecord BinaryLibraryRecord) ToRecordBin() (string, error) {
	recordTypeEnumString := string(byte(binaryLibraryRecord.GetRecordType()))
	idLEBytes := packLittleInt32(binaryLibraryRecord.ID)
	libName := lengthPrefixedString(binaryLibraryRecord.Library)

	return recordTypeEnumString + idLEBytes + libName, nil
}

func (classWithIDRecord ClassWithIDRecord) ToRecordBin() (string, error) {
	recordTypeEnumString := string(byte(classWithIDRecord.GetRecordType()))
	objectIDString := packLittleInt32(classWithIDRecord.ObjectID)
	metadataIDString := packLittleInt32(classWithIDRecord.MetadataID)
	var memberValuesStringSb441 strings.Builder
	for _, memberValue := range classWithIDRecord.MemberValues {
		// handle record types
		memberRecord, ok := memberValue.(Record)
		if ok {
			recordBin, err := memberRecord.ToRecordBin()
			if err != nil {
				return "", err
			}
			memberValuesStringSb441.WriteString(recordBin)

			continue
		}

		memberString, ok := memberValue.(string)
		if ok {
			memberValuesStringSb441.WriteString(memberString)

			continue
		}
		memberInt, ok := memberValue.(int)
		if ok {
			memberValuesStringSb441.WriteString(packLittleInt32(memberInt))

			continue
		}
	}

	return recordTypeEnumString + objectIDString + metadataIDString + memberValuesStringSb441.String(), nil
}

// https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-nrbf/eb503ca5-e1f6-4271-a7ee-c4ca38d07996
func (binaryObjectString BinaryObjectString) ToRecordBin() (string, error) {
	recordTypeEnumString := string(byte(binaryObjectString.GetRecordType()))
	objectIDString := packLittleInt32(binaryObjectString.ObjectID)
	prefixedValue := lengthPrefixedString(binaryObjectString.Value)

	return recordTypeEnumString + objectIDString + prefixedValue, nil
}

func (systemClassWithMembersAndTypesRecord SystemClassWithMembersAndTypesRecord) ToRecordBin() (string, error) {
	var memberValuesString strings.Builder

	for _, memberValue := range systemClassWithMembersAndTypesRecord.MemberValues {
		switch v := memberValue.(type) {
		case Record:
			recordBin, err := v.ToRecordBin()
			if err != nil {
				return "", err
			}
			memberValuesString.WriteString(recordBin)
		case int:
			memberValuesString.WriteString(packLittleInt32(v))
		case Primitive:
			memberValuesString.WriteString(v.PrimToString())
		case bool:
			if v {
				memberValuesString.WriteString("\x01")
			} else {
				memberValuesString.WriteString("\x00")
			}
		case string:
			memberValuesString.WriteString(v)
		}
	}

	recordTypeEnumString := string(byte(systemClassWithMembersAndTypesRecord.GetRecordType()))
	memberTypeInfoString, err := systemClassWithMembersAndTypesRecord.MemberTypeInfo.ToBin()
	if err != nil {
		return "", err
	}

	// objid, name, count, membernames//int8 type values+addInfo/the array of values
	return recordTypeEnumString + systemClassWithMembersAndTypesRecord.ClassInfo.ToBin() + memberTypeInfoString + memberValuesString.String(), nil
}

// ref: https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-nrbf/847b0b6a-86af-4203-8ed0-f84345f845b9
func (classWithMembersAndTypesRecord ClassWithMembersAndTypesRecord) ToRecordBin() (string, error) {
	var memberValuesString strings.Builder
	for _, memberValue := range classWithMembersAndTypesRecord.MemberValues {
		switch v := memberValue.(type) {
		case Record:
			recordBin, err := v.ToRecordBin()
			if err != nil {
				return "", err
			}
			memberValuesString.WriteString(recordBin)
		case int:
			memberValuesString.WriteString(packLittleInt32(v))
		case Primitive:
			memberValuesString.WriteString(v.PrimToString())
		case bool:
			if v {
				memberValuesString.WriteString("\x01")
			} else {
				memberValuesString.WriteString("\x00")
			}
		case string:
			memberValuesString.WriteString(v)
		}
	}

	recordTypeEnumString := string(byte(classWithMembersAndTypesRecord.GetRecordType())) // 5
	libraryIDString := packLittleInt32(classWithMembersAndTypesRecord.LibraryID)
	memberTypeInfoString, err := classWithMembersAndTypesRecord.MemberTypeInfo.ToBin()
	if err != nil {
		return "", err
	}

	// id, name, count, membernames+addinfo	the int8 values for types, the int32 ID, the array of values
	return recordTypeEnumString + classWithMembersAndTypesRecord.ClassInfo.ToBin() + memberTypeInfoString + libraryIDString + memberValuesString.String(), nil
}
