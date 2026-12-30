package structrecover

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// stringFunctions take a C string in one of their first two arguments. The
// field that produced the argument is a character pointer, and a field that is
// directly addressed is a character array.
var stringFunctions = map[string][]int{
	"strlen":      {0},
	"strcmp":      {0, 1},
	"strncmp":     {0, 1},
	"strcasecmp":  {0, 1},
	"strncasecmp": {0, 1},
	"strcpy":      {0, 1},
	"strncpy":     {0, 1},
	"strcat":      {0, 1},
	"strncat":     {0, 1},
	"strdup":      {0},
	"strndup":     {0},
	"strchr":      {0},
	"strrchr":     {0},
	"strstr":      {0, 1},
	"strcasestr":  {0, 1},
	"strtok":      {0, 1},
	"strtok_r":    {0, 1},
	"strspn":      {0, 1},
	"strcspn":     {0, 1},
	"strpbrk":     {0, 1},
	"memcmp":      {0, 1},
	"bcmp":        {0, 1},
	"puts":        {0},
	"fputs":       {0},
	"perror":      {0},
	"printf":      {0},
	"fprintf":     {1},
	"sprintf":     {1},
	"snprintf":    {2},
	"vprintf":     {0},
	"vfprintf":    {1},
	"vsprintf":    {1},
	"vsnprintf":   {2},
	"scanf":       {0},
	"fscanf":      {1},
	"sscanf":      {0, 1},
	"atoi":        {0},
	"atol":        {0},
	"atoll":       {0},
	"strtol":      {0},
	"strtoul":     {0},
	"strtoll":     {0},
	"strtoull":    {0},
	"strtod":      {0},
	"strtof":      {0},
	"getenv":      {0},
	"fopen":       {0, 1},
	"open":        {0},
	"access":      {0},
	"stat":        {0},
}

// collectStringUses records which pointer values and fields are used as text,
// and which fields are used as indirect call targets.
func (r *recovery) collectStringUses() {
	r.program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		if fn == nil {
			return true
		}
		for _, blockID := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instID := range block.Insts {
				instruction, ok := fn.GetInstructionById(instID)
				if !ok || instruction == nil {
					continue
				}
				call, ok := ssa.ToCall(instruction)
				if !ok || call == nil {
					continue
				}
				if call.Method > 0 {
					r.markFunctionField(call.Method, 0)
				}
				callee, ok := fn.GetValueById(call.Method)
				if !ok || callee == nil {
					continue
				}
				function, ok := callee.(*ssa.Function)
				if !ok || function == nil {
					continue
				}
				name := strings.ToLower(function.GetName())
				if index := strings.LastIndex(name, "."); index >= 0 {
					name = name[index+1:]
				}
				args, ok := stringFunctions[name]
				if !ok {
					continue
				}
				for _, index := range args {
					if index >= len(call.Args) {
						continue
					}
					r.markString(call.Args[index], 0)
				}
			}
		}
		return true
	})
}

func (r *recovery) isAbsoluteBase(base int64) bool {
	if base < 0 {
		return true
	}
	_, value := r.valueOf(base)
	if value == nil {
		return false
	}
	_, ok := ssa.ToConstInst(value)
	return ok
}

func (r *recovery) markFunctionField(id int64, depth int) {
	if id == 0 || depth > 4 {
		return
	}
	if ref, ok := r.siteField[id]; ok {
		// A single-field absolute global slot (such as ELF _init's
		// `__gmon_start__@GOTPCREL`) is a scalar global function pointer, not
		// a struct; marking it as a pointer field creates a bogus 1-field
		// `struct recovered_0x8` in every ELF binary.
		if r.isAbsoluteBase(ref.base) && ref.offset == 0 {
			if ev := r.objects[ref.base]; ev == nil || len(ev.fields) <= 1 {
				return
			}
		}
		r.functionFields[ref] = true
		// A function pointer is a pointer even when the only
		// use is the indirect call.
		r.bases[id] = true
		return
	}
	_, value := r.valueOf(id)
	if value == nil {
		return
	}
	if cast, ok := ssa.ToTypeCast(value); ok {
		r.markFunctionField(cast.Value, depth+1)
	}
}

func (r *recovery) markString(id int64, depth int) {
	if id == 0 || depth > 4 {
		return
	}
	if _, ok := r.siteField[id]; ok {
		r.stringValues[id] = true
		// A string pointer is a pointer even when the program never
		// dereferences it.
		r.bases[id] = true
	}
	// A cast of a string pointer is still a string argument.
	if _, value := r.valueOf(id); value != nil {
		if _, isCast := ssa.ToTypeCast(value); isCast {
			r.stringValues[id] = true
		}
	}
	if ref, ok := r.siteField[id]; ok {
		// The field that produced the value is the character pointer, even
		// when the value itself resolves to its own object.
		r.stringAddrs[ref] = true
	} else if addr, ok := r.resolveID(id, 0); ok && addr.offset >= 0 {
		r.stringAddrs[fieldRef{base: addr.base, offset: addr.offset}] = true
	}
	_, value := r.valueOf(id)
	if value == nil {
		return
	}
	if cast, ok := ssa.ToTypeCast(value); ok {
		r.markString(cast.Value, depth+1)
	}
}

// refineFieldTypes classifies pointer fields and byte arrays after the layouts
// are merged. It runs on the final layouts so a field's pointer target names
// the merged type.
func (r *recovery) refineFieldTypes(layouts []*Struct) {
	for _, layout := range layouts {
		if layout == nil || len(layout.Members) == 0 {
			continue
		}
		base := layout.Members[0]
		for index := range layout.Fields {
			field := &layout.Fields[index]
			switch field.Kind {
			case KindPointer:
				if r.stringValues[field.PointerTo] {
					field.CharPointer = true
				}
				if hasMemberFieldRef(r.functionFields, layout.Members, field.Offset) {
					field.FunctionPointer = true
				}
				field.PointerDepth = r.pointerDepth(base, layout, field, 1)
				if field.PointerDepth >= 2 && r.chainIsString(field.PointerTo) {
					field.CharPointer = true
				}
			case KindArray:
				if field.Size == 1 && field.Count >= 2 {
					if hasMemberFieldRef(r.stringAddrs, layout.Members, field.Offset) {
						field.Char = true
					}
				}
			}
		}
	}
}

func hasMemberFieldRef(refs map[fieldRef]bool, members []int64, offset int64) bool {
	for _, member := range members {
		if refs[fieldRef{base: member, offset: offset}] {
			return true
		}
	}
	return false
}

// chainIsString reports whether a pointer target chain reaches a value used
// as a C string. This names a char** field when the element load is a string.
func (r *recovery) chainIsString(target int64) bool {
	for depth := 0; depth < 4 && target != 0; depth++ {
		if r.stringValues[target] {
			return true
		}
		root := r.uf.find(target)
		evidence := r.objects[root]
		if evidence == nil {
			return false
		}
		first := evidence.fields[0]
		if first == nil || !first.pointer || first.size != r.options.PointerSize {
			return false
		}
		next, ok := r.pointerTarget[fieldRef{base: root, offset: 0}]
		if !ok {
			return false
		}
		target = next
	}
	return false
}

// pointerDepth follows the pointer target chain. A recursive type keeps depth
// one even though its first field is a pointer back to the same layout.
func (r *recovery) pointerDepth(base int64, layout *Struct, field *Field, depth int) int {
	if depth >= 4 {
		return depth
	}
	target := field.PointerTo
	if target == 0 {
		return 1
	}
	root := r.uf.find(target)
	if root == base {
		return depth
	}
	evidence := r.objects[root]
	if evidence == nil {
		return depth
	}
	first := evidence.fields[0]
	if first == nil || !first.pointer || first.size != r.options.PointerSize {
		return depth
	}
	if next, ok := r.pointerTarget[fieldRef{base: root, offset: 0}]; ok {
		return r.pointerDepth(root, layout, &Field{PointerTo: next}, depth+1)
	}
	return depth + 1
}

// detectFlavors names standard-library layouts from the source language hint.
// The layout itself is never changed; only the name and the default member
// names become clearer.
func (r *recovery) detectFlavors(layouts []*Struct) {
	language := strings.ToLower(r.options.Language)
	for _, layout := range layouts {
		if layout == nil || len(layout.Fields) < 2 {
			continue
		}
		// A C struct copy has no member table: its machine words are not a PHP
		// string header, even when the offsets line up.
		vector := false
		for _, field := range layout.Fields {
			if field.vector {
				vector = true
				break
			}
		}
		// A class view is a C++ object; its first four words are not a PHP
		// string header, even when the offsets line up. Require PHP/Zend
		// provenance so arbitrary C structs are never truncated to zend_string.
		if layout.class == "" && !vector && r.hasZendProvenance() && normalizeZendString(layout, r.options.PointerSize) {
			continue
		}
		words := layout.Fields
		allWords := true
		for index, field := range words {
			if field.Offset != int64(index)*r.options.PointerSize || field.Size != r.options.PointerSize {
				allWords = false
				break
			}
		}
		if words[0].Kind != KindPointer {
			continue
		}
		if (language == "cpp" || language == "c++") && len(words) >= 2 {
			layout.Flavor = "cpp-object"
			continue
		}
		if !allWords {
			continue
		}
		switch {
		case (language == "golang" || language == "go") && len(words) == 3:
			layout.Flavor = "go-slice"
		case (language == "golang" || language == "go") && len(words) == 2 && words[1].Kind != KindPointer:
			layout.Flavor = "go-string"
			words[0].CharPointer = true
		case (language == "golang" || language == "go") && len(words) == 2:
			layout.Flavor = "go-interface"
		case language == "rust" && len(words) == 3:
			layout.Flavor = "rust-vec"
		case language == "rust" && len(words) == 2 && words[1].Kind != KindPointer:
			layout.Flavor = "rust-str"
			words[0].CharPointer = true
		}
	}
}

// normalizeZendString recognizes the PHP zend_string header. Different
// compilers write the refcount and flags as two four-byte stores, and one
// inlined access path addresses len through a byte-displaced pointer. The ABI
// layout is nevertheless fixed: gc at 0, h at 8, len at 16 and the flexible
// value array at 24. The function only accepts shapes that contain the header
// prefix; an arbitrary two-field object is left untouched.
func normalizeZendString(layout *Struct, pointerSize int64) bool {
	if layout == nil || pointerSize != 8 || len(layout.Fields) < 2 {
		return false
	}
	byOffset := make(map[int64]Field, len(layout.Fields))
	for _, field := range layout.Fields {
		byOffset[field.Offset] = field
	}
	gc, hasGC := byOffset[0]
	four, hasFour := byOffset[4]
	hash, hasHash := byOffset[8]
	length, hasLength := byOffset[16]
	displaced, hasDisplaced := byOffset[17]
	// A missing gc field is acceptable only when the allocator initialized
	// the object before this function's first observation.
	// A zend_string hash is an integer. An indexed buffer pointer at
	// the same offset must not acquire a synthetic trailing character.
	if !hasHash || hash.Size != 8 || hash.Kind == KindPointer {
		return false
	}
	headerShifted := hasDisplaced && displaced.Size == 8 && !hasLength
	if !hasLength && !headerShifted {
		return false
	}
	if hasLength && length.Size != 8 {
		return false
	}
	if hasGC && gc.Kind == KindPointer {
		return false
	}
	if hasGC && gc.Size != 8 && !(hasFour && four.Size == 4) {
		return false
	}
	refcount := Field{Offset: 0, Size: 8, Kind: KindInt}
	switch {
	case hasGC && gc.Size == 8 && gc.Kind != KindPointer:
		refcount.Read, refcount.Write, refcount.Hits = gc.Read, gc.Write, gc.Hits
	case hasFour && four.Size == 4:
		refcount.Read = four.Read
		refcount.Write = four.Write
		refcount.Hits = four.Hits
		if hasGC {
			refcount.Read = refcount.Read || gc.Read
			refcount.Write = refcount.Write || gc.Write
			refcount.Hits += gc.Hits
		}
	}
	lengthOffset := int64(16)
	if headerShifted {
		lengthOffset = 17
		length = displaced
	}
	value := Field{Offset: 24, Size: 1, Kind: KindUInt, Read: length.Read, Write: length.Write, Hits: length.Hits}
	layout.Fields = []Field{refcount, hash, Field{Offset: lengthOffset, Size: 8, Kind: KindInt, Read: length.Read, Write: length.Write, Hits: length.Hits}, value}
	if headerShifted {
		layout.Fields[2].Offset = 16
	}
	layout.Size = 32
	layout.Flavor = "zend-string"
	return true
}
