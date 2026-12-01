// Package clr parses CLI (Common Language Infrastructure) metadata and CIL
// method bodies out of a managed PE image. The PE loader reads the container
// headers; this package reads the bytecode payload they point at.
//
// The parser implements ECMA-335 II.22 table layouts and II.23 signature blobs.
// It is a structural reader: it recovers names, signatures, IL instructions and
// control-flow edges, and it does not try to execute or verify the program.
package clr

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// Metadata signature at the start of the BSJB root.
const metadataSignature = 0x424A5342

// tableID is an ECMA-335 metadata table number.
type tableID uint8

const (
	tableModule                 tableID = 0x00
	tableTypeRef                tableID = 0x01
	tableTypeDef                tableID = 0x02
	tableFieldPtr               tableID = 0x03
	tableField                  tableID = 0x04
	tableMethodPtr              tableID = 0x05
	tableMethodDef              tableID = 0x06
	tableParamPtr               tableID = 0x07
	tableParam                  tableID = 0x08
	tableInterfaceImpl          tableID = 0x09
	tableMemberRef              tableID = 0x0A
	tableConstant               tableID = 0x0B
	tableCustomAttribute        tableID = 0x0C
	tableFieldMarshal           tableID = 0x0D
	tableDeclSecurity           tableID = 0x0E
	tableClassLayout            tableID = 0x0F
	tableFieldLayout            tableID = 0x10
	tableStandAloneSig          tableID = 0x11
	tableEventMap               tableID = 0x12
	tableEventPtr               tableID = 0x13
	tableEvent                  tableID = 0x14
	tablePropertyMap            tableID = 0x15
	tablePropertyPtr            tableID = 0x16
	tableProperty               tableID = 0x17
	tableMethodSemantics        tableID = 0x18
	tableMethodImpl             tableID = 0x19
	tableModuleRef              tableID = 0x1A
	tableTypeSpec               tableID = 0x1B
	tableImplMap                tableID = 0x1C
	tableFieldRVA               tableID = 0x1D
	tableENCLog                 tableID = 0x1E
	tableENCMap                 tableID = 0x1F
	tableAssembly               tableID = 0x20
	tableAssemblyProcessor      tableID = 0x21
	tableAssemblyOS             tableID = 0x22
	tableAssemblyRef            tableID = 0x23
	tableAssemblyRefProcessor   tableID = 0x24
	tableAssemblyRefOS          tableID = 0x25
	tableFile                   tableID = 0x26
	tableExportedType           tableID = 0x27
	tableManifestResource       tableID = 0x28
	tableNestedClass            tableID = 0x29
	tableGenericParam           tableID = 0x2A
	tableMethodSpec             tableID = 0x2B
	tableGenericParamConstraint tableID = 0x2C
	tableCount                  tableID = 0x2D
)

// tableString is the #US heap token prefix. It is not a metadata table.
const tableString = 0x70

// columnKind identifies how one table column is encoded.
type columnKind uint8

const (
	colU8 columnKind = iota
	colU16
	colU32
	colString
	colGUID
	colBlob
	colTable
	colCoded
)

// column is one column of an ECMA-335 table layout.
type column struct {
	kind  columnKind
	table tableID
	coded codedIndex
}

var (
	col8   = column{kind: colU8}
	col16  = column{kind: colU16}
	col32  = column{kind: colU32}
	colStr = column{kind: colString}
	colBlb = column{kind: colBlob}
	colGID = column{kind: colGUID}
)

func ref(table tableID) column      { return column{kind: colTable, table: table} }
func coded(index codedIndex) column { return column{kind: colCoded, coded: index} }

// tableSchemas is ECMA-335 II.22 in table order. Tables up to 0x2C are defined;
// later numbers are reserved and are rejected when they carry rows.
var tableSchemas = [tableCount][]column{
	{col16, colStr, colGID, colGID, colGID},
	{coded(codedResolutionScope), colStr, colStr},
	{col32, colStr, colStr, coded(codedTypeDefOrRef), ref(tableField), ref(tableMethodDef)},
	{ref(tableField)},
	{col16, colStr, colBlb},
	{ref(tableMethodDef)},
	{col32, col16, col16, colStr, colBlb, ref(tableParam)},
	{ref(tableParam)},
	{col16, col16, colStr},
	{ref(tableTypeDef), coded(codedTypeDefOrRef)},
	{coded(codedMemberRefParent), colStr, colBlb},
	{col8, col8, coded(codedHasConstant), colBlb},
	{coded(codedHasCustomAttribute), coded(codedCustomAttributeType), colBlb},
	{coded(codedHasFieldMarshal), colBlb},
	{col16, coded(codedHasDeclSecurity), colBlb},
	{col16, col32, ref(tableTypeDef)},
	{col32, ref(tableField)},
	{colBlb},
	{ref(tableTypeDef), ref(tableEvent)},
	{ref(tableEvent)},
	{col16, colStr, coded(codedTypeDefOrRef)},
	{ref(tableTypeDef), ref(tableProperty)},
	{ref(tableProperty)},
	{col16, colStr, colBlb},
	{col16, ref(tableMethodDef), coded(codedHasSemantics)},
	{ref(tableTypeDef), coded(codedMethodDefOrRef), coded(codedMethodDefOrRef)},
	{colStr},
	{colBlb},
	{col16, coded(codedMemberForwarded), colStr, ref(tableModuleRef)},
	{col32, ref(tableField)},
	{col32, col32},
	{col32},
	{col32, col16, col16, col16, col16, col32, colBlb, colStr, colStr},
	{col32},
	{col32, col32, col32},
	{col16, col16, col16, col16, col32, colBlb, colStr, colStr, colBlb},
	{col32, ref(tableAssemblyRef)},
	{col32, col32, col32, ref(tableAssemblyRef)},
	{col32, colStr, colBlb},
	{col32, col32, colStr, colStr, coded(codedImplementation)},
	{col32, col32, colStr, coded(codedImplementation)},
	{ref(tableTypeDef), ref(tableTypeDef)},
	{col16, col16, coded(codedTypeOrMethodDef), colStr},
	{coded(codedMethodDefOrRef), colBlb},
	{ref(tableGenericParam), coded(codedTypeDefOrRef)},
}

// codedIndex describes one coded-index column: a tag selects the target table
// and the rest of the value is a row number in that table.
type codedIndex uint8

const (
	codedTypeDefOrRef codedIndex = iota
	codedHasConstant
	codedHasCustomAttribute
	codedHasFieldMarshal
	codedHasDeclSecurity
	codedMemberRefParent
	codedHasSemantics
	codedMethodDefOrRef
	codedMemberForwarded
	codedImplementation
	codedCustomAttributeType
	codedResolutionScope
	codedTypeOrMethodDef
)

type codedSpec struct {
	tables  []tableID
	tagBits uint8
}

// codedSpecs lists the target tables in tag order. A nil entry is a reserved
// tag that a valid image must not use.
var codedSpecs = [...]codedSpec{
	codedTypeDefOrRef: {tables: []tableID{tableTypeDef, tableTypeRef, tableTypeSpec}, tagBits: 2},
	codedHasConstant:  {tables: []tableID{tableField, tableParam, tableProperty}, tagBits: 2},
	codedHasCustomAttribute: {tables: []tableID{
		tableMethodDef, tableField, tableTypeRef, tableTypeDef, tableParam,
		tableInterfaceImpl, tableMemberRef, tableModule, tableDeclSecurity,
		tableProperty, tableEvent, tableStandAloneSig, tableModuleRef,
		tableTypeSpec, tableAssembly, tableAssemblyRef, tableFile,
		tableExportedType, tableManifestResource, tableGenericParam,
		tableGenericParamConstraint, tableMethodSpec,
	}, tagBits: 5},
	codedHasFieldMarshal:     {tables: []tableID{tableField, tableParam}, tagBits: 1},
	codedHasDeclSecurity:     {tables: []tableID{tableTypeDef, tableMethodDef, tableAssembly}, tagBits: 2},
	codedMemberRefParent:     {tables: []tableID{tableTypeDef, tableTypeRef, tableModuleRef, tableMethodDef, tableTypeSpec}, tagBits: 3},
	codedHasSemantics:        {tables: []tableID{tableEvent, tableProperty}, tagBits: 1},
	codedMethodDefOrRef:      {tables: []tableID{tableMethodDef, tableMemberRef}, tagBits: 1},
	codedMemberForwarded:     {tables: []tableID{tableField, tableMethodDef}, tagBits: 1},
	codedImplementation:      {tables: []tableID{tableFile, tableAssemblyRef, tableExportedType}, tagBits: 2},
	codedCustomAttributeType: {tables: []tableID{0, 0, tableMethodDef, tableMemberRef, 0}, tagBits: 3},
	codedResolutionScope:     {tables: []tableID{tableModule, tableModuleRef, tableAssemblyRef, tableTypeRef}, tagBits: 2},
	codedTypeOrMethodDef:     {tables: []tableID{tableTypeDef, tableMethodDef}, tagBits: 1},
}

// tables holds the parsed table stream. Heap and row data are slices into the
// metadata buffer; the parser does not copy the payload.
type tables struct {
	data       map[tableID][]byte
	rows       map[tableID]uint32
	rowSizes   map[tableID]uint32
	heapSizes  uint8
	strWidth   int
	guidWidth  int
	blobWidth  int
	strings    []byte
	blobs      []byte
	guids      []byte
	userString []byte
	extraData  bool
}

// metadata is the parsed root plus its table stream.
type metadata struct {
	version string
	streams []core.ManagedStream
	tables  *tables
}

// ParseMetadata parses a BSJB metadata root and builds the format-neutral
// managed image description. It does not read method bodies.
func ParseMetadata(data []byte) (*core.ManagedImage, []core.Diagnostic, error) {
	meta, err := parseMetadataRoot(data)
	if err != nil {
		return nil, nil, err
	}
	return buildImage(meta)
}

// parseMetadataRoot reads the BSJB header and the metadata streams.
func parseMetadataRoot(data []byte) (*metadata, error) {
	if len(data) < 20 {
		return nil, fmt.Errorf("CLI metadata is %d bytes, shorter than the root header", len(data))
	}
	if binary.LittleEndian.Uint32(data) != metadataSignature {
		return nil, fmt.Errorf("CLI metadata has no BSJB signature")
	}
	versionLength := binary.LittleEndian.Uint32(data[12:])
	if versionLength == 0 || versionLength > uint32(len(data)-16) {
		return nil, fmt.Errorf("CLI metadata version length %d is outside the stream", versionLength)
	}
	versionBytes := data[16 : 16+versionLength]
	version := strings.TrimRight(string(versionBytes), "\x00")
	position := align4(16 + int(versionLength))
	if position+4 > len(data) {
		return nil, fmt.Errorf("CLI metadata flags are truncated")
	}
	position += 2 // flags
	streamCount := int(binary.LittleEndian.Uint16(data[position:]))
	position += 2
	if streamCount <= 0 || streamCount > 64 {
		return nil, fmt.Errorf("CLI metadata has an invalid stream count %d", streamCount)
	}
	streams := make(map[string]subsection, streamCount)
	var streamList []core.ManagedStream
	for index := 0; index < streamCount; index++ {
		if position+8 > len(data) {
			return nil, fmt.Errorf("CLI metadata stream header %d is truncated", index)
		}
		offset := binary.LittleEndian.Uint32(data[position:])
		size := binary.LittleEndian.Uint32(data[position+4:])
		position += 8
		nameEnd := position
		for nameEnd < len(data) && data[nameEnd] != 0 {
			nameEnd++
		}
		if nameEnd >= len(data) {
			return nil, fmt.Errorf("CLI metadata stream name %d is not terminated", index)
		}
		name := string(data[position:nameEnd])
		position = align4(nameEnd + 1)
		end := uint64(offset) + uint64(size)
		if end > uint64(len(data)) {
			return nil, fmt.Errorf("CLI metadata stream %q at 0x%x+0x%x exceeds the metadata", name, offset, size)
		}
		if name == "" {
			return nil, fmt.Errorf("CLI metadata stream %d has an empty name", index)
		}
		if _, exists := streams[name]; exists {
			return nil, fmt.Errorf("CLI metadata stream %q appears twice", name)
		}
		streams[name] = subsection{offset: int(offset), size: int(size)}
		streamList = append(streamList, core.ManagedStream{Name: name, Offset: offset, Size: size})
	}
	tableStream := streams["#~"]
	if tableStream.size == 0 {
		tableStream = streams["#-"]
	}
	if tableStream.size == 0 {
		return nil, fmt.Errorf("CLI metadata has no #~ or #- table stream")
	}
	parsed := &tables{
		data:       make(map[tableID][]byte),
		rows:       make(map[tableID]uint32),
		rowSizes:   make(map[tableID]uint32),
		strings:    subsectionBytes(data, streams["#Strings"]),
		blobs:      subsectionBytes(data, streams["#Blob"]),
		guids:      subsectionBytes(data, streams["#GUID"]),
		userString: subsectionBytes(data, streams["#US"]),
	}
	if err := parsed.parseTableStream(data[tableStream.offset : tableStream.offset+tableStream.size]); err != nil {
		return nil, err
	}
	return &metadata{version: version, streams: streamList, tables: parsed}, nil
}

// subsection is one metadata stream location.
type subsection struct {
	offset int
	size   int
}

func subsectionBytes(data []byte, stream subsection) []byte {
	if stream.size == 0 {
		return nil
	}
	return data[stream.offset : stream.offset+stream.size]
}

func align4(value int) int { return (value + 3) &^ 3 }

// parseTableStream reads the table header, computes every row size and slices
// the table data. A row size depends on heap index widths and on row counts, so
// the counts are read before the data offsets are assigned.
func (t *tables) parseTableStream(data []byte) error {
	if len(data) < 24 {
		return fmt.Errorf("CLI table stream is %d bytes, shorter than its header", len(data))
	}
	t.heapSizes = data[6]
	if t.heapSizes&0x40 != 0 {
		t.extraData = true
	}
	valid := binary.LittleEndian.Uint64(data[8:])
	position := 24
	var counts [64]uint32
	for bit := 0; bit < 64; bit++ {
		if valid&(uint64(1)<<uint(bit)) == 0 {
			continue
		}
		if position+4 > len(data) {
			return fmt.Errorf("CLI table row counts are truncated at table 0x%x", bit)
		}
		counts[bit] = binary.LittleEndian.Uint32(data[position:])
		position += 4
	}
	for bit := 0; bit < 64; bit++ {
		if valid&(uint64(1)<<uint(bit)) == 0 {
			continue
		}
		if bit >= int(tableCount) {
			return fmt.Errorf("CLI metadata uses reserved table 0x%x", bit)
		}
		t.rows[tableID(bit)] = counts[bit]
	}
	if t.heapSizes&0x01 != 0 {
		t.strWidth = 4
	} else {
		t.strWidth = 2
	}
	if t.heapSizes&0x02 != 0 {
		t.guidWidth = 4
	} else {
		t.guidWidth = 2
	}
	if t.heapSizes&0x04 != 0 {
		t.blobWidth = 4
	} else {
		t.blobWidth = 2
	}
	for table := tableID(0); table < tableCount; table++ {
		rows := t.rows[table]
		if rows == 0 {
			continue
		}
		size := uint32(0)
		for _, column := range tableSchemas[table] {
			size += uint32(t.columnWidth(column))
		}
		if size == 0 {
			return fmt.Errorf("CLI metadata table 0x%x has rows but no layout", table)
		}
		t.rowSizes[table] = size
	}
	offset := position
	for table := tableID(0); table < tableCount; table++ {
		rows := t.rows[table]
		if rows == 0 {
			continue
		}
		length := uint64(rows) * uint64(t.rowSizes[table])
		if uint64(offset)+length > uint64(len(data)) {
			return fmt.Errorf("CLI metadata table 0x%x (%d rows) exceeds the table stream", table, rows)
		}
		t.data[table] = data[offset : offset+int(length)]
		offset += int(length)
	}
	return nil
}

// columnWidth returns the byte width of one column.
func (t *tables) columnWidth(column column) int {
	switch column.kind {
	case colU8:
		return 1
	case colU16:
		return 2
	case colU32:
		return 4
	case colString:
		return t.strWidth
	case colGUID:
		return t.guidWidth
	case colBlob:
		return t.blobWidth
	case colTable:
		if t.rows[column.table] < 0x10000 {
			return 2
		}
		return 4
	case colCoded:
		spec := codedSpecs[column.coded]
		maximum := uint32(0)
		for _, table := range spec.tables {
			if table == 0 {
				continue
			}
			if rows := t.rows[table]; rows > maximum {
				maximum = rows
			}
		}
		if maximum < uint32(1)<<(16-spec.tagBits) {
			return 2
		}
		return 4
	default:
		return 0
	}
}

// rowCursor returns a cursor over one 1-based table row.
func (t *tables) rowCursor(table tableID, row uint32) (*cursor, error) {
	rows := t.rows[table]
	if row == 0 || row > rows {
		return nil, fmt.Errorf("CLI metadata table 0x%x row %d is out of range (1..%d)", table, row, rows)
	}
	data := t.data[table]
	start := (row - 1) * t.rowSizes[table]
	end := start + t.rowSizes[table]
	if end > uint32(len(data)) {
		return nil, fmt.Errorf("CLI metadata table 0x%x row %d is truncated", table, row)
	}
	return &cursor{tables: t, data: data[start:end]}, nil
}

// cursor reads columns of one row. A sticky error makes the per-table readers
// linear; callers check cursor.err once.
type cursor struct {
	tables *tables
	data   []byte
	offset int
	err    error
}

func (c *cursor) fail(message string) {
	if c.err == nil {
		c.err = fmt.Errorf("%s", message)
	}
}

func (c *cursor) need(size int) bool {
	if c.err != nil {
		return false
	}
	if size < 0 || c.offset+size > len(c.data) {
		c.fail("CLI metadata row is truncated")
		return false
	}
	return true
}

func (c *cursor) u8() uint8 {
	if !c.need(1) {
		return 0
	}
	value := c.data[c.offset]
	c.offset++
	return value
}

func (c *cursor) u16() uint16 {
	if !c.need(2) {
		return 0
	}
	value := binary.LittleEndian.Uint16(c.data[c.offset:])
	c.offset += 2
	return value
}

func (c *cursor) u32() uint32 {
	if !c.need(4) {
		return 0
	}
	value := binary.LittleEndian.Uint32(c.data[c.offset:])
	c.offset += 4
	return value
}

func (c *cursor) index(width int) uint32 {
	switch width {
	case 1:
		return uint32(c.u8())
	case 2:
		return uint32(c.u16())
	case 4:
		return c.u32()
	default:
		c.fail("CLI metadata row has an invalid index width")
		return 0
	}
}

func (c *cursor) string() string {
	index := c.stringIndex()
	if c.err != nil {
		return ""
	}
	value, err := c.tables.readString(index)
	if err != nil {
		c.err = err
	}
	return value
}

func (c *cursor) blob() []byte {
	index := c.blobIndex()
	if c.err != nil {
		return nil
	}
	value, err := c.tables.readBlob(index)
	if err != nil {
		c.err = err
	}
	return value
}

func (c *cursor) stringIndex() uint32 { return c.index(c.tables.strWidth) }
func (c *cursor) guidIndex() uint32   { return c.index(c.tables.guidWidth) }
func (c *cursor) blobIndex() uint32   { return c.index(c.tables.blobWidth) }

func (c *cursor) tableIndex(table tableID) uint32 {
	return c.index(c.tables.columnWidth(column{kind: colTable, table: table}))
}

func (c *cursor) codedIndex(index codedIndex) uint32 {
	return c.index(c.tables.columnWidth(column{kind: colCoded, coded: index}))
}

// readString returns a NUL-terminated string from the #Strings heap.
func (t *tables) readString(index uint32) (string, error) {
	if index == 0 {
		return "", nil
	}
	if uint64(index) >= uint64(len(t.strings)) {
		return "", fmt.Errorf("#Strings index 0x%x is outside the heap of %d bytes", index, len(t.strings))
	}
	rest := t.strings[index:]
	end := 0
	for end < len(rest) && rest[end] != 0 {
		end++
	}
	if end == len(rest) {
		return "", fmt.Errorf("#Strings entry 0x%x is not NUL-terminated", index)
	}
	return string(rest[:end]), nil
}

// readBlob returns one blob from the #Blob heap. The heap uses a compressed
// length prefix.
func (t *tables) readBlob(index uint32) ([]byte, error) {
	if index == 0 {
		return nil, nil
	}
	if uint64(index) >= uint64(len(t.blobs)) {
		return nil, fmt.Errorf("#Blob index 0x%x is outside the heap of %d bytes", index, len(t.blobs))
	}
	length, width, err := readCompressedUint(t.blobs[index:])
	if err != nil {
		return nil, fmt.Errorf("#Blob entry 0x%x: %w", index, err)
	}
	start := uint64(index) + uint64(width)
	end := start + uint64(length)
	if end > uint64(len(t.blobs)) {
		return nil, fmt.Errorf("#Blob entry 0x%x is truncated", index)
	}
	return t.blobs[start:end], nil
}

// readUserString returns one user string from the #US heap. The encoding is a
// compressed byte length followed by UTF-16 code units and one terminal byte.
func (t *tables) readUserString(index uint32) (string, error) {
	if index == 0 {
		return "", nil
	}
	if uint64(index) >= uint64(len(t.userString)) {
		return "", fmt.Errorf("#US index 0x%x is outside the heap of %d bytes", index, len(t.userString))
	}
	length, width, err := readCompressedUint(t.userString[index:])
	if err != nil {
		return "", fmt.Errorf("#US entry 0x%x: %w", index, err)
	}
	start := uint64(index) + uint64(width)
	end := start + uint64(length)
	if end > uint64(len(t.userString)) {
		return "", fmt.Errorf("#US entry 0x%x is truncated", index)
	}
	payload := t.userString[start:end]
	units := make([]uint16, 0, len(payload)/2)
	for offset := 0; offset+1 < len(payload); offset += 2 {
		units = append(units, binary.LittleEndian.Uint16(payload[offset:]))
	}
	return string(utf16Decode(units)), nil
}

// utf16Decode converts UTF-16 code units without importing a platform-specific
// conversion routine.
func utf16Decode(units []uint16) []rune {
	runes := make([]rune, 0, len(units))
	for index := 0; index < len(units); index++ {
		unit := units[index]
		if unit >= 0xD800 && unit <= 0xDBFF && index+1 < len(units) {
			low := units[index+1]
			if low >= 0xDC00 && low <= 0xDFFF {
				runes = append(runes, rune(0x10000)+((rune(unit)-0xD800)<<10)+(rune(low)-0xDC00))
				index++
				continue
			}
		}
		runes = append(runes, rune(unit))
	}
	return runes
}

// readCompressedUint decodes an ECMA-335 compressed unsigned integer and
// returns the value and the encoded width.
func readCompressedUint(data []byte) (uint32, int, error) {
	if len(data) == 0 {
		return 0, 0, fmt.Errorf("compressed integer is empty")
	}
	first := data[0]
	switch {
	case first&0x80 == 0:
		return uint32(first), 1, nil
	case first&0xC0 == 0x80:
		if len(data) < 2 {
			return 0, 0, fmt.Errorf("compressed integer is truncated")
		}
		return uint32(first&0x3F)<<8 | uint32(data[1]), 2, nil
	case first&0xE0 == 0xC0:
		if len(data) < 4 {
			return 0, 0, fmt.Errorf("compressed integer is truncated")
		}
		return uint32(first&0x1F)<<24 | uint32(data[1])<<16 | uint32(data[2])<<8 | uint32(data[3]), 4, nil
	default:
		return 0, 0, fmt.Errorf("invalid compressed integer prefix 0x%02x", first)
	}
}

// decodeCodedIndex splits a coded index into its target table and row.
func decodeCodedIndex(index codedIndex, value uint32) (tableID, uint32, bool) {
	spec := codedSpecs[index]
	tag := value & ((1 << spec.tagBits) - 1)
	row := value >> spec.tagBits
	if int(tag) >= len(spec.tables) || spec.tables[tag] == 0 || row == 0 {
		return 0, 0, false
	}
	return spec.tables[tag], row, true
}

// tokenOf builds the metadata token for one table row.
func tokenOf(table tableID, row uint32) uint32 {
	return uint32(table)<<24 | row
}

// checkRange reports whether one RVA range fits an unsigned 32-bit address
// space. It is used before converting an RVA to a file offset.
func checkRange(rva, size uint32) error {
	if uint64(rva)+uint64(size) > math.MaxUint32 {
		return fmt.Errorf("CLI RVA range 0x%x+0x%x overflows", rva, size)
	}
	return nil
}
