package dotnet

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// The .NET payload plans are a small, fixed, declarative IR. Go code only
// implements the NRBF record encoder plus the generic composition primitives
// below; all chain shapes, identifiers and payload literals live in the
// XOR-encoded static archive (static/plans.json, static/identifiers/**).
const (
	planSchema  = "dotnet-nrbf-plan"
	planVersion = 1

	maxPlanDepth = 8
)

// planDocument is the on-disk plan archive (static/plans.json).
type planDocument struct {
	Schema  string          `json:"schema"`
	Version int             `json:"version"`
	Plans   map[string]plan `json:"plans"`
}

// plan is one assembly program. Kind determines the output pipeline:
//
//	nrbf: records are encoded as an MS-NRBF stream, then the selected
//	      formatter is applied (BinaryFormatter/LOSFormatter/SOAPFormatter...)
//	json: Value is realised as a JSON document (JSONFormatter)
//	raw:  Value is realised as raw bytes (protocol/template payloads)
type plan struct {
	Kind    string         `json:"kind"`
	Locals  map[string]any `json:"locals,omitempty"`
	Records []any          `json:"records,omitempty"`
	Value   any            `json:"value,omitempty"`
}

var (
	planDocOnce sync.Once
	planDoc     planDocument
)

func loadPlanDocument() *planDocument {
	planDocOnce.Do(func() {
		raw, err := readResource("plans.json")
		if err != nil {
			panic(fmt.Sprintf("dotnet: read plans.json failed: %v", err))
		}
		if err := json.Unmarshal(raw, &planDoc); err != nil {
			panic(fmt.Sprintf("dotnet: parse plans.json failed: %v", err))
		}
		if planDoc.Schema != planSchema {
			panic(fmt.Sprintf("dotnet: unsupported plan schema %q (want %q)", planDoc.Schema, planSchema))
		}
		if planDoc.Version != planVersion {
			panic(fmt.Sprintf("dotnet: unsupported plan version %d (want %d)", planDoc.Version, planVersion))
		}
		if len(planDoc.Plans) == 0 {
			panic("dotnet: plans.json contains no plans")
		}
	})

	return &planDoc
}

func lookupPlan(id string) (plan, bool) {
	doc := loadPlanDocument()
	p, ok := doc.Plans[id]

	return p, ok
}

// planContext carries the immutable request bindings plus the mutable record
// state required while assembling one plan.
type planContext struct {
	bindings  map[string]any
	libraries map[int]BinaryLibraryRecord
	soap      []Record
	depth     int
}

func newPlanContext(bindings map[string]any, depth int) *planContext {
	ctx := &planContext{
		libraries: make(map[int]BinaryLibraryRecord),
		depth:     depth,
	}
	ctx.bindings = make(map[string]any, len(bindings))
	for k, v := range bindings {
		ctx.bindings[k] = v
	}
	return ctx
}

// executePlan runs an opaque top-level plan and applies the selected
// formatter to its output. Nested plans use executePlanAtDepth and always
// yield their underlying byte stream, because a parent plan embeds the child's
// bytes or base64 text.
func executePlan(id string, bindings map[string]any, formatter string) ([]byte, error) {
	planDef, ok := lookupPlan(id)
	if !ok {
		return nil, fmt.Errorf("dotnet: unknown plan id %q", id)
	}
	if len(bindings) == 0 {
		bindings = map[string]any{}
	}
	ctx := newPlanContext(bindings, 0)
	if err := ctx.applyLocals(planDef); err != nil {
		return nil, err
	}

	switch planDef.Kind {
	case "nrbf":
		stream, err := ctx.assembleRecords(planDef.Records)
		if err != nil {
			return nil, err
		}
		return applyFormatter(formatter, stream, ctx.soap)
	case "json":
		value, err := ctx.value(planDef.Value)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("dotnet: marshal plan JSON: %w", err)
		}
		return raw, nil
	case "raw":
		value, err := ctx.stringValue(planDef.Value)
		if err != nil {
			return nil, err
		}
		return []byte(value), nil
	default:
		return nil, fmt.Errorf("dotnet: plan %q has unsupported kind %q", id, planDef.Kind)
	}
}

func (ctx *planContext) applyLocals(planDef plan) error {
	if len(planDef.Locals) == 0 {
		return nil
	}
	keys := make([]string, 0, len(planDef.Locals))
	for key := range planDef.Locals {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value, err := ctx.value(planDef.Locals[key])
		if err != nil {
			return fmt.Errorf("dotnet: plan local %q: %w", key, err)
		}
		ctx.bindings[key] = value
	}
	return nil
}

func (ctx *planContext) assembleRecords(nodes []any) ([]byte, error) {
	var builder strings.Builder
	for _, raw := range nodes {
		node, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("dotnet: plan record must be an object, got %T", raw)
		}
		record, err := ctx.record(node)
		if err != nil {
			return nil, err
		}
		if soap, _ := node["soap"].(bool); soap {
			ctx.soap = append(ctx.soap, record)
		}
		encoded, err := record.ToRecordBin()
		if err != nil {
			return nil, err
		}
		builder.WriteString(encoded)
	}
	builder.WriteByte(byte(RecordTypeEnumMap["MessageEnd"]))
	return []byte(builder.String()), nil
}

func applyFormatter(formatter string, stream []byte, soapRecords []Record) ([]byte, error) {
	switch formatter {
	case "", BinaryFormatter:
		return stream, nil
	case LOSFormatter:
		return []byte(FormatLOS(string(stream))), nil
	case SOAPFormatter:
		xmlData, _, err := FormatSOAP(soapRecords)
		if err != nil {
			return nil, err
		}
		return []byte(xmlData), nil
	case SOAPFormatterWithExceptions:
		xmlData, err := FormatSOAPWithExceptions(soapRecords)
		if err != nil {
			return nil, err
		}
		return []byte(xmlData), nil
	default:
		return nil, fmt.Errorf("dotnet: plan cannot be formatted as %q", formatter)
	}
}

// value realises one plan value expression. Plain JSON scalars are literals;
// record objects become NRBF record encoders; the reserved maps provide the
// bounded composition primitives (parameter, identifier, template, concat,
// base64, nested plan, ...).
func (ctx *planContext) value(raw any) (any, error) {
	switch v := raw.(type) {
	case nil:
		return nil, nil
	case bool:
		return v, nil
	case string:
		return v, nil
	case float64:
		return normalizeNumber(v)
	case json.Number:
		n, err := v.Int64()
		if err != nil {
			return nil, fmt.Errorf("dotnet: invalid plan number %q: %w", v.String(), err)
		}
		return int(n), nil
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			resolved, err := ctx.value(item)
			if err != nil {
				return nil, err
			}
			out[i] = resolved
		}
		return out, nil
	case map[string]any:
		return ctx.mapValue(v)
	default:
		return nil, fmt.Errorf("dotnet: unsupported plan value type %T", raw)
	}
}

func normalizeNumber(v float64) (any, error) {
	if v == float64(int64(v)) {
		return int(v), nil
	}
	return v, nil
}

func (ctx *planContext) mapValue(node map[string]any) (any, error) {
	if kind, ok := node["kind"].(string); ok {
		if isRecordKind(kind) {
			return ctx.record(node)
		}
		switch kind {
		case "int32":
			return ctx.intValue(node["value"])
		case "bool":
			value, ok := node["value"].(bool)
			if !ok {
				return nil, fmt.Errorf("dotnet: bool value must be a JSON boolean, got %T", node["value"])
			}
			return value, nil
		case "rawHex":
			return rawHexValue(node["hex"])
		case "primitive":
			return ctx.primitiveValue(node)
		case "object":
			return ctx.objectValue(node)
		case "array":
			items, _ := node["items"].([]any)
			result := make([]any, len(items))
			for i, item := range items {
				value, err := ctx.value(item)
				if err != nil {
					return nil, err
				}
				result[i] = value
			}
			return result, nil
		default:
			return nil, fmt.Errorf("dotnet: unsupported plan value kind %q", kind)
		}
	}

	if param, ok := node["param"].(string); ok {
		value, found := ctx.bindings[param]
		if !found {
			return nil, fmt.Errorf("dotnet: plan parameter %q is not bound", param)
		}
		return value, nil
	}
	if table, ok := node["ident"].(string); ok {
		key, _ := node["key"].(string)
		return lookupIdentifier(table, key)
	}
	if name, ok := node["format"].(string); ok {
		args, err := ctx.stringArgs(node["args"])
		if err != nil {
			return nil, err
		}
		formatArgs := make([]any, len(args))
		for i, arg := range args {
			formatArgs[i] = arg
		}
		return fmt.Sprintf(lookupTypeFormat(name), formatArgs...), nil
	}
	if name, ok := node["template"].(string); ok {
		return ctx.templateValue(name, node)
	}
	if expr, ok := node["base64"]; ok {
		text, err := ctx.stringValue(expr)
		if err != nil {
			return nil, err
		}
		return base64.StdEncoding.EncodeToString([]byte(text)), nil
	}
	if part, ok := node["concat"]; ok {
		parts, ok := part.([]any)
		if !ok {
			return nil, fmt.Errorf("dotnet: concat must be an array")
		}
		var builder strings.Builder
		for _, item := range parts {
			text, err := ctx.stringValue(item)
			if err != nil {
				return nil, err
			}
			builder.WriteString(text)
		}
		return builder.String(), nil
	}
	if planID, ok := node["plan"].(string); ok {
		return ctx.nestedPlan(planID, node)
	}
	if primitive, ok := node["primitive"].(string); ok {
		return primitiveEnum(primitive)
	}
	if classType, ok := node["class_type"].(map[string]any); ok {
		name, err := ctx.stringValue(classType["name"])
		if err != nil {
			return nil, err
		}
		libraryID, err := ctx.intValue(classType["library_id"])
		if err != nil {
			return nil, err
		}
		return ClassTypeInfo{TypeName: name, LibraryID: libraryID}, nil
	}
	if random, ok := node["randomLetters"].(map[string]any); ok {
		minLen, err := ctx.intValue(random["min"])
		if err != nil {
			return nil, err
		}
		maxLen, err := ctx.intValue(random["max"])
		if err != nil {
			return nil, err
		}
		return planRandomLetters(minLen, maxLen), nil
	}

	return nil, fmt.Errorf("dotnet: unsupported plan expression %v", node)
}

func (ctx *planContext) objectValue(node map[string]any) (map[string]any, error) {
	entries, ok := node["entries"].([]any)
	if !ok {
		return nil, fmt.Errorf("dotnet: object value requires an entries array")
	}
	out := make(map[string]any, len(entries))
	for _, raw := range entries {
		entry, ok := raw.([]any)
		if !ok || len(entry) != 2 {
			return nil, fmt.Errorf("dotnet: object entry must be a [key,value] pair")
		}
		key, err := ctx.stringValue(entry[0])
		if err != nil {
			return nil, err
		}
		value, err := ctx.value(entry[1])
		if err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, nil
}

func (ctx *planContext) templateValue(name string, node map[string]any) (string, error) {
	text := lookupTemplate(name)
	vars, _ := node["vars"].(map[string]any)
	for key, expr := range vars {
		value, err := ctx.stringValue(expr)
		if err != nil {
			return "", err
		}
		text = strings.ReplaceAll(text, "{{"+key+"}}", value)
	}
	if validate, _ := node["validate_xml"].(bool); validate && !IsValidXML([]byte(text)) {
		return "", fmt.Errorf("dotnet: plan template %q produced invalid XML", name)
	}
	return text, nil
}

func (ctx *planContext) nestedPlan(planID string, node map[string]any) (string, error) {
	childBindings := make(map[string]any, len(ctx.bindings))
	for k, v := range ctx.bindings {
		childBindings[k] = v
	}
	if bind, ok := node["bind"].(map[string]any); ok {
		for key, expr := range bind {
			value, err := ctx.value(expr)
			if err != nil {
				return "", err
			}
			childBindings[key] = value
		}
	}
	childCtxBindings := childBindings
	// The child plan must be executed with the same depth counter. executePlan
	// starts at zero, so use an explicit helper that accepts the parent depth.
	data, err := executePlanAtDepth(planID, childCtxBindings, ctx.depth+1)
	if err != nil {
		return "", err
	}
	encoding, _ := node["encoding"].(string)
	switch encoding {
	case "", "raw":
		return string(data), nil
	case "base64":
		return base64.StdEncoding.EncodeToString(data), nil
	default:
		return "", fmt.Errorf("dotnet: unsupported nested plan encoding %q", encoding)
	}
}

func executePlanAtDepth(id string, bindings map[string]any, depth int) ([]byte, error) {
	if depth > maxPlanDepth {
		return nil, fmt.Errorf("dotnet: plan nesting exceeds %d levels", maxPlanDepth)
	}
	planDef, ok := lookupPlan(id)
	if !ok {
		return nil, fmt.Errorf("dotnet: unknown plan id %q", id)
	}
	ctx := newPlanContext(bindings, depth)
	if err := ctx.applyLocals(planDef); err != nil {
		return nil, err
	}
	switch planDef.Kind {
	case "nrbf":
		return ctx.assembleRecords(planDef.Records)
	case "json":
		value, err := ctx.value(planDef.Value)
		if err != nil {
			return nil, err
		}
		return json.Marshal(value)
	case "raw":
		text, err := ctx.stringValue(planDef.Value)
		if err != nil {
			return nil, err
		}
		return []byte(text), nil
	default:
		return nil, fmt.Errorf("dotnet: plan %q has unsupported kind %q", id, planDef.Kind)
	}
}

func (ctx *planContext) stringArgs(raw any) ([]string, error) {
	if raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("dotnet: format args must be an array")
	}
	out := make([]string, len(items))
	for i, item := range items {
		value, err := ctx.stringValue(item)
		if err != nil {
			return nil, err
		}
		out[i] = value
	}
	return out, nil
}

func (ctx *planContext) stringValue(raw any) (string, error) {
	value, err := ctx.value(raw)
	if err != nil {
		return "", err
	}
	switch v := value.(type) {
	case string:
		return v, nil
	case []byte:
		return string(v), nil
	case int:
		return strconv.Itoa(v), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case bool:
		return strconv.FormatBool(v), nil
	case nil:
		return "", nil
	default:
		return "", fmt.Errorf("dotnet: expected string value, got %T", value)
	}
}

func (ctx *planContext) intValue(raw any) (int, error) {
	value, err := ctx.value(raw)
	if err != nil {
		return 0, err
	}
	switch v := value.(type) {
	case int:
		return v, nil
	case int64:
		return int(v), nil
	case float64:
		if v != float64(int64(v)) {
			return 0, fmt.Errorf("dotnet: expected integer, got %v", v)
		}
		return int(v), nil
	case string:
		n, err := strconv.Atoi(v)
		if err != nil {
			return 0, fmt.Errorf("dotnet: expected integer, got %q", v)
		}
		return n, nil
	default:
		return 0, fmt.Errorf("dotnet: expected integer, got %T", value)
	}
}

func lookupIdentifier(table, key string) (string, error) {
	switch table {
	case "class":
		return lookupClass(key), nil
	case "library":
		return lookupLibrary(key), nil
	case "member":
		return lookupMember(key), nil
	case "type_format":
		return lookupTypeFormat(key), nil
	case "value":
		return lookupValue(key), nil
	case "template":
		return lookupTemplate(key), nil
	default:
		return "", fmt.Errorf("dotnet: unsupported identifier table %q", table)
	}
}

func rawHexValue(raw any) (string, error) {
	text, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("dotnet: rawHex requires a hex string")
	}
	decoded, err := hex.DecodeString(text)
	if err != nil {
		return "", fmt.Errorf("dotnet: invalid rawHex %q: %w", text, err)
	}
	return string(decoded), nil
}

func primitiveEnum(name string) (int, error) {
	value, ok := PrimitiveTypeEnum[name]
	if !ok {
		return 0, fmt.Errorf("dotnet: unknown primitive type %q", name)
	}
	return value, nil
}

func (ctx *planContext) primitiveValue(node map[string]any) (Primitive, error) {
	typeName, _ := node["type"].(string)
	raw, ok := node["value"]
	if !ok {
		return nil, fmt.Errorf("dotnet: primitive value is missing value")
	}
	if rawMap, ok := raw.(map[string]any); ok {
		if _, hasHex := rawMap["rawHex"]; hasHex {
			text, err := rawHexValue(rawMap["hex"])
			if err != nil {
				return nil, err
			}
			return PrimitiveByteString(text), nil
		}
	}
	value, err := ctx.intValue(raw)
	if err != nil {
		return nil, err
	}
	switch typeName {
	case "Int16":
		return PrimitiveInt16(value), nil
	case "Int32":
		return PrimitiveInt32(value), nil
	case "Byte", "Boolean", "SByte", "Char":
		return PrimitiveByte(byte(value)), nil
	case "Single":
		return PrimitiveByteString(string([]byte{byte(value)})), nil
	default:
		return nil, fmt.Errorf("dotnet: unsupported primitive value type %q", typeName)
	}
}

func isRecordKind(kind string) bool {
	switch kind {
	case "SerializationHeader", "BinaryLibrary", "ClassWithMembersAndTypes",
		"SystemClassWithMembersAndTypes", "ClassWithId", "BinaryObjectString",
		"MemberReference", "ObjectNull", "ObjectNullMultiple256",
		"MemberPrimitiveTyped", "ArraySinglePrimitive", "ArraySingleString",
		"ArraySingleObject", "BinaryArray", "Raw":
		return true
	default:
		return false
	}
}

func (ctx *planContext) record(node map[string]any) (Record, error) {
	kind, _ := node["kind"].(string)
	switch kind {
	case "SerializationHeader":
		rootID, err := ctx.intValue(node["root_id"])
		if err != nil {
			return nil, err
		}
		headerID, err := ctx.intValue(node["header_id"])
		if err != nil {
			return nil, err
		}
		return SerializationHeaderRecord{RootID: rootID, HeaderID: headerID}, nil

	case "BinaryLibrary":
		id, err := ctx.intValue(node["id"])
		if err != nil {
			return nil, err
		}
		library, err := ctx.stringValue(node["library"])
		if err != nil {
			return nil, err
		}
		record := BinaryLibraryRecord{ID: id, Library: library}
		ctx.libraries[id] = record
		return record, nil

	case "ClassWithMembersAndTypes":
		classInfo, memberTypeInfo, memberValues, err := ctx.classMembers(node)
		if err != nil {
			return nil, err
		}
		libraryID, err := ctx.intValue(node["library_id"])
		if err != nil {
			return nil, err
		}
		return ClassWithMembersAndTypesRecord{
			ClassInfo:      classInfo,
			MemberTypeInfo: memberTypeInfo,
			LibraryID:      libraryID,
			MemberValues:   memberValues,
			BinaryLibrary:  ctx.libraries[libraryID],
		}, nil

	case "SystemClassWithMembersAndTypes":
		classInfo, memberTypeInfo, memberValues, err := ctx.classMembers(node)
		if err != nil {
			return nil, err
		}
		return SystemClassWithMembersAndTypesRecord{
			ClassInfo:      classInfo,
			MemberTypeInfo: memberTypeInfo,
			MemberValues:   memberValues,
		}, nil

	case "ClassWithId":
		objectID, err := ctx.intValue(node["object_id"])
		if err != nil {
			return nil, err
		}
		metadataID, err := ctx.intValue(node["metadata_id"])
		if err != nil {
			return nil, err
		}
		memberValues, err := ctx.valueList(node["member_values"])
		if err != nil {
			return nil, err
		}
		return ClassWithIDRecord{ObjectID: objectID, MetadataID: metadataID, MemberValues: memberValues}, nil

	case "BinaryObjectString":
		objectID, err := ctx.intValue(node["object_id"])
		if err != nil {
			return nil, err
		}
		value, err := ctx.stringValue(node["value"])
		if err != nil {
			return nil, err
		}
		return BinaryObjectString{ObjectID: objectID, Value: value}, nil

	case "MemberReference":
		ref, err := ctx.intValue(node["ref"])
		if err != nil {
			return nil, err
		}
		return MemberReferenceRecord{IDRef: ref}, nil

	case "ObjectNull":
		return ObjectNullRecord{}, nil

	case "ObjectNullMultiple256":
		count, err := ctx.intValue(node["count"])
		if err != nil {
			return nil, err
		}
		return ObjectNullMultiple256Record{NullCount: count}, nil

	case "MemberPrimitiveTyped":
		typeName, _ := node["primitive"].(string)
		typeEnum, err := primitiveEnum(typeName)
		if err != nil {
			return nil, err
		}
		primitive, err := ctx.primitiveValue(map[string]any{"type": typeName, "value": node["value"]})
		if err != nil {
			return nil, err
		}
		return MemberPrimitiveTypedRecord{PrimitiveTypeEnum: typeEnum, Value: primitive}, nil

	case "ArraySinglePrimitive":
		objectID, err := ctx.intValue(node["object_id"])
		if err != nil {
			return nil, err
		}
		members, err := ctx.stringValue(node["members"])
		if err != nil {
			return nil, err
		}
		count := len(members)
		if rawCount, ok := node["count"]; ok {
			count, err = ctx.intValue(rawCount)
			if err != nil {
				return nil, err
			}
		}
		typeName, _ := node["primitive"].(string)
		typeEnum, err := primitiveEnum(typeName)
		if err != nil {
			return nil, err
		}
		return ArraySinglePrimitiveRecord{
			PrimitiveTypeEnum: typeEnum,
			ArrayInfo:         ArrayInfo{ObjectID: objectID, MemberCount: count},
			Members:           members,
		}, nil

	case "ArraySingleString":
		return ctx.arrayRecord(node, "string")
	case "ArraySingleObject":
		return ctx.arrayRecord(node, "object")

	case "BinaryArray":
		objectID, err := ctx.intValue(node["object_id"])
		if err != nil {
			return nil, err
		}
		arrayType, err := ctx.intValue(node["array_type"])
		if err != nil {
			return nil, err
		}
		rank, err := ctx.intValue(node["rank"])
		if err != nil {
			return nil, err
		}
		lengths, err := ctx.intList(node["lengths"])
		if err != nil {
			return nil, err
		}
		var lowerBounds []int
		if rawBounds, ok := node["lower_bounds"]; ok {
			lowerBounds, err = ctx.intList(rawBounds)
			if err != nil {
				return nil, err
			}
		}
		typeName, _ := node["type"].(string)
		typeEnum, ok := BinaryTypeEnumerationMap[typeName]
		if !ok {
			return nil, fmt.Errorf("dotnet: unknown binary array type %q", typeName)
		}
		additional, err := ctx.valueList(node["additional"])
		if err != nil {
			return nil, err
		}
		return BinaryArrayRecord{
			ObjectID:            objectID,
			BinaryArrayTypeEnum: arrayType,
			Rank:                rank,
			Lengths:             lengths,
			LowerBounds:         lowerBounds,
			TypeEnum:            typeEnum,
			AdditionalTypeInfo:  additional,
		}, nil

	case "Raw":
		value, err := rawHexValue(node["hex"])
		if err != nil {
			return nil, err
		}
		return rawRecord(value), nil

	default:
		return nil, fmt.Errorf("dotnet: unsupported record kind %q", kind)
	}
}

func (ctx *planContext) classMembers(node map[string]any) (ClassInfo, MemberTypeInfo, []any, error) {
	classID, err := ctx.intValue(node["class_id"])
	if err != nil {
		return ClassInfo{}, MemberTypeInfo{}, nil, err
	}
	name, err := ctx.stringValue(node["name"])
	if err != nil {
		return ClassInfo{}, MemberTypeInfo{}, nil, err
	}
	memberNames, err := ctx.stringList(node["member_names"])
	if err != nil {
		return ClassInfo{}, MemberTypeInfo{}, nil, err
	}
	memberTypes, err := ctx.stringList(node["member_types"])
	if err != nil {
		return ClassInfo{}, MemberTypeInfo{}, nil, err
	}
	additional, err := ctx.valueList(node["additional"])
	if err != nil {
		return ClassInfo{}, MemberTypeInfo{}, nil, err
	}
	memberValues, err := ctx.valueList(node["member_values"])
	if err != nil {
		return ClassInfo{}, MemberTypeInfo{}, nil, err
	}
	memberTypeInfo, err := getMemberTypeInfo(memberTypes, memberNames, additional)
	if err != nil {
		return ClassInfo{}, MemberTypeInfo{}, nil, err
	}
	classInfo := ClassInfo{
		ObjectID:    classID,
		Name:        name,
		MemberCount: len(memberNames),
		MemberNames: memberNames,
	}
	return classInfo, memberTypeInfo, memberValues, nil
}

func (ctx *planContext) arrayRecord(node map[string]any, kind string) (Record, error) {
	objectID, err := ctx.intValue(node["object_id"])
	if err != nil {
		return nil, err
	}
	members, err := ctx.valueList(node["members"])
	if err != nil {
		return nil, err
	}
	count := len(members)
	if rawCount, ok := node["count"]; ok {
		count, err = ctx.intValue(rawCount)
		if err != nil {
			return nil, err
		}
	}
	info := ArrayInfo{ObjectID: objectID, MemberCount: count}
	if kind == "string" {
		return ArraySingleStringRecord{ArrayInfo: info, Members: members}, nil
	}
	return ArraySingleObjectRecord{ArrayInfo: info, Members: members}, nil
}

func (ctx *planContext) stringList(raw any) ([]string, error) {
	items, ok := raw.([]any)
	if !ok {
		if raw == nil {
			return nil, nil
		}
		return nil, fmt.Errorf("dotnet: expected string array, got %T", raw)
	}
	out := make([]string, len(items))
	for i, item := range items {
		value, err := ctx.stringValue(item)
		if err != nil {
			return nil, err
		}
		out[i] = value
	}
	return out, nil
}

func (ctx *planContext) intList(raw any) ([]int, error) {
	items, ok := raw.([]any)
	if !ok {
		if raw == nil {
			return nil, nil
		}
		return nil, fmt.Errorf("dotnet: expected integer array, got %T", raw)
	}
	out := make([]int, len(items))
	for i, item := range items {
		value, err := ctx.intValue(item)
		if err != nil {
			return nil, err
		}
		out[i] = value
	}
	return out, nil
}

func (ctx *planContext) valueList(raw any) ([]any, error) {
	items, ok := raw.([]any)
	if !ok {
		if raw == nil {
			return nil, nil
		}
		return nil, fmt.Errorf("dotnet: expected value array, got %T", raw)
	}
	out := make([]any, len(items))
	for i, item := range items {
		value, err := ctx.value(item)
		if err != nil {
			return nil, err
		}
		out[i] = value
	}
	return out, nil
}

// rawRecord is a fixed protocol blob. Plans may only use it for protocol
// constants, never for a whole chain.
type rawRecord string

func (r rawRecord) GetRecordType() int { return RecordTypeEnumMap["MessageEnd"] }

func (r rawRecord) ToRecordBin() (string, error) { return string(r), nil }

func (r rawRecord) ToXML(_ ClassInfo, _ MemberTypeInfo, _ BinaryLibraryRecord, _ int, _ string) (MemberNode, error) {
	return MemberNode{}, fmt.Errorf("dotnet: ToXML for raw record not implemented")
}
