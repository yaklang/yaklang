package structrecover

import "sort"

// refine applies the probabilistic/constraint pass. It folds runs of equally
// spaced accesses into array fields, links pointer fields to the aggregate they
// address, and marks overlapping layouts as unions.
func refine(structs []*Struct, pointerSize int64, stop func() bool) {
	byMember := make(map[int64]*Struct)
	for _, candidate := range structs {
		for _, member := range candidate.Members {
			byMember[member] = candidate
		}
	}
	for _, candidate := range structs {
		if stop != nil && stop() {
			return
		}
		// A C++ class instance is an object, not an array base. Its sparse
		// offsets come from different methods, so a stride found across them
		// is a coincidence.
		// An interior-only view observed in a method body is a partial object:
		// keep its observed offsets instead of trimming them into an array base.
		partial := candidate.methodClass != "" && !candidate.Interior && len(candidate.Fields) > 0 && candidate.Fields[0].Offset > 0
		// A C struct copy is a run of machine words with no member table. Keep
		// the words separate: folding them into an array hides the members a
		// known ABI layout (struct stat) declares, and the normalization drops
		// the vector words before it matches.
		hasVector := false
		for _, field := range candidate.Fields {
			if field.vector {
				hasVector = true
				break
			}
		}
		elemStride := int64(0)
		if candidate.class == "" && !candidate.Fragment && !partial && !hasVector {
			if candidate.inductionStride > 0 {
				candidate.Fields, elemStride = trimUnrolledInduction(candidate.Fields, candidate.inductionStride, pointerSize)
			}
			candidate.Fields = trimArrayBase(candidate.Fields, pointerSize, stop)
		}
		if !hasVector {
			candidate.Fields = splitOverlaps(candidate.Fields)
		}
		// Folding a run into an array hides the member boundaries a class
		// layout proves: three members of one width are three members, not an
		// array, even when their offsets are adjacent. A fragment keeps its
		// observed offsets for the same reason.
		if candidate.class == "" && !candidate.Fragment && !partial && !hasVector {
			candidate.Fields = foldArrays(candidate.Fields)
		}
		if !hasVector {
			candidate.Fields = splitTrailingByteArrays(candidate.Fields)
			candidate.Fields = splitByteRuns(candidate.Fields)
		}
		candidate.Union = candidate.Union || overlapping(candidate.Fields) || len(candidate.UnionMembers) > 0
		for index := range candidate.Fields {
			field := &candidate.Fields[index]
			if field.Kind != KindPointer || field.PointerTo == 0 {
				continue
			}
			target := byMember[field.PointerTo]
			if target == nil {
				continue
			}
			if target.Signature() == candidate.Signature() {
				candidate.Recursive = true
			}
		}
		candidate.Size = 0
		for _, field := range candidate.Fields {
			if field.End() > candidate.Size {
				candidate.Size = field.End()
			}
		}
		if elemStride > candidate.Size && elemStride <= candidate.Size+pointerSize && pointerSize > 0 && elemStride%pointerSize == 0 {
			candidate.Size = elemStride
		}
		_ = pointerSize
	}
}

// splitOverlaps cuts a wide field when a narrower access starts inside it.
// A compiler may read two adjacent integers with one eight-byte load and then
// write one of them with a four-byte store; the finer access proves the field
// boundary.
func splitOverlaps(fields []Field) []Field {
	for pass := 0; pass < 8; pass++ {
		changed := false
		for outer := 0; outer < len(fields) && !changed; outer++ {
			wide := fields[outer]
			if wide.Kind == KindArray || wide.Size <= 1 {
				continue
			}
			for inner := 0; inner < len(fields); inner++ {
				other := fields[inner]
				if inner == outer || other.Offset <= wide.Offset || other.Offset >= wide.End() {
					continue
				}
				if other.Size > wide.Size || other.Size <= 0 || wide.Size%other.Size != 0 {
					continue
				}
				if other.Size == wide.Size {
					// Two equally wide accesses overlap by a few bytes. Keep
					// the later one only where the first one ends; the next
					// pass splits the wide field at that boundary.
					if other.Offset <= wide.Offset || other.End() <= wide.End() {
						continue
					}
					other.Offset = wide.End()
					other.Size = other.End() - other.Offset
					fields[inner] = other
					changed = true
					break
				}
				if (other.Offset-wide.Offset)%other.Size != 0 {
					continue
				}
				var replacement []Field
				for offset := wide.Offset; offset < wide.End(); offset += other.Size {
					chunk := wide
					chunk.Offset = offset
					chunk.Size = other.Size
					chunk.Kind = KindInt
					chunk.PointerTo = 0
					chunk.Stride = 0
					chunk.Count = 0
					chunk.Hits = 0
					chunk.Read = wide.Read
					chunk.Write = wide.Write
					replacement = append(replacement, chunk)
				}
				fields = append(fields[:outer], fields[outer+1:]...)
				fields = append(fields, replacement...)
				fields = mergeFields(fields)
				changed = true
				break
			}
		}
		if !changed {
			break
		}
	}
	sort.SliceStable(fields, func(i, j int) bool { return fields[i].Offset < fields[j].Offset })
	return fields
}

func mergeFields(fields []Field) []Field {
	byOffset := make(map[int64]int, len(fields))
	var result []Field
	for _, field := range fields {
		position, ok := byOffset[field.Offset]
		if !ok || result[position].Size != field.Size {
			byOffset[field.Offset] = len(result)
			result = append(result, field)
			continue
		}
		existing := &result[position]
		if existing.Hits == 0 {
			existing.Hits = field.Hits
		}
		existing.Read = existing.Read || field.Read
		existing.Write = existing.Write || field.Write
		existing.Hits += field.Hits
		if field.Kind == KindPointer && existing.Kind != KindPointer {
			existing.Kind = KindPointer
			existing.PointerTo = field.PointerTo
		}
		if field.Kind == KindArray && existing.Kind != KindArray {
			existing.Kind = KindArray
			existing.Stride = field.Stride
			existing.Count = field.Count
		}
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Offset < result[j].Offset })
	return result
}

// foldArrays replaces a run of three or more equally sized fields with one
// array field. A run is the strongest static hint available without type
// information: the same stride repeats at consecutive offsets.
func foldArrays(fields []Field) []Field {
	if len(fields) < 3 {
		return fields
	}
	result := make([]Field, 0, len(fields))
	for index := 0; index < len(fields); {
		start := fields[index]
		stride := start.Size
		if stride <= 0 || start.Kind == KindPointer {
			result = append(result, start)
			index++
			continue
		}
		end := index + 1
		hits := start.Hits
		read, write := start.Read, start.Write
		for end < len(fields) {
			next := fields[end]
			if next.Offset != fields[end-1].Offset+stride || next.Size != stride || next.Kind == KindPointer || next.Kind == KindArray {
				break
			}
			hits += next.Hits
			read = read || next.Read
			write = write || next.Write
			end++
		}
		if end-index < 3 {
			result = append(result, start)
			index++
			continue
		}
		array := Field{
			Offset:     start.Offset,
			Size:       stride,
			Kind:       KindArray,
			Stride:     stride,
			Count:      int64(end - index),
			Read:       read,
			Write:      write,
			Hits:       hits,
			Confidence: start.Confidence,
		}
		result = append(result, array)
		index = end
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Offset < result[j].Offset })
	return result
}

// overlapping reports whether any two fields share bytes.
func overlapping(fields []Field) bool {
	for index := 1; index < len(fields); index++ {
		if fields[index].Offset < fields[index-1].End() {
			return true
		}
	}
	return false
}

// trimUnrolledInduction folds an unrolled array-of-structs loop back to one
// element when a biased induction phi advances by a multiple of the element
// stride (for example, 2x unrolling with stride 32 over a 16-byte struct).
// It also returns the inferred element stride so trailing alignment padding is
// preserved on the element size.
func trimUnrolledInduction(fields []Field, stride, pointerSize int64) ([]Field, int64) {
	if len(fields) < 2 || stride <= 0 || pointerSize <= 0 {
		return fields, 0
	}
	byOffset := make(map[int64]Field, len(fields))
	var maxEnd int64
	for _, field := range fields {
		byOffset[field.Offset] = field
		if field.End() > maxEnd {
			maxEnd = field.End()
		}
	}
	for _, factor := range []int64{4, 2} {
		if stride%factor != 0 {
			continue
		}
		elem := stride / factor
		if elem < pointerSize {
			continue
		}
		repeated := false
		matched := true
		for _, field := range fields {
			if field.Offset < elem {
				continue
			}
			repeated = true
			base, ok := byOffset[field.Offset%elem]
			if !ok || base.Size != field.Size {
				matched = false
				break
			}
		}
		if !repeated || !matched {
			continue
		}
		var kept []Field
		for _, field := range fields {
			if field.Offset < elem {
				kept = append(kept, field)
			}
		}
		if len(kept) >= 2 {
			return kept, elem
		}
	}
	if maxEnd <= stride {
		return fields, stride
	}
	return fields, 0
}

// trimArrayBase recognizes an array base whose later fields repeat the first
// element at a fixed stride. PHP's arData array and the Bucket it points at
// share a prefix; keeping the element prefix removes the later elements from
// the element type. A stride below three pointers is too small to distinguish
// an array element from a normal member.
func trimArrayBase(fields []Field, pointerSize int64, stops ...func() bool) []Field {
	var stop func() bool
	if len(stops) > 0 {
		stop = stops[0]
	}
	if len(fields) < 3 || pointerSize <= 0 {
		return fields
	}
	byOffset := make(map[int64]Field, len(fields))
	var maxOffset int64
	for _, field := range fields {
		byOffset[field.Offset] = field
		if field.End() > maxOffset {
			maxOffset = field.End()
		}
	}
	var best int64
	// A dense layout is a normal structure, not an array base with skipped
	// elements. Only sparse access maps reach the stride search.
	if int64(len(fields))*pointerSize >= maxOffset {
		return fields
	}
	// Deduplicate by offset (matching byOffset semantics) and evaluate only
	// strides that actually occur as differences between observed fields.
	// Stepping stride from pointerSize*3 to maxOffset/2 by pointerSize is
	// pseudo-polynomial in the offset magnitude and blows up on sparse objects
	// with large displacements (e.g. PE64 image-base offsets).
	type offsetEntry struct {
		offset int64
		size   int64
	}
	entries := make([]offsetEntry, 0, len(byOffset))
	for offset, field := range byOffset {
		entries = append(entries, offsetEntry{offset: offset, size: field.Size})
	}
	if len(entries) > 4096 {
		return fields
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].offset < entries[j].offset })
	minStride := pointerSize * 3
	maxStride := maxOffset / 2
	// strideState holds repeat count (>0) or -1 when any matching pair has a
	// different field size (which invalidates that stride).
	strideState := make(map[int64]int)
	steps := 0
	for i := 0; i < len(entries); i++ {
		base := entries[i]
		for j := i + 1; j < len(entries); j++ {
			steps++
			if steps&255 == 0 && stop != nil && stop() {
				return fields
			}
			stride := entries[j].offset - base.offset
			if stride < minStride {
				continue
			}
			if stride > maxStride {
				break
			}
			if stride%pointerSize != 0 {
				continue
			}
			cur := strideState[stride]
			if cur < 0 {
				continue
			}
			if entries[j].size != base.size {
				strideState[stride] = -1
			} else {
				strideState[stride] = cur + 1
			}
		}
	}
	for stride, count := range strideState {
		if count >= 2 && stride > best {
			best = stride
		}
	}
	if best == 0 {
		return fields
	}
	var kept []Field
	for _, field := range fields {
		if field.Offset < best {
			kept = append(kept, field)
		}
	}
	if len(kept) < 2 {
		return fields
	}
	return kept
}

// splitByteRuns cuts a two-byte load back into two byte fields when the same
// two-byte-then-one-byte pattern repeats at a three-byte stride. A color table
// of packed RGB bytes is read that way by some optimizers: the first two bytes
// of each entry arrive as one 16-bit load, the third as an 8-bit load. The
// addresses are already right; only the field width is too wide.
func splitByteRuns(fields []Field) []Field {
	if len(fields) < 4 {
		return fields
	}
	byOffset := make(map[int64]Field, len(fields))
	for _, field := range fields {
		byOffset[field.Offset] = field
	}
	var splitOffsets []int64
	for offset, field := range byOffset {
		if field.Size != 2 {
			continue
		}
		next, ok := byOffset[offset+2]
		if !ok || next.Size != 1 {
			continue
		}
		// Require a second identical pair. One pair can be an ordinary
		// 16-bit field followed by a byte field; a repeated run is a packed
		// three-byte element.
		following, ok := byOffset[offset+3]
		forward := ok && following.Size == 2
		if forward {
			trailing, ok := byOffset[offset+5]
			forward = ok && trailing.Size == 1
		}
		previous, ok := byOffset[offset-3]
		backward := ok && previous.Size == 2
		if backward {
			before, ok := byOffset[offset-1]
			backward = ok && before.Size == 1
		}
		if !forward && !backward {
			continue
		}
		splitOffsets = append(splitOffsets, offset)
	}
	if len(splitOffsets) == 0 {
		return fields
	}
	split := make(map[int64]bool, len(splitOffsets))
	for _, offset := range splitOffsets {
		split[offset] = true
	}
	result := make([]Field, 0, len(fields)+len(splitOffsets))
	for _, field := range fields {
		if !split[field.Offset] {
			result = append(result, field)
			continue
		}
		for byteOffset := field.Offset; byteOffset < field.End(); byteOffset++ {
			chunk := field
			chunk.Offset = byteOffset
			chunk.Size = 1
			chunk.Kind = KindInt
			chunk.Stride = 0
			chunk.Count = 0
			chunk.Hits = 0
			result = append(result, chunk)
		}
	}
	return mergeFields(result)
}

// splitTrailingByteArrays splits a short byte array when another field starts
// exactly at its end. A packed color array followed by a three-byte color can
// otherwise be folded into one array that hides the following members; a real
// char array has Char set and is preserved.
func splitTrailingByteArrays(fields []Field) []Field {
	byOffset := make(map[int64]Field, len(fields))
	for _, field := range fields {
		byOffset[field.Offset] = field
	}
	var result []Field
	for _, field := range fields {
		if field.Kind != KindArray || field.Size != 1 || field.Count < 2 || field.Count > 256 || field.Char {
			result = append(result, field)
			continue
		}
		if _, ok := byOffset[field.End()]; !ok {
			result = append(result, field)
			continue
		}
		for offset := field.Offset; offset < field.End(); offset++ {
			chunk := field
			chunk.Offset = offset
			chunk.Size = 1
			chunk.Kind = KindInt
			chunk.Stride = 0
			chunk.Count = 0
			chunk.Hits = 0
			result = append(result, chunk)
		}
	}
	return mergeFields(result)
}
