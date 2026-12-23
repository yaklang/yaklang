package dotnetmeta

import (
	"crypto"
	_ "crypto/sha1"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// row structs keep the columns the model needs. Signatures and names still
// point into the metadata buffer; the buffer lives for the duration of the
// build and is not retained by the model.
type typeDefRow struct {
	token      uint32
	flags      uint32
	name       string
	namespace  string
	extends    uint32 // raw TypeDefOrRef coded index
	fieldList  uint32
	methodList uint32
}

type typeRefRow struct {
	token     uint32
	scope     uint32 // raw ResolutionScope coded index
	name      string
	namespace string
}

type fieldRow struct {
	token uint32
	flags uint16
	name  string
	sig   []byte
}

type methodDefRow struct {
	token     uint32
	rva       uint32
	implFlags uint16
	flags     uint16
	name      string
	sig       []byte
}

type memberRefRow struct {
	token uint32
	class uint32 // raw MemberRefParent coded index
	name  string
	sig   []byte
}

type typeSpecRow struct {
	token uint32
	sig   []byte
}

type methodSpecRow struct {
	token  uint32
	method uint32 // raw MethodDefOrRef coded index
	inst   []byte
}

type nestedClassRow struct {
	nested    uint32
	enclosing uint32
}

type interfaceImplRow struct {
	class        uint32
	interfaceRef uint32 // raw TypeDefOrRef coded index
}

// session owns the parsed tables and the caches used to render names.
type session struct {
	t          *tables
	image      *Image
	meta       *metadata
	module     string
	asms       []AssemblyRef
	moduleRefs []string

	typeDefs    []typeDefRow
	typeRefs    []typeRefRow
	typeSpecs   []typeSpecRow
	fields      []fieldRow
	methods     []methodDefRow
	members     []memberRefRow
	methodSpecs []methodSpecRow
	nested      map[uint32]uint32
	interfaces  map[uint32][]uint32

	methodPtrs []uint32
	fieldPtrs  []uint32

	typeDefNames       map[uint32]string
	typeRefNames       map[uint32]string
	typeSpecNames      map[uint32]string
	typeOwnerNames     []string
	methodOwner        []int32 // MethodDef row index -> type index
	fieldOwner         map[uint32]int32
	methodDisplays     map[uint32]string
	memberDisplays     map[uint32]string
	methodSpecDisplays map[uint32]string
	fieldDisplays      map[uint32]string
	methodStack        map[uint32]MethodStackInfo
	diagnostics        []core.Diagnostic
}

// buildImage reads the tables and produces the managed image description.
func buildImage(meta *metadata) (*Image, []core.Diagnostic, error) {
	image := &Image{
		Runtime:         ".NET",
		MetadataVersion: meta.version,
		Streams:         append([]Stream(nil), meta.streams...),
	}
	s := &session{
		t:                  meta.tables,
		meta:               meta,
		image:              image,
		nested:             make(map[uint32]uint32),
		interfaces:         make(map[uint32][]uint32),
		typeDefNames:       make(map[uint32]string),
		typeRefNames:       make(map[uint32]string),
		typeSpecNames:      make(map[uint32]string),
		fieldOwner:         make(map[uint32]int32),
		methodDisplays:     make(map[uint32]string),
		memberDisplays:     make(map[uint32]string),
		methodSpecDisplays: make(map[uint32]string),
		fieldDisplays:      make(map[uint32]string),
		methodStack:        make(map[uint32]MethodStackInfo),
	}
	if err := s.readTables(); err != nil {
		return nil, nil, err
	}
	image.ModuleName = s.module
	image.References = s.asms
	s.resolveTypeNames()
	s.buildTypeRefs()
	if err := s.buildTypesAndMethods(); err != nil {
		return nil, nil, err
	}
	if err := s.buildMemberRefs(); err != nil {
		return nil, nil, err
	}
	if err := s.buildTypeSpecs(); err != nil {
		return nil, nil, err
	}
	if err := s.buildMethodSpecs(); err != nil {
		return nil, nil, err
	}
	image.meta = meta
	image.tables = meta.tables
	image.resolution = s
	s.buildLookupIndexes()
	s.releaseBuildRows()
	return image, s.diagnostics, nil
}

// buildLookupIndexes prepares RVA lookup and display names once.
func (s *session) buildLookupIndexes() {
	image := s.image
	image.methodByRVA = make(map[uint32]int, len(image.Methods))
	image.methodByToken = make(map[uint32]int, len(image.Methods))
	image.qualified = make(map[uint32]string, len(image.Methods))
	counts := make(map[string]int, len(image.Methods))
	for index := range image.Methods {
		method := &image.Methods[index]
		image.methodByToken[method.Token] = index
		if method.RVA != 0 {
			if _, exists := image.methodByRVA[method.RVA]; !exists {
				image.methodByRVA[method.RVA] = index
			}
		}
		owner := s.moduleOrTypeName(method.DeclaringType)
		qualified := method.Name
		if owner != "" {
			qualified = owner + "::" + method.Name
		}
		image.qualified[method.Token] = qualified
		counts[qualified]++
	}
	image.symbolNames = make(map[uint32]string, len(image.Methods))
	for index := range image.Methods {
		method := &image.Methods[index]
		name := image.qualified[method.Token]
		if counts[name] > 1 && method.RVA != 0 {
			name = fmt.Sprintf("%s@0x%x", name, method.RVA)
		}
		image.symbolNames[method.Token] = name
	}
}

// releaseBuildRows drops the temporary table rows once the public model and
// lookup maps are complete. Signature/name queries only need the maps that
// remain on the session.
func (s *session) releaseBuildRows() {
	s.typeDefs = nil
	s.typeRefs = nil
	s.typeSpecs = nil
	s.fields = nil
	s.methods = nil
	s.members = nil
	s.methodSpecs = nil
	s.nested = nil
	s.interfaces = nil
	s.methodPtrs = nil
	s.fieldPtrs = nil
	s.methodOwner = nil
	s.fieldOwner = nil
	s.asms = nil
	s.moduleRefs = nil
	s.t = nil
	s.meta = nil
}

func (s *session) moduleOrTypeName(typeIndex int32) string {
	if typeIndex < 0 || int(typeIndex) >= len(s.image.Types) {
		if s.module != "" {
			return s.module
		}
		return "<Module>"
	}
	name := s.image.Types[typeIndex].FullName
	if name == "" {
		return s.image.Types[typeIndex].Name
	}
	return name
}

// readTables reads every table the model uses. A malformed row aborts the build
// because a wrong column offset would otherwise turn into a wrong name.
func (s *session) readTables() error {
	t := s.t
	if rows := t.rows[tableModule]; rows > 0 {
		c, err := t.rowCursor(tableModule, 1)
		if err != nil {
			return err
		}
		_ = c.u16() // Generation
		s.module = c.string()
		_ = c.guidIndex()
		_ = c.guidIndex()
		_ = c.guidIndex()
		if c.err != nil {
			return fmt.Errorf("Module row: %w", c.err)
		}
	}
	if rows := t.rows[tableAssembly]; rows > 0 {
		c, err := t.rowCursor(tableAssembly, 1)
		if err != nil {
			return err
		}
		_ = c.u32() // HashAlgId
		major, minor, build, revision := c.u16(), c.u16(), c.u16(), c.u16()
		flags := c.u32()
		publicKey := c.blob()
		name := c.string()
		culture := c.string()
		if c.err != nil {
			return fmt.Errorf("Assembly row: %w", c.err)
		}
		s.image.Assembly = &Assembly{
			Name: name, Version: versionString(major, minor, build, revision),
			Culture: culture, PublicKeyToken: publicKeyToken(publicKey, flags), Flags: flags,
		}
	}
	for row := uint32(1); row <= t.rows[tableAssemblyRef]; row++ {
		c, err := t.rowCursor(tableAssemblyRef, row)
		if err != nil {
			return err
		}
		major, minor, build, revision := c.u16(), c.u16(), c.u16(), c.u16()
		flags := c.u32()
		publicKey := c.blob()
		name := c.string()
		culture := c.string()
		_ = c.blob() // HashValue
		if c.err != nil {
			return fmt.Errorf("AssemblyRef row %d: %w", row, c.err)
		}
		s.asms = append(s.asms, AssemblyRef{
			Token: tokenOf(tableAssemblyRef, row), Name: name,
			Version: versionString(major, minor, build, revision),
			Culture: culture, PublicKeyToken: publicKeyToken(publicKey, flags),
		})
	}
	for row := uint32(1); row <= t.rows[tableModuleRef]; row++ {
		c, err := t.rowCursor(tableModuleRef, row)
		if err != nil {
			return err
		}
		s.moduleRefs = append(s.moduleRefs, c.string())
		if c.err != nil {
			return fmt.Errorf("ModuleRef row %d: %w", row, c.err)
		}
	}
	for row := uint32(1); row <= t.rows[tableTypeRef]; row++ {
		c, err := t.rowCursor(tableTypeRef, row)
		if err != nil {
			return err
		}
		s.typeRefs = append(s.typeRefs, typeRefRow{
			token: tokenOf(tableTypeRef, row), scope: c.codedIndex(codedResolutionScope),
			name: c.string(), namespace: c.string(),
		})
		if c.err != nil {
			return fmt.Errorf("TypeRef row %d: %w", row, c.err)
		}
	}
	for row := uint32(1); row <= t.rows[tableTypeDef]; row++ {
		c, err := t.rowCursor(tableTypeDef, row)
		if err != nil {
			return err
		}
		s.typeDefs = append(s.typeDefs, typeDefRow{
			token: tokenOf(tableTypeDef, row), flags: c.u32(),
			name: c.string(), namespace: c.string(),
			extends:   c.codedIndex(codedTypeDefOrRef),
			fieldList: c.tableIndex(tableField), methodList: c.tableIndex(tableMethodDef),
		})
		if c.err != nil {
			return fmt.Errorf("TypeDef row %d: %w", row, c.err)
		}
	}
	for row := uint32(1); row <= t.rows[tableFieldPtr]; row++ {
		c, err := t.rowCursor(tableFieldPtr, row)
		if err != nil {
			return err
		}
		s.fieldPtrs = append(s.fieldPtrs, c.tableIndex(tableField))
		if c.err != nil {
			return fmt.Errorf("FieldPtr row %d: %w", row, c.err)
		}
	}
	for row := uint32(1); row <= t.rows[tableField]; row++ {
		c, err := t.rowCursor(tableField, row)
		if err != nil {
			return err
		}
		s.fields = append(s.fields, fieldRow{
			token: tokenOf(tableField, row), flags: c.u16(), name: c.string(), sig: c.blob(),
		})
		if c.err != nil {
			return fmt.Errorf("Field row %d: %w", row, c.err)
		}
	}
	for row := uint32(1); row <= t.rows[tableMethodPtr]; row++ {
		c, err := t.rowCursor(tableMethodPtr, row)
		if err != nil {
			return err
		}
		s.methodPtrs = append(s.methodPtrs, c.tableIndex(tableMethodDef))
		if c.err != nil {
			return fmt.Errorf("MethodPtr row %d: %w", row, c.err)
		}
	}
	for row := uint32(1); row <= t.rows[tableMethodDef]; row++ {
		c, err := t.rowCursor(tableMethodDef, row)
		if err != nil {
			return err
		}
		s.methods = append(s.methods, methodDefRow{
			token: tokenOf(tableMethodDef, row), rva: c.u32(),
			implFlags: c.u16(), flags: c.u16(), name: c.string(), sig: c.blob(),
		})
		if c.err != nil {
			return fmt.Errorf("MethodDef row %d: %w", row, c.err)
		}
	}
	for row := uint32(1); row <= t.rows[tableMemberRef]; row++ {
		c, err := t.rowCursor(tableMemberRef, row)
		if err != nil {
			return err
		}
		s.members = append(s.members, memberRefRow{
			token: tokenOf(tableMemberRef, row), class: c.codedIndex(codedMemberRefParent),
			name: c.string(), sig: c.blob(),
		})
		if c.err != nil {
			return fmt.Errorf("MemberRef row %d: %w", row, c.err)
		}
	}
	for row := uint32(1); row <= t.rows[tableTypeSpec]; row++ {
		c, err := t.rowCursor(tableTypeSpec, row)
		if err != nil {
			return err
		}
		s.typeSpecs = append(s.typeSpecs, typeSpecRow{token: tokenOf(tableTypeSpec, row), sig: c.blob()})
		if c.err != nil {
			return fmt.Errorf("TypeSpec row %d: %w", row, c.err)
		}
	}
	for row := uint32(1); row <= t.rows[tableMethodSpec]; row++ {
		c, err := t.rowCursor(tableMethodSpec, row)
		if err != nil {
			return err
		}
		s.methodSpecs = append(s.methodSpecs, methodSpecRow{
			token:  tokenOf(tableMethodSpec, row),
			method: c.codedIndex(codedMethodDefOrRef), inst: c.blob(),
		})
		if c.err != nil {
			return fmt.Errorf("MethodSpec row %d: %w", row, c.err)
		}
	}
	for row := uint32(1); row <= t.rows[tableNestedClass]; row++ {
		c, err := t.rowCursor(tableNestedClass, row)
		if err != nil {
			return err
		}
		nested := c.tableIndex(tableTypeDef)
		enclosing := c.tableIndex(tableTypeDef)
		if c.err != nil {
			return fmt.Errorf("NestedClass row %d: %w", row, c.err)
		}
		s.nested[tokenOf(tableTypeDef, nested)] = tokenOf(tableTypeDef, enclosing)
	}
	for row := uint32(1); row <= t.rows[tableInterfaceImpl]; row++ {
		c, err := t.rowCursor(tableInterfaceImpl, row)
		if err != nil {
			return err
		}
		class := c.tableIndex(tableTypeDef)
		iface := c.codedIndex(codedTypeDefOrRef)
		if c.err != nil {
			return fmt.Errorf("InterfaceImpl row %d: %w", row, c.err)
		}
		token := tokenOf(tableTypeDef, class)
		s.interfaces[token] = append(s.interfaces[token], iface)
	}
	return nil
}

// buildTypeRefs copies the TypeRef table into the model. Signatures and IL
// tokens resolve through the same table, so an empty model list would make a
// body render a raw token even though the name is known.
func (s *session) buildTypeRefs() {
	for index := range s.typeRefs {
		row := &s.typeRefs[index]
		s.image.TypeRefs = append(s.image.TypeRefs, TypeRef{
			Token: row.token, Scope: s.typeRefScope(row.scope),
			Namespace: row.namespace, Name: row.name,
			FullName: s.typeRefNames[row.token],
		})
	}
}

// typeRefScope renders the resolution scope of a TypeRef.
func (s *session) typeRefScope(raw uint32) string {
	table, row, ok := decodeCodedIndex(codedResolutionScope, raw)
	if !ok {
		return ""
	}
	switch table {
	case tableModule:
		return s.module
	case tableModuleRef:
		return s.moduleRefName(row)
	case tableAssemblyRef:
		return s.assemblyRefName(row)
	case tableTypeRef:
		return s.typeRefNames[tokenOf(tableTypeRef, row)]
	}
	return ""
}

// resolveTypeNames computes namespace-qualified and nested names once.
func (s *session) resolveTypeNames() {
	for index := range s.typeRefs {
		row := s.typeRefs[index]
		s.typeRefNames[row.token] = s.typeRefFullName(row, nil)
	}
	s.typeOwnerNames = make([]string, len(s.typeDefs))
	for index := range s.typeDefs {
		row := s.typeDefs[index]
		s.typeDefNames[row.token] = s.typeDefFullName(row.token)
		s.typeOwnerNames[index] = s.typeDefNames[row.token]
	}
}

// typeDefFullName resolves a TypeDef name, including a nested-class prefix.
func (s *session) typeDefFullName(token uint32) string {
	if name, ok := s.typeDefNames[token]; ok {
		return name
	}
	row := s.typeDefByToken(token)
	if row == nil {
		return fmt.Sprintf("token(0x%08x)", token)
	}
	name := qualify(row.namespace, row.name)
	if enclosing, ok := s.nested[token]; ok {
		// Guard against a malformed nesting cycle. The map entry is already
		// being resolved, so the simple name is the only stable answer.
		parent := s.typeDefByToken(enclosing)
		if parent == nil || enclosing == token {
			s.addDiagnostic("clr-nested-cycle", fmt.Sprintf("type %s has an invalid enclosing type 0x%08x", name, enclosing))
		} else {
			s.typeDefNames[token] = name // temporary marker for the cycle guard
			name = s.typeDefFullName(enclosing) + "+" + row.name
		}
	}
	s.typeDefNames[token] = name
	return name
}

// typeRefFullName resolves a TypeRef name and the assembly or module it comes
// from.
func (s *session) typeRefFullName(row typeRefRow, seen map[uint32]bool) string {
	if name, ok := s.typeRefNames[row.token]; ok {
		return name
	}
	base := qualify(row.namespace, row.name)
	name := base
	table, scopeRow, ok := decodeCodedIndex(codedResolutionScope, row.scope)
	if ok {
		switch table {
		case tableTypeRef:
			if seen == nil {
				seen = make(map[uint32]bool)
			}
			if seen[row.token] {
				s.addDiagnostic("clr-nested-cycle", fmt.Sprintf("TypeRef 0x%08x has a scope cycle", row.token))
				break
			}
			seen[row.token] = true
			if scope := s.typeRefByRow(scopeRow); scope != nil {
				name = s.typeRefFullName(*scope, seen) + "+" + row.name
			}
		case tableAssemblyRef:
			name = "[" + s.assemblyRefName(scopeRow) + "]" + base
		case tableModuleRef:
			name = "[" + s.moduleRefName(scopeRow) + "]" + base
		case tableModule:
			// Same module; no prefix.
		}
	}
	s.typeRefNames[row.token] = name
	return name
}

func (s *session) assemblyRefName(row uint32) string {
	if row == 0 || int(row) > len(s.asms) {
		return fmt.Sprintf("assembly-ref-%d", row)
	}
	return s.asms[row-1].Name
}

func (s *session) moduleRefName(row uint32) string {
	if row == 0 || int(row) > len(s.moduleRefs) {
		return fmt.Sprintf("module-ref-%d", row)
	}
	return s.moduleRefs[row-1]
}

func (s *session) typeDefByToken(token uint32) *typeDefRow {
	if token>>24 != uint32(tableTypeDef) {
		return nil
	}
	row := token & 0xFFFFFF
	if row == 0 || int(row) > len(s.typeDefs) {
		return nil
	}
	return &s.typeDefs[row-1]
}

func (s *session) typeRefByRow(row uint32) *typeRefRow {
	if row == 0 || int(row) > len(s.typeRefs) {
		return nil
	}
	return &s.typeRefs[row-1]
}

// buildTypesAndMethods groups methods and fields under their type, decodes the
// member signatures and fills the flat method table.
func (s *session) buildTypesAndMethods() error {
	methodListLength := uint32(len(s.methods))
	if len(s.methodPtrs) > 0 {
		methodListLength = uint32(len(s.methodPtrs))
	}
	fieldListLength := uint32(len(s.fields))
	if len(s.fieldPtrs) > 0 {
		fieldListLength = uint32(len(s.fieldPtrs))
	}
	s.methodOwner = make([]int32, len(s.methods))
	for index := range s.methodOwner {
		s.methodOwner[index] = -1
	}
	typeMethods := make([][]int32, len(s.typeDefs))
	typeFields := make([][]int32, len(s.typeDefs))
	for index := range s.typeDefs {
		row := &s.typeDefs[index]
		start := row.methodList
		end := methodListLength + 1
		if index+1 < len(s.typeDefs) {
			end = s.typeDefs[index+1].methodList
		}
		if start == 0 {
			start = end
		}
		if start > end || end > methodListLength+1 {
			s.addDiagnostic("clr-method-list", fmt.Sprintf("type %s has a method list %d..%d outside %d entries",
				s.typeDefNames[row.token], start, end, methodListLength))
		} else {
			for listIndex := start; listIndex < end; listIndex++ {
				methodRow, err := s.methodListRow(listIndex)
				if err != nil {
					return err
				}
				methodIndex := int(methodRow) - 1
				if methodIndex < 0 || methodIndex >= len(s.methods) {
					s.addDiagnostic("clr-method-list", fmt.Sprintf("type %s refers to method row %d", s.typeDefNames[row.token], methodRow))
					continue
				}
				if s.methodOwner[methodIndex] < 0 {
					s.methodOwner[methodIndex] = int32(index)
				}
				typeMethods[index] = append(typeMethods[index], int32(methodIndex))
			}
		}
		fieldStart := row.fieldList
		fieldEnd := fieldListLength + 1
		if index+1 < len(s.typeDefs) {
			fieldEnd = s.typeDefs[index+1].fieldList
		}
		if fieldStart == 0 {
			fieldStart = fieldEnd
		}
		if fieldStart > fieldEnd || fieldEnd > fieldListLength+1 {
			s.addDiagnostic("clr-field-list", fmt.Sprintf("type %s has a field list %d..%d outside %d entries",
				s.typeDefNames[row.token], fieldStart, fieldEnd, fieldListLength))
		} else {
			for listIndex := fieldStart; listIndex < fieldEnd; listIndex++ {
				fieldRowNumber, err := s.fieldListRow(listIndex)
				if err != nil {
					return err
				}
				fieldIndex := int(fieldRowNumber) - 1
				if fieldIndex < 0 || fieldIndex >= len(s.fields) {
					s.addDiagnostic("clr-field-list", fmt.Sprintf("type %s refers to field row %d", s.typeDefNames[row.token], fieldRowNumber))
					continue
				}
				typeFields[index] = append(typeFields[index], int32(fieldIndex))
				s.fieldOwner[tokenOf(tableField, fieldRowNumber)] = int32(index)
			}
		}
	}
	// The flat method table is built before MemberRefs because a MemberRef can
	// name a MethodDef as its parent.
	for index := range s.methods {
		row := &s.methods[index]
		method := Method{
			Token: row.token, RVA: row.rva, Name: row.name,
			DeclaringType: s.methodOwner[index], ImplFlags: row.implFlags, Flags: row.flags,
			Attributes: methodAttributes(row.flags, row.implFlags),
		}
		callConv, returnType, parameters, generic, err := s.methodSignature(row.sig)
		owner := s.methodOwnerName(method.DeclaringType)
		if err != nil {
			s.addDiagnostic("clr-signature-error", fmt.Sprintf("method 0x%08x %s: %v", row.token, row.name, err))
		} else {
			method.ReturnType = returnType
			method.Parameters = parameters
			method.GenericArity = generic
			method.Signature = callConv + returnType + " " + owner + "::" + row.name + "(" + strings.Join(parameters, ", ") + ")"
		}
		s.image.Methods = append(s.image.Methods, method)
		s.methodDisplays[row.token] = method.Signature
		if method.Signature == "" {
			s.methodDisplays[row.token] = owner + "::" + row.name
		}
	}
	// Types are filled after the method table so their indexes are valid.
	for index := range s.typeDefs {
		row := &s.typeDefs[index]
		managed := Type{
			Token: row.token, Namespace: row.namespace, Name: row.name,
			FullName: s.typeDefNames[row.token], Flags: row.flags,
			Attributes: typeAttributes(row.flags),
			Methods:    typeMethods[index],
		}
		if row.extends != 0 {
			managed.BaseType = s.typeDisplayCoded(row.extends, codedTypeDefOrRef)
		}
		if enclosing, ok := s.nested[row.token]; ok {
			managed.EnclosingType = s.typeDefNames[enclosing]
		}
		for _, interfaceRef := range s.interfaces[row.token] {
			managed.Interfaces = append(managed.Interfaces, s.typeDisplayCoded(interfaceRef, codedTypeDefOrRef))
		}
		for _, fieldIndex := range typeFields[index] {
			field := &s.fields[fieldIndex]
			fieldType := ""
			if name, err := s.fieldSignature(field.sig); err != nil {
				s.addDiagnostic("clr-signature-error", fmt.Sprintf("field 0x%08x %s: %v", field.token, field.name, err))
			} else {
				fieldType = name
			}
			owner := s.methodOwnerName(int32(index)) + "::"
			if fieldType == "" {
				s.fieldDisplays[field.token] = owner + field.name
			} else {
				s.fieldDisplays[field.token] = fieldType + " " + owner + field.name
			}
			managed.Fields = append(managed.Fields, Field{
				Token: field.token, Name: field.name, Flags: uint32(field.flags),
				Attributes: fieldAttributes(field.flags), Type: fieldType,
			})
		}
		s.image.Types = append(s.image.Types, managed)
	}
	for index := range s.fields {
		field := &s.fields[index]
		if _, ok := s.fieldDisplays[field.token]; ok {
			continue
		}
		owner := ""
		if typeIndex, ok := s.fieldOwner[field.token]; ok {
			owner = s.methodOwnerName(typeIndex) + "::"
		}
		if fieldType, err := s.fieldSignature(field.sig); err == nil {
			s.fieldDisplays[field.token] = fieldType + " " + owner + field.name
		} else {
			s.fieldDisplays[field.token] = owner + field.name
		}
	}
	return nil
}

// methodListRow resolves one index of the MethodList column, following
// MethodPtr when an unoptimized table stream stores an indirection.
func (s *session) methodListRow(index uint32) (uint32, error) {
	if len(s.methodPtrs) == 0 {
		if index < 1 || int(index) > len(s.methods) {
			return 0, fmt.Errorf("MethodList index %d is outside %d methods", index, len(s.methods))
		}
		return index, nil
	}
	if index < 1 || int(index) > len(s.methodPtrs) {
		return 0, fmt.Errorf("MethodList index %d is outside %d MethodPtr rows", index, len(s.methodPtrs))
	}
	return s.methodPtrs[index-1], nil
}

func (s *session) fieldListRow(index uint32) (uint32, error) {
	if len(s.fieldPtrs) == 0 {
		if index < 1 || int(index) > len(s.fields) {
			return 0, fmt.Errorf("FieldList index %d is outside %d fields", index, len(s.fields))
		}
		return index, nil
	}
	if index < 1 || int(index) > len(s.fieldPtrs) {
		return 0, fmt.Errorf("FieldList index %d is outside %d FieldPtr rows", index, len(s.fieldPtrs))
	}
	return s.fieldPtrs[index-1], nil
}

func (s *session) methodOwnerName(typeIndex int32) string {
	if typeIndex < 0 || int(typeIndex) >= len(s.typeOwnerNames) {
		if s.module != "" {
			return s.module
		}
		return "<Module>"
	}
	return s.typeOwnerNames[typeIndex]
}

// buildMemberRefs renders every MemberRef and stores the display form that an
// IL instruction and a call-site query need.
func (s *session) buildMemberRefs() error {
	for index := range s.members {
		row := &s.members[index]
		parent := s.memberRefParent(row.class)
		kind, signature, stack, err := s.memberRefSignature(row.sig, parent, row.name)
		if err != nil {
			s.addDiagnostic("clr-signature-error", fmt.Sprintf("member ref 0x%08x %s: %v", row.token, row.name, err))
		}
		display := signature
		if kind == "field" {
			display = signature + " " + parent + "::" + row.name
			fieldDisplay := parent + "::" + row.name
			if signature != "" {
				fieldDisplay = signature + " " + parent + "::" + row.name
			}
			s.fieldDisplays[row.token] = fieldDisplay
		} else if signature != "" {
			display = signature
			if err == nil {
				s.methodStack[row.token] = stack
			}
		} else {
			display = parent + "::" + row.name
		}
		s.image.MemberRefs = append(s.image.MemberRefs, MemberRef{
			Token: row.token, Parent: parent, Name: row.name, Kind: kind, Signature: signature,
		})
		s.memberDisplays[row.token] = display
	}
	return nil
}

// buildTypeSpecs renders generic instantiations used as type operands.
func (s *session) buildTypeSpecs() error {
	for index := range s.typeSpecs {
		row := &s.typeSpecs[index]
		name, err := s.signatureType(row.sig)
		if err != nil {
			s.addDiagnostic("clr-signature-error", fmt.Sprintf("type spec 0x%08x: %v", row.token, err))
		}
		s.image.TypeSpecs = append(s.image.TypeSpecs, TypeSpec{Token: row.token, Name: name})
		s.typeSpecNames[row.token] = name
	}
	return nil
}

// buildMethodSpecs renders generic method instantiations.
func (s *session) buildMethodSpecs() error {
	for index := range s.methodSpecs {
		row := &s.methodSpecs[index]
		base := s.methodDisplayCoded(row.method, codedMethodDefOrRef)
		arguments, err := s.genericInstanceArguments(row.inst)
		if err != nil {
			s.addDiagnostic("clr-signature-error", fmt.Sprintf("method spec 0x%08x: %v", row.token, err))
		}
		display := base
		if len(arguments) > 0 {
			display = base + "<" + strings.Join(arguments, ", ") + ">"
		}
		s.image.MethodSpecs = append(s.image.MethodSpecs, MethodSpec{Token: row.token, Display: display})
		s.methodSpecDisplays[row.token] = display
		if methodTable, methodRow, ok := decodeCodedIndex(codedMethodDefOrRef, row.method); ok {
			target := tokenOf(methodTable, methodRow)
			switch methodTable {
			case tableMemberRef:
				if info, ok := s.methodStack[target]; ok {
					s.methodStack[row.token] = info
				}
			case tableMethodDef:
				if method := s.image.MethodByToken(target); method != nil {
					s.methodStack[row.token] = methodDefStackInfo(method)
				}
			}
		}
	}
	return nil
}

// memberRefParent renders the class a MemberRef belongs to.
func (s *session) memberRefParent(raw uint32) string {
	table, row, ok := decodeCodedIndex(codedMemberRefParent, raw)
	if !ok {
		return ""
	}
	switch table {
	case tableTypeDef, tableTypeRef, tableTypeSpec:
		return s.typeDisplayToken(tokenOf(table, row))
	case tableModuleRef:
		return "[" + s.moduleRefName(row) + "]"
	case tableMethodDef:
		return s.methodDisplayToken(tokenOf(tableMethodDef, row))
	}
	return ""
}

func (s *session) typeDisplayCoded(raw uint32, index codedIndex) string {
	table, row, ok := decodeCodedIndex(index, raw)
	if !ok {
		return ""
	}
	return s.typeDisplayToken(tokenOf(table, row))
}

func (s *session) typeDisplayToken(token uint32) string {
	switch tableID(token >> 24) {
	case tableTypeDef:
		if name := s.typeDefNames[token]; name != "" {
			return name
		}
		return fmt.Sprintf("typedef-0x%06x", token&0xFFFFFF)
	case tableTypeRef:
		if name := s.typeRefNames[token]; name != "" {
			return name
		}
		return fmt.Sprintf("typeref-0x%06x", token&0xFFFFFF)
	case tableTypeSpec:
		if name := s.typeSpecNames[token]; name != "" {
			return name
		}
		return fmt.Sprintf("typespec-0x%06x", token&0xFFFFFF)
	}
	return fmt.Sprintf("token(0x%08x)", token)
}

func (s *session) methodDisplayCoded(raw uint32, index codedIndex) string {
	table, row, ok := decodeCodedIndex(index, raw)
	if !ok {
		return ""
	}
	return s.methodDisplayToken(tokenOf(table, row))
}

func (s *session) methodDisplayToken(token uint32) string {
	switch tableID(token >> 24) {
	case tableMethodDef:
		if display := s.methodDisplays[token]; display != "" {
			return display
		}
		if method := s.image.MethodByToken(token); method != nil {
			owner := s.methodOwnerName(method.DeclaringType)
			return owner + "::" + method.Name
		}
		return fmt.Sprintf("method-0x%06x", token&0xFFFFFF)
	case tableMemberRef:
		if display := s.memberDisplays[token]; display != "" {
			return display
		}
		return fmt.Sprintf("memberref-0x%06x", token&0xFFFFFF)
	case tableMethodSpec:
		if display := s.methodSpecDisplays[token]; display != "" {
			return display
		}
		return fmt.Sprintf("methodspec-0x%06x", token&0xFFFFFF)
	}
	return fmt.Sprintf("token(0x%08x)", token)
}

func (s *session) fieldDisplayToken(token uint32) string {
	if display := s.fieldDisplays[token]; display != "" {
		return display
	}
	switch tableID(token >> 24) {
	case tableField:
		return fmt.Sprintf("field-0x%06x", token&0xFFFFFF)
	case tableMemberRef:
		return fmt.Sprintf("memberref-0x%06x", token&0xFFFFFF)
	}
	return fmt.Sprintf("token(0x%08x)", token)
}

// addDiagnostic records a recoverable structural gap.
func (s *session) addDiagnostic(code, message string) {
	s.diagnostics = append(s.diagnostics, core.Diagnostic{Code: code, Message: message})
}

func versionString(major, minor, build, revision uint16) string {
	return strconv.Itoa(int(major)) + "." + strconv.Itoa(int(minor)) + "." +
		strconv.Itoa(int(build)) + "." + strconv.Itoa(int(revision))
}

func qualify(namespace, name string) string {
	if namespace == "" {
		return name
	}
	return namespace + "." + name
}

// publicKeyToken returns the eight-byte reference token. A reference stores the
// token directly; an assembly definition stores the full key, so the token is
// the last eight bytes of its SHA-1 hash in reverse order.
func publicKeyToken(blob []byte, flags uint32) string {
	if len(blob) == 0 {
		return ""
	}
	if len(blob) == 8 && flags&0x1 == 0 {
		// An AssemblyRef stores the token itself, already in display order.
		return hex.EncodeToString(blob)
	}
	// ECMA-335 defines the public key token as the last eight bytes of the
	// SHA-1 hash of the assembly key, in reverse order.
	digest := crypto.SHA1.New()
	digest.Write(blob)
	sum := digest.Sum(nil)
	token := sum[len(sum)-8:]
	reversed := make([]byte, len(token))
	for index := range token {
		reversed[len(token)-1-index] = token[index]
	}
	return hex.EncodeToString(reversed)
}
