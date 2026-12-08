// Package yserx is a compatibility shim over github.com/yaklang/javajive/serialization.
//
// The implementation lives in javajive; this package only re-exports the public
// type names, constants, and functions so existing yaklang callers keep
// compiling unchanged. All exported types are true aliases, so values created
// by either package are identical Go types.
package yserx

import (
	"io"

	ser "github.com/yaklang/javajive/serialization"
)

// Java serialization stream tags.
const (
	TC_OBJECT         byte = ser.TC_OBJECT
	TC_CLASS          byte = ser.TC_CLASS
	TC_ARRAY          byte = ser.TC_ARRAY
	TC_STRING         byte = ser.TC_STRING
	TC_LONGSTRING     byte = ser.TC_LONGSTRING
	TC_ENUM           byte = ser.TC_ENUM
	TC_CLASSDESC      byte = ser.TC_CLASSDESC
	TC_PROXYCLASSDESC byte = ser.TC_PROXYCLASSDESC
	TC_EXCEPTION      byte = ser.TC_EXCEPTION
	TC_RESET          byte = ser.TC_RESET
	TC_REFERENCE      byte = ser.TC_REFERENCE
	TC_NULL           byte = ser.TC_NULL
	TC_BLOCKDATA      byte = ser.TC_BLOCKDATA
	TC_BLOCKDATALONG  byte = ser.TC_BLOCKDATALONG
	TC_ENDBLOCKDATA   byte = ser.TC_ENDBLOCKDATA
	TC_UNKNOWN        byte = ser.TC_UNKNOWN
	X_CLASSDESC       byte = ser.X_CLASSDESC
	X_CLASSFIELD      byte = ser.X_CLASSFIELD
	X_CLASSFIELDS     byte = ser.X_CLASSFIELDS
	X_CLASSDATA       byte = ser.X_CLASSDATA
	X_FIELDVALUE      byte = ser.X_FIELDVALUE
)

// Java field type descriptors.
const (
	JT_BYTE   byte = ser.JT_BYTE
	JT_CHAR   byte = ser.JT_CHAR
	JT_DOUBLE byte = ser.JT_DOUBLE
	JT_FLOAT  byte = ser.JT_FLOAT
	JT_INT    byte = ser.JT_INT
	JT_LONG   byte = ser.JT_LONG
	JT_SHORT  byte = ser.JT_SHORT
	JT_BOOL   byte = ser.JT_BOOL
	JT_ARRAY  byte = ser.JT_ARRAY
	JT_OBJECT byte = ser.JT_OBJECT
)

// INDENT is the debug dumper indentation unit.
const INDENT = ser.INDENT

// WriteObjectLayout selects how SC_WRITE_METHOD class data is parsed.
const (
	DefaultFieldsThenAnnotation = ser.DefaultFieldsThenAnnotation
	AnnotationOnly              = ser.AnnotationOnly
)

// MAGIC_BANNER is the Java serialization stream magic prefix.
var MAGIC_BANNER = ser.MAGIC_BANNER

// Type aliases: these are the exact javajive types, not copies.
type (
	JavaSerializable          = ser.JavaSerializable
	JavaMarshaler             = ser.JavaMarshaler
	CommonMarshaler           = ser.CommonMarshaler
	JRMPMarshaler             = ser.JRMPMarshaler
	MarshalContext            = ser.MarshalContext
	JavaSerializationParser   = ser.JavaSerializationParser
	JavaSerializationStreamer = ser.JavaSerializationStreamer
	JavaObject                = ser.JavaObject
	JavaArray                 = ser.JavaArray
	JavaBlockData             = ser.JavaBlockData
	JavaClass                 = ser.JavaClass
	JavaClassData             = ser.JavaClassData
	JavaClassDesc             = ser.JavaClassDesc
	JavaClassDetails          = ser.JavaClassDetails
	JavaClassFields           = ser.JavaClassFields
	JavaClassField            = ser.JavaClassField
	JavaEndBlockData          = ser.JavaEndBlockData
	JavaEnumDesc              = ser.JavaEnumDesc
	JavaFieldValue            = ser.JavaFieldValue
	JavaNull                  = ser.JavaNull
	JavaReference             = ser.JavaReference
	JavaString                = ser.JavaString
	ParseOptions              = ser.ParseOptions
	WriteObjectLayout         = ser.WriteObjectLayout
)

// Parser entry points.
func ParseJavaSerialized(raw []byte) ([]JavaSerializable, error) {
	return ser.ParseJavaSerialized(raw)
}

func ParseHexJavaSerialized(raw string) ([]JavaSerializable, error) {
	return ser.ParseHexJavaSerialized(raw)
}

func ParseJavaSerializedWithOptions(raw []byte, options ParseOptions) ([]JavaSerializable, error) {
	return ser.ParseJavaSerializedWithOptions(raw, options)
}

func ParseMultiJavaSerializedWithOptions(r io.Reader, writer io.Writer, n int, options ParseOptions, callback ...func(j JavaSerializable)) ([]JavaSerializable, error) {
	return ser.ParseMultiJavaSerializedWithOptions(r, writer, n, options, callback...)
}

func ParseJavaSerializedEx(r io.Reader, writer io.Writer, callback ...func(j JavaSerializable)) ([]JavaSerializable, error) {
	return ser.ParseJavaSerializedEx(r, writer, callback...)
}

func ParseMultiJavaSerializedEx(r io.Reader, writer io.Writer, n int, callback ...func(j JavaSerializable)) ([]JavaSerializable, error) {
	return ser.ParseMultiJavaSerializedEx(r, writer, n, callback...)
}

func ParseJavaSerializedFromReader(r io.Reader, callback ...func(serializable JavaSerializable)) ([]JavaSerializable, error) {
	return ser.ParseJavaSerializedFromReader(r, callback...)
}

func ParseSingleJavaSerializedFromReader(r io.Reader, callback ...func(serializable JavaSerializable)) (JavaSerializable, error) {
	return ser.ParseSingleJavaSerializedFromReader(r, callback...)
}

func ParseFromBytes(raw []byte) (*JavaObject, error) {
	return ser.ParseFromBytes(raw)
}

func ParseJavaObject(r io.Reader) (*JavaObject, error) {
	return ser.ParseJavaObject(r)
}

func JavaSerializedDumper(raw []byte) string {
	return ser.JavaSerializedDumper(raw)
}

// Marshaling entry points.
func MarshalJavaObjects(res ...JavaSerializable) []byte {
	return ser.MarshalJavaObjects(res...)
}

func MarshalJavaObjectsWithConfig(cfg *MarshalContext, res ...JavaSerializable) []byte {
	return ser.MarshalJavaObjectsWithConfig(cfg, res...)
}

func MarshalJavaObjectWithConfig(serIns JavaSerializable, cfg *MarshalContext) []byte {
	return ser.MarshalJavaObjectWithConfig(serIns, cfg)
}

func NewMarshalContext() *MarshalContext {
	return ser.NewMarshalContext()
}

func NewJavaSerializationStreamer() *JavaSerializationStreamer {
	return ser.NewJavaSerializationStreamer()
}

// JSON conversion.
func ToJson(i interface{}) ([]byte, error) {
	return ser.ToJson(i)
}

func FromJson(raw []byte) ([]JavaSerializable, error) {
	return ser.FromJson(raw)
}

// Constructors.
func NewJavaNull() *JavaNull {
	return ser.NewJavaNull()
}

func NewJavaClass(j *JavaClassDesc) *JavaClass {
	return ser.NewJavaClass(j)
}

func NewJavaClassFields(fields ...*JavaClassField) *JavaClassFields {
	return ser.NewJavaClassFields(fields...)
}

func NewJavaClassField(name string, jType byte, className JavaSerializable) *JavaClassField {
	return ser.NewJavaClassField(name, jType, className)
}

func NewJavaClassData(fields []JavaSerializable, blockData []JavaSerializable) *JavaClassData {
	return ser.NewJavaClassData(fields, blockData)
}

func NewJavaClassDesc(className string, serialVersionUID []byte, flag byte, fields *JavaClassFields, annotations []JavaSerializable, superClass *JavaClassDetails) *JavaClassDesc {
	return ser.NewJavaClassDesc(className, serialVersionUID, flag, fields, annotations, superClass)
}

func NewJavaClassDetails(className string, serialVersionUID []byte, flag byte, fields *JavaClassFields, annotations []JavaSerializable, superClass *JavaClassDetails) *JavaClassDetails {
	return ser.NewJavaClassDetails(className, serialVersionUID, flag, fields, annotations, superClass)
}

func NewJavaEnum(i *JavaClassDesc, constantName *JavaString) *JavaEnumDesc {
	return ser.NewJavaEnum(i, constantName)
}

func NewJavaArray(j *JavaClassDesc, values ...*JavaFieldValue) *JavaArray {
	return ser.NewJavaArray(j, values...)
}

func NewJavaString(raw string) *JavaString {
	return ser.NewJavaString(raw)
}

func NewJavaLongString(raw string) *JavaString {
	return ser.NewJavaLongString(raw)
}

func NewJavaFieldValue(t byte, raw []byte) *JavaFieldValue {
	return ser.NewJavaFieldValue(t, raw)
}

func NewJavaFieldByteValue(b byte) *JavaFieldValue {
	return ser.NewJavaFieldByteValue(b)
}

func NewJavaFieldBoolValue(b bool) *JavaFieldValue {
	return ser.NewJavaFieldBoolValue(b)
}

func NewJavaFieldShortValue(i int) *JavaFieldValue {
	return ser.NewJavaFieldShortValue(i)
}

func NewJavaFieldCharValue(i int) *JavaFieldValue {
	return ser.NewJavaFieldCharValue(i)
}

func NewJavaFieldIntValue(i uint64) *JavaFieldValue {
	return ser.NewJavaFieldIntValue(i)
}

func NewJavaFieldLongValue(i uint64) *JavaFieldValue {
	return ser.NewJavaFieldLongValue(i)
}

func NewJavaFieldFloatValue(i float32) *JavaFieldValue {
	return ser.NewJavaFieldFloatValue(i)
}

func NewJavaFieldDoubleValue(i float64) *JavaFieldValue {
	return ser.NewJavaFieldDoubleValue(i)
}

func NewJavaFieldArrayValue(i JavaSerializable) *JavaFieldValue {
	return ser.NewJavaFieldArrayValue(i)
}

func NewJavaFieldObjectValue(i JavaSerializable) *JavaFieldValue {
	return ser.NewJavaFieldObjectValue(i)
}

func NewJavaFieldBytes(rawStr string) *JavaFieldValue {
	return ser.NewJavaFieldBytes(rawStr)
}

func NewJavaEndBlockData() *JavaEndBlockData {
	return ser.NewJavaEndBlockData()
}

func NewJavaBlockDataBytes(raw []byte) *JavaBlockData {
	return ser.NewJavaBlockDataBytes(raw)
}

func NewJavaObject(class *JavaClassDesc, classData ...*JavaClassData) *JavaObject {
	return ser.NewJavaObject(class, classData...)
}

func NewJavaReference(handle uint64) *JavaReference {
	return ser.NewJavaReference(handle)
}

// Binary primitives.
func ReadBytesLength(r io.Reader, length uint64) ([]byte, error) {
	return ser.ReadBytesLength(r, length)
}

func ReadBytesLengthInt(r io.Reader, length int) ([]byte, error) {
	return ser.ReadBytesLengthInt(r, length)
}

func Read2ByteToInt(r io.Reader) (int, error) {
	return ser.Read2ByteToInt(r)
}

func ReadByteToInt(r io.Reader) (int, error) {
	return ser.ReadByteToInt(r)
}

func Read4ByteToInt(r io.Reader) (int, error) {
	return ser.Read4ByteToInt(r)
}

func ReadByte(r io.Reader) ([]byte, error) {
	return ser.ReadByte(r)
}

func Read4ByteToUint64(r io.Reader) (uint64, error) {
	return ser.Read4ByteToUint64(r)
}

func Read8BytesToUint64(r io.Reader) (uint64, error) {
	return ser.Read8BytesToUint64(r)
}

func IntTo2Bytes(i int) []byte {
	return ser.IntTo2Bytes(i)
}

func IntToByte(i int) []byte {
	return ser.IntToByte(i)
}

func IntTo4Bytes(i int) []byte {
	return ser.IntTo4Bytes(i)
}

func Uint64To4Bytes(i uint64) []byte {
	return ser.Uint64To4Bytes(i)
}

func Uint64To8Bytes(i uint64) []byte {
	return ser.Uint64To8Bytes(i)
}

func Float32To4Byte(float float32) []byte {
	return ser.Float32To4Byte(float)
}

func Float64To8Byte(float float64) []byte {
	return ser.Float64To8Byte(float)
}

func GetJavaObjectArrayIns() (JavaSerializable, error) {
	return ser.GetJavaObjectArrayIns()
}
