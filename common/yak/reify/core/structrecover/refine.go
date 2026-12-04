package structrecover

import "sort"

// refine applies the probabilistic/constraint pass. It folds runs of equally
// spaced accesses into array fields, links pointer fields to the aggregate they
// address, and marks overlapping layouts as unions.
func refine(structs []*Struct, pointerSize int64) {
	byMember := make(map[int64]*Struct)
	for _, candidate := range structs {
		for _, member := range candidate.Members {
			byMember[member] = candidate
		}
	}
	for _, candidate := range structs {
		candidate.Fields = foldArrays(candidate.Fields)
		candidate.Union = candidate.Union || overlapping(candidate.Fields)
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
		_ = pointerSize
	}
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
		if stride <= 0 {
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
