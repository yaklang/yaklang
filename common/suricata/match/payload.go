package match

import (
	"bytes"
	"encoding/base64"
	"maps"
	"math"
	"math/bits"
	"strconv"
	"strings"

	"github.com/pkg/errors"
	"github.com/yaklang/yaklang/common/suricata/data"
	"github.com/yaklang/yaklang/common/suricata/data/modifier"
	"github.com/yaklang/yaklang/common/suricata/data/numrange"
	"github.com/yaklang/yaklang/common/suricata/rule"
	"golang.org/x/exp/slices"
)

const (
	stepFlagNocase uint16 = 1 << iota
	stepFlagNegative
	stepFlagStartsWith
	stepFlagEndsWith
	stepFlagRawBytes
	stepFlagDotPrefix
	stepFlagHasOffset
	stepFlagHasDepth
	stepFlagHasDistance
	stepFlagHasWithin
	stepFlagMatchDataAtAfterContent
	stepFlagMatchDataAtAfterByteOps
	stepFlagPCRERawBytes
)

type payloadStepCold struct {
	offsetVar    string
	depthVar     string
	distanceVar  string
	withinVar    string
	offsetWide   *int
	depthWide    *int
	distanceWide *int
	withinWide   *int
	transforms   []string
	isDataAt     string
	bsizeRange   *numrange.NumRange
	dsizeRange   *numrange.NumRange
	pcre         *pcreStepSpec
	byteOps      []byteOpSpec
	base64Spec   *base64DecodeSpec
}

type payloadStep struct {
	content      []byte
	cold         *payloadStepCold
	offset       int32
	depth        int32
	distance     int32
	within       int32
	modifier     modifier.Modifier
	flags        uint16
	subDirection uint8
}

func storeCompactBound(dst *int32, wide **int, flags *uint16, bit uint16, v *int) {
	if v == nil {
		return
	}
	*flags |= bit
	val := *v
	if val >= math.MinInt32 && val <= math.MaxInt32 {
		*dst = int32(val)
		return
	}
	copied := val
	*wide = &copied
}

func compilePayloadStep(r *rule.ContentRule, mdf modifier.Modifier) (payloadStep, error) {
	if r == nil {
		return payloadStep{modifier: mdf}, nil
	}
	var bsizeRange, dsizeRange *numrange.NumRange
	var err error
	if r.BSize != "" {
		bsizeRange, err = numrange.ParseNumRange(r.BSize)
		if err != nil {
			return payloadStep{}, errors.Wrap(err, "invalid bsize")
		}
	}
	if r.DSize != "" {
		dsizeRange, err = numrange.ParseNumRange(r.DSize)
		if err != nil {
			return payloadStep{}, errors.Wrap(err, "invalid dsize")
		}
	}
	if r.DotPrefix && mdf == modifier.Default {
		return payloadStep{}, errors.New("dotprefix requires a sticky buffer")
	}

	var pcreSpec *pcreStepSpec
	if r.PCREParsed != nil {
		pcreSpec, err = compilePCREStep(r)
		if err != nil {
			return payloadStep{}, err
		}
	}
	byteOps, err := compileByteOps(r)
	if err != nil {
		return payloadStep{}, err
	}
	base64Spec, err := compileBase64Decode(r.Base64Decode)
	if err != nil {
		return payloadStep{}, err
	}

	var flags uint16
	if r.Nocase {
		flags |= stepFlagNocase
	}
	if r.Negative {
		flags |= stepFlagNegative
	}
	if r.StartsWith {
		flags |= stepFlagStartsWith
	}
	if r.EndsWith {
		flags |= stepFlagEndsWith
	}
	if r.RawBytes {
		flags |= stepFlagRawBytes
	}
	if r.DotPrefix {
		flags |= stepFlagDotPrefix
	}
	if pcreSpec != nil && pcreSpec.rawBytes {
		flags |= stepFlagPCRERawBytes
	}
	if r.IsDataAt != "" && (len(r.Content) > 0 || pcreSpec != nil) {
		flags |= stepFlagMatchDataAtAfterContent
	}
	if len(byteOps) > 0 && isVariableIsDataAt(r.IsDataAt) {
		flags |= stepFlagMatchDataAtAfterByteOps
	}

	step := payloadStep{
		content:      r.Content,
		modifier:     mdf,
		flags:        flags,
		subDirection: r.SubDirection,
	}

	var offsetWide, depthWide, distanceWide, withinWide *int
	storeCompactBound(&step.offset, &offsetWide, &step.flags, stepFlagHasOffset, r.Offset)
	storeCompactBound(&step.depth, &depthWide, &step.flags, stepFlagHasDepth, r.Depth)
	storeCompactBound(&step.distance, &distanceWide, &step.flags, stepFlagHasDistance, r.Distance)
	storeCompactBound(&step.within, &withinWide, &step.flags, stepFlagHasWithin, r.Within)

	if bsizeRange != nil || dsizeRange != nil || pcreSpec != nil || len(byteOps) > 0 || base64Spec != nil ||
		len(r.Transforms) > 0 || r.IsDataAt != "" ||
		r.OffsetVar != "" || r.DepthVar != "" || r.DistanceVar != "" || r.WithinVar != "" ||
		offsetWide != nil || depthWide != nil || distanceWide != nil || withinWide != nil {
		var transforms []string
		if len(r.Transforms) > 0 {
			transforms = slices.Clone(r.Transforms)
		}
		step.cold = &payloadStepCold{
			offsetVar:    r.OffsetVar,
			depthVar:     r.DepthVar,
			distanceVar:  r.DistanceVar,
			withinVar:    r.WithinVar,
			offsetWide:   offsetWide,
			depthWide:    depthWide,
			distanceWide: distanceWide,
			withinWide:   withinWide,
			transforms:   transforms,
			isDataAt:     r.IsDataAt,
			bsizeRange:   bsizeRange,
			dsizeRange:   dsizeRange,
			pcre:         pcreSpec,
			byteOps:      byteOps,
			base64Spec:   base64Spec,
		}
	}

	return step, nil
}

func newPayloadMatcher(r *rule.ContentRule, mdf modifier.Modifier) (matchHandler, error) {
	step, err := compilePayloadStep(r, mdf)
	if err != nil {
		return nil, err
	}
	return func(c *matchContext) error {
		return evalPayloadStep(c, &step)
	}, nil
}

func evalPayloadStep(c *matchContext, s *payloadStep) (handlerErr error) {
	rawBytes := s.flags&(stepFlagRawBytes|stepFlagPCRERawBytes) != 0
	mdf := s.modifier
	buffer := c.GetBufferDirected(mdf, s.subDirection)
	if s.flags&stepFlagRawBytes != 0 && c.PK != nil {
		buffer = c.PK.Data()
	}
	if mdf != modifier.Default && !rawBytes && buffer == nil {
		c.Reject()
		return nil
	}
	cold := s.cold
	var transforms []string
	var bsizeRange, dsizeRange *numrange.NumRange
	var pcreSpec *pcreStepSpec
	var byteOps []byteOpSpec
	var base64Spec *base64DecodeSpec
	var isDataAt string
	if cold != nil {
		transforms = cold.transforms
		bsizeRange = cold.bsizeRange
		dsizeRange = cold.dsizeRange
		pcreSpec = cold.pcre
		byteOps = cold.byteOps
		base64Spec = cold.base64Spec
		isDataAt = cold.isDataAt
	}
	buffer = applyBufferTransforms(buffer, transforms, s.flags&stepFlagDotPrefix != 0)
	matchDataAtAfterContent := s.flags&stepFlagMatchDataAtAfterContent != 0
	matchDataAtAfterByteOps := s.flags&stepFlagMatchDataAtAfterByteOps != 0
	if matchDataAtAfterContent || len(byteOps) > 0 || base64Spec != nil {
		defer func() {
			if handlerErr != nil || c.IsRejected() {
				return
			}
			if matchDataAtAfterContent && !matchDataAtAfterByteOps {
				handlerErr = matchIsDataAtOnContext(c, mdf, buffer, isDataAt)
				if handlerErr != nil || c.IsRejected() {
					return
				}
			}
			if len(byteOps) > 0 {
				if err := matchByteOps(c, mdf, buffer, byteOps); err != nil {
					handlerErr = err
					return
				}
				if c.IsRejected() {
					return
				}
			}
			if matchDataAtAfterByteOps {
				if err := matchIsDataAtOnContext(c, mdf, buffer, isDataAt); err != nil {
					handlerErr = err
					return
				}
				if c.IsRejected() {
					return
				}
			}
			if base64Spec != nil {
				handlerErr = c.applyBase64Decode(base64Spec, mdf, buffer)
			}
		}()
	}
	if bsizeRange != nil && !c.Must(bsizeRange.Match(len(buffer))) {
		return nil
	}
	if dsizeRange != nil {
		packetPayload := c.GetBuffer(modifier.Default)
		if c.PK != nil {
			if transportLayer := c.PK.TransportLayer(); transportLayer != nil {
				packetPayload = transportLayer.LayerPayload()
			}
		}
		if !c.Must(dsizeRange.Match(len(packetPayload))) {
			return nil
		}
	}
	if pcreSpec != nil {
		return evalPCREMatch(c, pcreSpec)
	}
	if len(s.content) == 0 {
		if isDataAt == "" || matchDataAtAfterByteOps {
			return nil
		}
		if strings.Contains(isDataAt, ",") {
			return errors.New("standalone isdataat does not support relative")
		}
		return matchIsDataAtOnContext(c, mdf, buffer, isDataAt)
	}

	offset, depth, distance, within, hasOffset, hasDepth, hasDistance, hasWithin, ok := resolveStepBounds(c, s)
	if !ok {
		c.Reject()
		return nil
	}
	jumpPosition, hasJump := c.takeJumpCursor(mdf)
	useJump := hasJump && !hasOffset && !hasDistance

	negate := s.flags&stepFlagNegative != 0
	if negate {
		defer func() {
			if negate {
				c.rejected = !c.rejected
			}
		}()
	}

	nocase := s.flags&stepFlagNocase != 0
	startsWith := s.flags&stepFlagStartsWith != 0
	endsWith := s.flags&stepFlagEndsWith != 0

	if startsWith || endsWith {
		position := 0
		if startsWith {
			if useJump {
				position = jumpPosition
			}
		} else {
			position = len(buffer) - len(s.content)
			if hasDepth {
				position = depth - len(s.content)
			}
		}
		inBounds := position >= 0 && position <= len(buffer)-len(s.content) && (!useJump || position >= jumpPosition)
		if endsWith && hasOffset && position < offset {
			inBounds = false
		}
		if !c.Must(inBounds) {
			return nil
		}
		value := buffer[position : position+len(s.content)]
		matches := bytes.Equal(value, s.content)
		if nocase {
			matches = equalFoldASCII(value, s.content)
		}
		if c.Must(matches) {
			recordStepContentMatches(c, mdf, distance, hasDistance, within, hasWithin, &negate, []data.Matched{{Pos: position, Len: len(s.content)}})
		}
		return nil
	}

	left, right := 0, len(buffer)
	if hasOffset {
		left = offset
	}
	if !c.Must(left >= 0 && left <= right) {
		return nil
	}
	if hasDepth {
		right = left + min(depth, right-left)
	}
	if useJump {
		left = max(left, jumpPosition)
	}
	if !c.Must(left <= right) {
		return nil
	}
	scanLeft, scanRight := left, right
	if hasDistance || hasWithin {
		anchors, exists := c.GetPrevMatched(mdf)
		if !exists || len(anchors) == 0 {
			anchors = c.bufferStart[:]
		}
		var start int64
		if hasDistance {
			start = int64(distance)
		}
		if lo := int64(anchors[0].End()) + start; lo > int64(scanLeft) {
			if lo > int64(right) {
				scanLeft = right + 1
			} else {
				scanLeft = int(lo)
			}
		}
		if hasWithin {
			hi := int64(anchors[len(anchors)-1].End()) + start + int64(within)
			if hi < int64(left) {
				scanRight = left - 1
			} else if hi < int64(scanRight) {
				scanRight = int(hi)
			}
		}
	}
	var indexes []data.Matched
	if scanRight-scanLeft >= len(s.content) && scanLeft >= left && scanRight <= right {
		slot, scratch := c.acquireHitScratch()
		indexes = bytesIndexAllInto(scratch, buffer[scanLeft:scanRight], s.content, nocase)
		*slot = indexes
	}
	if !c.Must(len(indexes) > 0) {
		return nil
	}
	for i := range indexes {
		indexes[i].Pos += scanLeft
	}

	recordStepContentMatches(c, mdf, distance, hasDistance, within, hasWithin, &negate, indexes)
	return nil
}

func recordStepContentMatches(c *matchContext, mdf modifier.Modifier, distance int, hasDistance bool, within int, hasWithin bool, negate *bool, indexes []data.Matched) {
	if hasDistance || hasWithin {
		anchors, exists := c.GetPrevMatched(mdf)
		if !exists || len(anchors) == 0 {
			anchors = c.bufferStart[:]
		}
		start := 0
		if hasDistance {
			start = distance
		}
		end := math.MaxInt
		if hasWithin && start <= math.MaxInt-within {
			end = start + within
		}
		matches, evidence := filterRelativeContentRange(indexes, anchors, c.prevEvidence, start, end, *negate)
		*negate = false
		if c.Must(len(matches) > 0) {
			c.setPrevMatchedWithEvidence(mdf, matches, evidence)
		}
		return
	}
	c.SetPrevMatched(mdf, indexes)
}

// filterRelativeContent uses the same anchor end for the start and end of the
// window. Both inputs are ordered by end offset, and literal hits are also
// ordered by start offset, so each cursor only moves forward.
func filterRelativeContent(hits, anchors []data.Matched, anchorEvidence map[data.Matched]int, distance, within *int, negated bool) ([]data.Matched, map[data.Matched]int) {
	start := 0
	if distance != nil {
		start = *distance
	}
	end := math.MaxInt
	if within != nil && start <= math.MaxInt-*within {
		end = start + *within
	}
	return filterRelativeContentRange(hits, anchors, anchorEvidence, start, end, negated)
}

func filterRelativeContentRange(hits, anchors []data.Matched, anchorEvidence map[data.Matched]int, start, end int, negated bool) ([]data.Matched, map[data.Matched]int) {

	cursor := 0
	if negated {
		// The cursor remains at the previous match when its window is clear.
		kept := anchors[:0]
		for _, anchor := range anchors {
			anchorEnd := anchor.End()
			for cursor < len(hits) && hits[cursor].Pos-anchorEnd < start {
				cursor++
			}
			if cursor == len(hits) || hits[cursor].End()-anchorEnd > end {
				kept = append(kept, anchor)
			}
		}
		return kept, anchorEvidence
	}

	kept := hits[:0]
	var evidence map[data.Matched]int
	// Without inherited evidence, the rightmost eligible anchor reaches the
	// farthest. Otherwise track the maximum evidence in the sliding window.
	var bestAnchors []int
	firstBest := 0
	trackInherited := len(anchorEvidence) > 0
	for _, hit := range hits {
		for cursor < len(anchors) && hit.Pos-anchors[cursor].End() >= start {
			if trackInherited {
				candidateEnd := matchEvidenceEnd(anchors[cursor], anchorEvidence)
				for len(bestAnchors) > firstBest && matchEvidenceEnd(anchors[bestAnchors[len(bestAnchors)-1]], anchorEvidence) <= candidateEnd {
					bestAnchors = bestAnchors[:len(bestAnchors)-1]
				}
				bestAnchors = append(bestAnchors, cursor)
			}
			cursor++
		}
		if cursor == 0 || hit.End()-anchors[cursor-1].End() > end {
			continue
		}
		kept = append(kept, hit)
		if trackInherited {
			for hit.End()-anchors[bestAnchors[firstBest]].End() > end {
				firstBest++
			}
			evidence = recordMatchEvidence(evidence, hit, matchEvidenceEnd(anchors[bestAnchors[firstBest]], anchorEvidence))
		} else if start < 0 {
			evidence = recordMatchEvidence(evidence, hit, anchors[cursor-1].End())
		}
	}
	return kept, evidence
}

type byteTestSpec struct {
	bytes      int
	bytesVar   string
	operator   string
	value      uint64
	valueVar   string
	offset     int
	relative   bool
	little     bool
	stringMode bool
	base       int
	bitmask    uint64
	hasBitmask bool
	shift      uint
	negate     bool
}

type byteJumpSpec struct {
	bytes         int
	bytesVar      string
	offset        int
	relative      bool
	multiplier    int
	little        bool
	stringMode    bool
	base          int
	align         bool
	fromBeginning bool
	fromEnd       bool
	postOffset    int
	bitmask       uint64
	hasBitmask    bool
}

type byteExtractSpec struct {
	bytes      int
	offset     int
	name       string
	relative   bool
	multiplier int
	little     bool
	stringMode bool
	base       int
	align      bool
	bitmask    uint64
	hasBitmask bool
}

type byteMathSpec struct {
	bytes      int
	offset     int
	operator   string
	rvalue     uint64
	rvalueVar  string
	result     string
	relative   bool
	little     bool
	stringMode bool
	base       int
	bitmask    uint64
	hasBitmask bool
	shift      uint
}

type byteOpSpec struct {
	kind    string
	test    byteTestSpec
	jump    byteJumpSpec
	extract byteExtractSpec
	math    byteMathSpec
}

func isByteVariableName(value string) bool {
	if value == "" {
		return false
	}
	for index, ch := range value {
		if index == 0 {
			if !(ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z') {
				return false
			}
			continue
		}
		if !(ch == '_' || ch == '.' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9') {
			return false
		}
	}
	return true
}

func resolveStepBounds(c *matchContext, s *payloadStep) (offset, depth, distance, within int, hasOffset, hasDepth, hasDistance, hasWithin, ok bool) {
	hasOffset = s.flags&stepFlagHasOffset != 0
	hasDepth = s.flags&stepFlagHasDepth != 0
	hasDistance = s.flags&stepFlagHasDistance != 0
	hasWithin = s.flags&stepFlagHasWithin != 0
	offset = int(s.offset)
	depth = int(s.depth)
	distance = int(s.distance)
	within = int(s.within)
	cold := s.cold
	if cold == nil {
		return offset, depth, distance, within, hasOffset, hasDepth, hasDistance, hasWithin, true
	}
	if cold.offsetWide != nil {
		offset = *cold.offsetWide
	}
	if cold.depthWide != nil {
		depth = *cold.depthWide
	}
	if cold.distanceWide != nil {
		distance = *cold.distanceWide
	}
	if cold.withinWide != nil {
		within = *cold.withinWide
	}
	maxInt := int64(^uint(0) >> 1)
	resolve := func(name string) (int, bool) {
		value, found := c.variables[name]
		if !found || value < 0 || value > maxInt {
			return 0, false
		}
		return int(value), true
	}
	if cold.offsetVar != "" {
		v, found := resolve(cold.offsetVar)
		if !found {
			return 0, 0, 0, 0, false, false, false, false, false
		}
		offset = v
		hasOffset = true
	}
	if cold.depthVar != "" {
		v, found := resolve(cold.depthVar)
		if !found {
			return 0, 0, 0, 0, false, false, false, false, false
		}
		depth = v
		hasDepth = true
	}
	if cold.distanceVar != "" {
		v, found := resolve(cold.distanceVar)
		if !found {
			return 0, 0, 0, 0, false, false, false, false, false
		}
		distance = v
		hasDistance = true
	}
	if cold.withinVar != "" {
		v, found := resolve(cold.withinVar)
		if !found {
			return 0, 0, 0, 0, false, false, false, false, false
		}
		within = v
		hasWithin = true
	}
	return offset, depth, distance, within, hasOffset, hasDepth, hasDistance, hasWithin, true
}

func compileByteOps(r *rule.ContentRule) ([]byteOpSpec, error) {
	rawOps := r.ByteOps
	if len(rawOps) == 0 {
		for _, raw := range r.ByteTests {
			rawOps = append(rawOps, rule.ByteOp{Kind: "test", Raw: raw})
		}
		if len(r.ByteTests) == 0 && r.ByteTest != "" {
			rawOps = append(rawOps, rule.ByteOp{Kind: "test", Raw: r.ByteTest})
		}
		for _, raw := range r.ByteJumps {
			rawOps = append(rawOps, rule.ByteOp{Kind: "jump", Raw: raw})
		}
		if len(r.ByteJumps) == 0 && r.ByteJump != "" {
			rawOps = append(rawOps, rule.ByteOp{Kind: "jump", Raw: r.ByteJump})
		}
		if r.ByteExtract != "" {
			rawOps = append(rawOps, rule.ByteOp{Kind: "extract", Raw: r.ByteExtract})
		}
		if r.ByteMath != "" {
			rawOps = append(rawOps, rule.ByteOp{Kind: "math", Raw: r.ByteMath})
		}
	}

	specs := make([]byteOpSpec, 0, len(rawOps))
	for _, rawOp := range rawOps {
		switch rawOp.Kind {
		case "test":
			spec, err := parseByteTest(rawOp.Raw)
			if err != nil {
				return nil, errors.Errorf("byte_test %q: %v", rawOp.Raw, err)
			}
			specs = append(specs, byteOpSpec{kind: "test", test: spec})
		case "jump":
			spec, err := parseByteJump(rawOp.Raw)
			if err != nil {
				return nil, errors.Errorf("byte_jump %q: %v", rawOp.Raw, err)
			}
			specs = append(specs, byteOpSpec{kind: "jump", jump: spec})
		case "extract":
			spec, err := parseByteExtract(rawOp.Raw)
			if err != nil {
				return nil, errors.Errorf("byte_extract %q: %v", rawOp.Raw, err)
			}
			specs = append(specs, byteOpSpec{kind: "extract", extract: spec})
		case "math":
			spec, err := parseByteMath(rawOp.Raw)
			if err != nil {
				return nil, errors.Errorf("byte_math %q: %v", rawOp.Raw, err)
			}
			specs = append(specs, byteOpSpec{kind: "math", math: spec})
		default:
			return nil, errors.Errorf("unsupported byte operation %q", rawOp.Kind)
		}
	}
	return specs, nil
}

func parseByteTest(raw string) (byteTestSpec, error) {
	parts := strings.Split(raw, ",")
	if len(parts) < 4 {
		return byteTestSpec{}, errors.New("requires bytes, operator, value and offset")
	}
	for index := range parts {
		parts[index] = strings.TrimSpace(parts[index])
	}

	spec := byteTestSpec{base: 10}
	byteCount, err := strconv.Atoi(parts[0])
	if err != nil {
		if !isByteVariableName(parts[0]) {
			return byteTestSpec{}, errors.Errorf("byte count %q must be numeric or a variable", parts[0])
		}
		spec.bytesVar = parts[0]
	} else {
		if byteCount < 0 || byteCount > 8 {
			return byteTestSpec{}, errors.Errorf("byte count %d must be between 0 and 8", byteCount)
		}
		spec.bytes = byteCount
	}

	operator := parts[1]
	if strings.HasPrefix(operator, "!") {
		spec.negate = true
		operator = strings.TrimSpace(strings.TrimPrefix(operator, "!"))
		if operator == "" {
			operator = "="
		}
	}
	switch operator {
	case "=", "!=", "<", ">", "<=", ">=", "&", "^":
	default:
		return byteTestSpec{}, errors.Errorf("unsupported operator %q", parts[1])
	}
	spec.operator = operator

	value, err := strconv.ParseUint(parts[2], 0, 64)
	if err != nil {
		if !isByteVariableName(parts[2]) {
			return byteTestSpec{}, errors.Errorf("value %q must be numeric or a variable", parts[2])
		}
		spec.valueVar = parts[2]
	} else {
		spec.value = value
	}
	spec.offset, err = strconv.Atoi(parts[3])
	if err != nil {
		return byteTestSpec{}, errors.Errorf("offset %q must be numeric", parts[3])
	}

	for index := 4; index < len(parts); index++ {
		option := parts[index]
		switch strings.ToLower(option) {
		case "relative":
			spec.relative = true
		case "big":
			spec.little = false
		case "little":
			spec.little = true
		case "string":
			spec.stringMode = true
		case "dec":
			spec.base = 10
		case "hex":
			spec.base = 16
		case "oct":
			spec.base = 8
		case "dce":
			return byteTestSpec{}, errors.New("dce byte order is not implemented")
		default:
			if strings.HasPrefix(strings.ToLower(option), "bitmask ") {
				mask := strings.TrimSpace(option[len("bitmask "):])
				spec.bitmask, err = strconv.ParseUint(mask, 0, 64)
				if err != nil {
					return byteTestSpec{}, errors.Errorf("bitmask %q must be numeric", mask)
				}
				spec.hasBitmask = true
				spec.shift = uint(bits.TrailingZeros64(spec.bitmask))
				continue
			}
			return byteTestSpec{}, errors.Errorf("unsupported option %q", option)
		}
	}
	if spec.bytes == 0 && spec.bytesVar == "" && !spec.stringMode {
		return byteTestSpec{}, errors.New("zero byte count requires string mode")
	}
	return spec, nil
}

func parseByteJump(raw string) (byteJumpSpec, error) {
	parts := strings.Split(raw, ",")
	if len(parts) < 2 {
		return byteJumpSpec{}, errors.New("requires bytes and offset")
	}
	for index := range parts {
		parts[index] = strings.TrimSpace(parts[index])
	}

	spec := byteJumpSpec{multiplier: 1, base: 10}
	byteCount, err := strconv.Atoi(parts[0])
	if err != nil {
		if !isByteVariableName(parts[0]) {
			return byteJumpSpec{}, errors.Errorf("byte count %q must be numeric or a variable", parts[0])
		}
		spec.bytesVar = parts[0]
	} else {
		if byteCount < 0 || byteCount > 8 {
			return byteJumpSpec{}, errors.Errorf("byte count %d must be between 0 and 8", byteCount)
		}
		spec.bytes = byteCount
	}
	spec.offset, err = strconv.Atoi(parts[1])
	if err != nil {
		return byteJumpSpec{}, errors.Errorf("offset %q must be numeric", parts[1])
	}

	for index := 2; index < len(parts); index++ {
		option := parts[index]
		lower := strings.ToLower(option)
		switch lower {
		case "relative":
			spec.relative = true
		case "big":
			spec.little = false
		case "little":
			spec.little = true
		case "string":
			spec.stringMode = true
		case "dec":
			spec.base = 10
		case "hex":
			spec.base = 16
		case "oct":
			spec.base = 8
		case "align":
			spec.align = true
		case "from_beginning":
			spec.fromBeginning = true
		case "from_end":
			spec.fromEnd = true
		case "dce":
			return byteJumpSpec{}, errors.New("dce byte order is not implemented")
		default:
			switch {
			case strings.HasPrefix(lower, "multiplier "):
				value := strings.TrimSpace(option[len("multiplier "):])
				spec.multiplier, err = strconv.Atoi(value)
				if err != nil || spec.multiplier < 0 {
					return byteJumpSpec{}, errors.Errorf("multiplier %q must be a non-negative integer", value)
				}
			case strings.HasPrefix(lower, "post_offset "):
				value := strings.TrimSpace(option[len("post_offset "):])
				spec.postOffset, err = strconv.Atoi(value)
				if err != nil {
					return byteJumpSpec{}, errors.Errorf("post_offset %q must be numeric", value)
				}
			case strings.HasPrefix(lower, "bitmask "):
				value := strings.TrimSpace(option[len("bitmask "):])
				spec.bitmask, err = strconv.ParseUint(value, 0, 64)
				if err != nil {
					return byteJumpSpec{}, errors.Errorf("bitmask %q must be numeric", value)
				}
				spec.hasBitmask = true
			case lower == "multiplier" && index+1 < len(parts):
				index++
				spec.multiplier, err = strconv.Atoi(parts[index])
				if err != nil || spec.multiplier < 0 {
					return byteJumpSpec{}, errors.Errorf("multiplier %q must be a non-negative integer", parts[index])
				}
			case lower == "post_offset" && index+1 < len(parts):
				index++
				spec.postOffset, err = strconv.Atoi(parts[index])
				if err != nil {
					return byteJumpSpec{}, errors.Errorf("post_offset %q must be numeric", parts[index])
				}
			case lower == "bitmask" && index+1 < len(parts):
				index++
				spec.bitmask, err = strconv.ParseUint(parts[index], 0, 64)
				if err != nil {
					return byteJumpSpec{}, errors.Errorf("bitmask %q must be numeric", parts[index])
				}
				spec.hasBitmask = true
			default:
				return byteJumpSpec{}, errors.Errorf("unsupported option %q", option)
			}
		}
	}
	if spec.fromBeginning && spec.fromEnd {
		return byteJumpSpec{}, errors.New("from_beginning and from_end conflict")
	}
	return spec, nil
}

func parseByteExtract(raw string) (byteExtractSpec, error) {
	parts := strings.Split(raw, ",")
	if len(parts) < 3 {
		return byteExtractSpec{}, errors.New("requires bytes, offset and variable name")
	}
	for index := range parts {
		parts[index] = strings.TrimSpace(parts[index])
	}
	byteCount, err := strconv.Atoi(parts[0])
	if err != nil || byteCount < 0 || byteCount > 8 {
		return byteExtractSpec{}, errors.Errorf("byte count %q must be between 0 and 8", parts[0])
	}
	offset, err := strconv.Atoi(parts[1])
	if err != nil {
		return byteExtractSpec{}, errors.Errorf("offset %q must be numeric", parts[1])
	}
	if !isByteVariableName(parts[2]) {
		return byteExtractSpec{}, errors.Errorf("invalid variable name %q", parts[2])
	}
	spec := byteExtractSpec{bytes: byteCount, offset: offset, name: parts[2], multiplier: 1, base: 10}
	for index := 3; index < len(parts); index++ {
		option := parts[index]
		lower := strings.ToLower(option)
		switch lower {
		case "relative":
			spec.relative = true
		case "big":
			spec.little = false
		case "little":
			spec.little = true
		case "string":
			spec.stringMode = true
		case "dec":
			spec.base = 10
		case "hex":
			spec.base = 16
		case "oct":
			spec.base = 8
		case "align":
			spec.align = true
		case "dce":
			return byteExtractSpec{}, errors.New("dce byte order is not implemented")
		default:
			switch {
			case strings.HasPrefix(lower, "multiplier "):
				value := strings.TrimSpace(option[len("multiplier "):])
				spec.multiplier, err = strconv.Atoi(value)
				if err != nil || spec.multiplier < 0 {
					return byteExtractSpec{}, errors.Errorf("multiplier %q must be a non-negative integer", value)
				}
			case strings.HasPrefix(lower, "bitmask "):
				value := strings.TrimSpace(option[len("bitmask "):])
				spec.bitmask, err = strconv.ParseUint(value, 0, 64)
				if err != nil {
					return byteExtractSpec{}, errors.Errorf("bitmask %q must be numeric", value)
				}
				spec.hasBitmask = true
			default:
				return byteExtractSpec{}, errors.Errorf("unsupported option %q", option)
			}
		}
	}
	return spec, nil
}

func relativeByteAnchorEnd(c *matchContext, mdf modifier.Modifier) (int, bool) {
	prev, ok := c.GetPrevMatched(mdf)
	if ok && len(prev) > 0 {
		last := prev[len(prev)-1]
		return last.Pos + last.Len, true
	}
	if mdf != modifier.Default {
		return 0, true
	}
	return 0, false
}

func (s byteExtractSpec) extract(c *matchContext, mdf modifier.Modifier, buffer []byte) bool {
	position := s.offset
	if s.relative {
		anchorEnd, ok := relativeByteAnchorEnd(c, mdf)
		if !ok {
			return false
		}
		position += anchorEnd
	}
	if position < 0 || position > len(buffer) {
		return false
	}
	var value uint64
	if s.bytes > 0 {
		if position+s.bytes > len(buffer) {
			return false
		}
		if s.stringMode {
			text := strings.TrimSpace(string(buffer[position : position+s.bytes]))
			text = strings.Trim(text, "\x00")
			text = strings.TrimPrefix(strings.TrimPrefix(text, "0x"), "0X")
			parsed, err := strconv.ParseUint(text, s.base, 64)
			if err != nil {
				return false
			}
			value = parsed
		} else {
			for index := 0; index < s.bytes; index++ {
				if s.little {
					value |= uint64(buffer[position+index]) << (8 * index)
				} else {
					value = value<<8 | uint64(buffer[position+index])
				}
			}
		}
	}
	if s.hasBitmask {
		value &= s.bitmask
	}
	value *= uint64(s.multiplier)
	if s.align && value%4 != 0 {
		value += 4 - value%4
	}
	if c.variables == nil {
		c.variables = make(map[string]int64, 4)
	}
	c.variables[s.name] = int64(value)
	c.SetPrevMatched(mdf, []data.Matched{{Pos: position, Len: s.bytes}})
	return true
}

func parseByteMath(raw string) (byteMathSpec, error) {
	parts := strings.Split(raw, ",")
	spec := byteMathSpec{base: 10}
	var hasBytes, hasOffset, hasOper, hasRValue, hasResult bool
	for _, part := range parts {
		token := strings.TrimSpace(part)
		if token == "" {
			continue
		}
		lower := strings.ToLower(token)
		switch lower {
		case "relative":
			spec.relative = true
			continue
		case "big":
			spec.little = false
			continue
		case "little":
			spec.little = true
			continue
		case "string":
			spec.stringMode = true
			continue
		case "dec":
			spec.base = 10
			continue
		case "hex":
			spec.base = 16
			continue
		case "oct":
			spec.base = 8
			continue
		case "dce":
			return byteMathSpec{}, errors.New("dce byte order is not implemented")
		}
		key, val, ok := strings.Cut(token, " ")
		if !ok {
			return byteMathSpec{}, errors.Errorf("unsupported byte_math option %q", token)
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(val)
		switch key {
		case "bytes":
			n, err := strconv.Atoi(val)
			if err != nil || n < 1 || n > 8 {
				return byteMathSpec{}, errors.Errorf("byte_math bytes %q must be between 1 and 8", val)
			}
			spec.bytes = n
			hasBytes = true
		case "offset":
			n, err := strconv.Atoi(val)
			if err != nil {
				return byteMathSpec{}, errors.Errorf("byte_math offset %q must be numeric", val)
			}
			spec.offset = n
			hasOffset = true
		case "oper":
			switch val {
			case "+", "-", "*", "/", "<<", ">>", "&", "^":
				spec.operator = val
				hasOper = true
			default:
				return byteMathSpec{}, errors.Errorf("unsupported byte_math operator %q", val)
			}
		case "rvalue":
			if v, err := strconv.ParseUint(val, 0, 64); err == nil {
				spec.rvalue = v
				hasRValue = true
			} else if isByteVariableName(val) {
				spec.rvalueVar = val
				hasRValue = true
			} else {
				return byteMathSpec{}, errors.Errorf("invalid byte_math rvalue %q", val)
			}
		case "result":
			if !isByteVariableName(val) {
				return byteMathSpec{}, errors.Errorf("invalid byte_math result %q", val)
			}
			spec.result = val
			hasResult = true
		case "endian":
			switch strings.ToLower(val) {
			case "big":
				spec.little = false
			case "little":
				spec.little = true
			default:
				return byteMathSpec{}, errors.Errorf("unsupported byte_math endian %q", val)
			}
		case "string":
			spec.stringMode = true
			switch strings.ToLower(val) {
			case "dec":
				spec.base = 10
			case "hex":
				spec.base = 16
			case "oct":
				spec.base = 8
			default:
				return byteMathSpec{}, errors.Errorf("unsupported byte_math string base %q", val)
			}
		case "bitmask":
			mask, err := strconv.ParseUint(val, 0, 64)
			if err != nil {
				return byteMathSpec{}, errors.Errorf("byte_math bitmask %q must be numeric", val)
			}
			spec.bitmask = mask
			spec.hasBitmask = true
			spec.shift = uint(bits.TrailingZeros64(mask))
		case "nbytes":
		default:
			return byteMathSpec{}, errors.Errorf("unsupported byte_math option %q", token)
		}
	}
	if !hasBytes || !hasOffset || !hasOper || !hasRValue || !hasResult {
		return byteMathSpec{}, errors.New("byte_math requires bytes, offset, oper, rvalue and result")
	}
	return spec, nil
}

func (s byteMathSpec) eval(c *matchContext, mdf modifier.Modifier, buffer []byte) bool {
	position := s.offset
	if s.relative {
		anchorEnd, ok := relativeByteAnchorEnd(c, mdf)
		if !ok {
			return false
		}
		position += anchorEnd
	}
	if position < 0 || position+s.bytes > len(buffer) {
		return false
	}
	var extracted uint64
	if s.stringMode {
		text := strings.TrimSpace(string(buffer[position : position+s.bytes]))
		text = strings.Trim(text, "\x00")
		text = strings.TrimPrefix(strings.TrimPrefix(text, "0x"), "0X")
		parsed, err := strconv.ParseUint(text, s.base, 64)
		if err != nil {
			return false
		}
		extracted = parsed
	} else {
		for index := 0; index < s.bytes; index++ {
			if s.little {
				extracted |= uint64(buffer[position+index]) << (8 * index)
			} else {
				extracted = extracted<<8 | uint64(buffer[position+index])
			}
		}
	}
	if s.hasBitmask {
		extracted = (extracted & s.bitmask) >> s.shift
	}
	rval := s.rvalue
	if s.rvalueVar != "" {
		v, ok := c.variables[s.rvalueVar]
		if !ok || v < 0 {
			return false
		}
		rval = uint64(v)
	}
	var res uint64
	switch s.operator {
	case "+":
		res = extracted + rval
	case "-":
		if extracted < rval && s.bytes <= 4 {
			res = uint64(uint32(extracted) - uint32(rval))
		} else {
			res = extracted - rval
			if res > math.MaxInt64 {
				res &= math.MaxInt64
			}
		}
	case "*":
		res = extracted * rval
	case "/":
		if rval == 0 {
			return false
		}
		res = extracted / rval
	case "<<":
		if rval >= 64 {
			res = 0
		} else {
			res = extracted << rval
		}
	case ">>":
		if rval >= 64 {
			res = 0
		} else {
			res = extracted >> rval
		}
	case "&":
		res = extracted & rval
	case "^":
		res = extracted ^ rval
	default:
		return false
	}
	if c.variables == nil {
		c.variables = make(map[string]int64, 4)
	}
	c.variables[s.result] = int64(res)
	return true
}

func matchByteOps(c *matchContext, mdf modifier.Modifier, buffer []byte, specs []byteOpSpec) error {
	for _, spec := range specs {
		switch spec.kind {
		case "test":
			if !spec.test.matches(c, mdf, buffer) {
				c.Reject()
				return nil
			}
		case "extract":
			if !spec.extract.extract(c, mdf, buffer) {
				c.Reject()
				return nil
			}
		case "math":
			if !spec.math.eval(c, mdf, buffer) {
				c.Reject()
				return nil
			}
		case "jump":
			target, ok := spec.jump.target(c, mdf, buffer)
			if !ok {
				c.Reject()
				return nil
			}
			if c.jumpCursor == nil {
				c.jumpCursor = make(map[modifier.Modifier]jumpCursorState)
			}
			c.jumpCursor[mdf] = jumpCursorState{position: target, active: true}
			c.SetPrevMatched(mdf, []data.Matched{{Pos: target, Len: 0}})
		}
	}
	return nil
}

func (s byteJumpSpec) target(c *matchContext, mdf modifier.Modifier, buffer []byte) (int, bool) {
	byteCount := s.bytes
	if s.bytesVar != "" {
		value, ok := c.variables[s.bytesVar]
		if !ok || value < 0 || value > 8 {
			return 0, false
		}
		byteCount = int(value)
	}
	readBase := 0
	if s.relative {
		anchorEnd, ok := relativeByteAnchorEnd(c, mdf)
		if !ok {
			return 0, false
		}
		readBase = anchorEnd
	}
	readPosition := readBase + s.offset
	if readPosition < 0 || readPosition > len(buffer) {
		return 0, false
	}

	var extracted uint64
	if byteCount > 0 {
		if readPosition+byteCount > len(buffer) {
			return 0, false
		}
		if s.stringMode {
			text := strings.TrimSpace(string(buffer[readPosition : readPosition+byteCount]))
			text = strings.Trim(text, "\x00")
			text = strings.TrimPrefix(strings.TrimPrefix(text, "0x"), "0X")
			parsed, err := strconv.ParseUint(text, s.base, 64)
			if err != nil {
				return 0, false
			}
			extracted = parsed
		} else {
			for index := 0; index < byteCount; index++ {
				if s.little {
					extracted |= uint64(buffer[readPosition+index]) << (8 * index)
				} else {
					extracted = extracted<<8 | uint64(buffer[readPosition+index])
				}
			}
		}
	}
	if s.hasBitmask {
		extracted &= s.bitmask
	}
	extracted *= uint64(s.multiplier)
	if s.align && extracted%4 != 0 {
		extracted += 4 - extracted%4
	}

	landing := int64(extracted) + int64(s.postOffset)
	var target int
	switch {
	case s.fromBeginning:
		target = int(landing)
	case s.fromEnd:
		target = len(buffer) + int(landing)
	default:
		target = readPosition + int(landing) + byteCount
	}
	if target < 0 {
		target = 0
	}
	if target > len(buffer) {
		return 0, false
	}
	return target, true
}

func (s byteTestSpec) matches(c *matchContext, mdf modifier.Modifier, buffer []byte) bool {
	byteCount := s.bytes
	if s.bytesVar != "" {
		value, ok := c.variables[s.bytesVar]
		if !ok || value < 0 || value > 8 {
			return false
		}
		byteCount = int(value)
	}
	testValue := s.value
	if s.valueVar != "" {
		value, ok := c.variables[s.valueVar]
		if !ok || value < 0 {
			return false
		}
		testValue = uint64(value)
	}
	position := s.offset
	if s.relative {
		anchorEnd, ok := relativeByteAnchorEnd(c, mdf)
		if !ok {
			return false
		}
		position += anchorEnd
	}
	if position < 0 {
		return false
	}

	var value uint64
	if s.stringMode {
		var data []byte
		if byteCount == 0 {
			if position > len(buffer) {
				return false
			}
			data = buffer[position:]
		} else {
			if position+byteCount > len(buffer) {
				return false
			}
			data = buffer[position : position+byteCount]
		}
		text := strings.TrimSpace(string(data))
		text = strings.Trim(text, "\x00")
		text = strings.TrimPrefix(strings.TrimPrefix(text, "0x"), "0X")
		if text == "" {
			return false
		}
		parsed, err := strconv.ParseUint(text, s.base, 64)
		if err != nil {
			return false
		}
		value = parsed
	} else {
		if byteCount <= 0 || position+byteCount > len(buffer) {
			return false
		}
		for index := 0; index < byteCount; index++ {
			if s.little {
				value |= uint64(buffer[position+index]) << (8 * index)
			} else {
				value = value<<8 | uint64(buffer[position+index])
			}
		}
	}
	if s.hasBitmask {
		value = (value & s.bitmask) >> s.shift
	}

	var matched bool
	switch s.operator {
	case "=", "!=":
		matched = value == testValue
	case "<":
		matched = value < testValue
	case ">":
		matched = value > testValue
	case "<=":
		matched = value <= testValue
	case ">=":
		matched = value >= testValue
	case "&":
		matched = value&testValue != 0
	case "^":
		matched = value^testValue != 0
	}
	if s.negate {
		matched = !matched
	}
	return matched
}

type base64DecodeSpec struct {
	bytes    int
	offset   int
	relative bool
}

func compileBase64Decode(raw string) (*base64DecodeSpec, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	spec := &base64DecodeSpec{bytes: 65535}
	parts := strings.Split(raw, ",")
	for index := 0; index < len(parts); index++ {
		part := strings.TrimSpace(parts[index])
		fields := strings.Fields(part)
		switch {
		case len(fields) == 1 && strings.EqualFold(fields[0], "relative"):
			spec.relative = true
		case len(fields) == 2 && strings.EqualFold(fields[0], "bytes"):
			value, err := strconv.Atoi(fields[1])
			if err != nil || value < 0 || value > 65535 {
				return nil, errors.Errorf("invalid base64_decode bytes %q", fields[1])
			}
			spec.bytes = value
		case len(fields) == 2 && strings.EqualFold(fields[0], "offset"):
			value, err := strconv.Atoi(fields[1])
			if err != nil || value < 0 {
				return nil, errors.Errorf("invalid base64_decode offset %q", fields[1])
			}
			spec.offset = value
		case len(fields) == 1 && strings.EqualFold(fields[0], "bytes") && index+1 < len(parts):
			index++
			value, err := strconv.Atoi(strings.TrimSpace(parts[index]))
			if err != nil || value < 0 || value > 65535 {
				return nil, errors.Errorf("invalid base64_decode bytes %q", parts[index])
			}
			spec.bytes = value
		case len(fields) == 1 && strings.EqualFold(fields[0], "offset") && index+1 < len(parts):
			index++
			value, err := strconv.Atoi(strings.TrimSpace(parts[index]))
			if err != nil || value < 0 {
				return nil, errors.Errorf("invalid base64_decode offset %q", parts[index])
			}
			spec.offset = value
		default:
			return nil, errors.Errorf("unsupported base64_decode option %q", part)
		}
	}
	return spec, nil
}

func (c *matchContext) applyBase64Decode(spec *base64DecodeSpec, mdf modifier.Modifier, buffer []byte) error {
	if spec == nil {
		return nil
	}
	position := spec.offset
	if spec.relative {
		prev, ok := c.GetPrevMatched(mdf)
		if !ok || len(prev) == 0 {
			c.SetBuffer(modifier.Base64Data, nil)
			return nil
		}
		last := prev[len(prev)-1]
		position += last.Pos + last.Len
	}
	if position < 0 || position >= len(buffer) {
		c.SetBuffer(modifier.Base64Data, nil)
		return nil
	}
	end := position + spec.bytes
	if end > len(buffer) {
		end = len(buffer)
	}
	c.SetBuffer(modifier.Base64Data, decodeBase64Prefix(buffer[position:end]))
	return nil
}

func decodeBase64Prefix(data []byte) []byte {
	end := 0
	for end < len(data) {
		ch := data[end]
		if ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' ||
			ch >= '0' && ch <= '9' || ch == '+' || ch == '/' || ch == '=' {
			end++
			continue
		}
		break
	}
	if end == 0 {
		return nil
	}
	data = data[:end]
	if decoded, err := base64.StdEncoding.DecodeString(string(data)); err == nil {
		return decoded
	}
	if decoded, err := base64.RawStdEncoding.DecodeString(string(bytes.TrimRight(data, "="))); err == nil {
		return decoded
	}
	if decoded, _ := base64.StdEncoding.DecodeString(string(data)); len(decoded) > 0 {
		return decoded
	}
	return nil
}

func isVariableIsDataAt(raw string) bool {
	if raw == "" {
		return false
	}
	first := strings.TrimSpace(strings.Split(raw, ",")[0])
	first = strings.TrimSpace(strings.TrimPrefix(first, "!"))
	return isByteVariableName(first)
}

func resolveIsDataAtPosition(c *matchContext, token string) (int, error) {
	token = strings.TrimSpace(token)
	if pos, err := strconv.Atoi(token); err == nil {
		if pos < 0 {
			return 0, errors.New("isdataat format error: negative offset")
		}
		return pos, nil
	}
	if isByteVariableName(token) {
		val, ok := c.variables[token]
		if !ok || val < 0 || val > int64(math.MaxInt) {
			return -1, nil
		}
		return int(val), nil
	}
	return 0, errors.Errorf("isdataat format error: %q", token)
}

func matchIsDataAtOnContext(c *matchContext, mdf modifier.Modifier, buffer []byte, raw string) error {
	parts := strings.Split(raw, ",")
	first := strings.TrimSpace(parts[0])
	neg := strings.HasPrefix(first, "!")
	token := strings.TrimSpace(strings.TrimPrefix(first, "!"))
	pos, err := resolveIsDataAtPosition(c, token)
	if err != nil {
		return err
	}
	if pos < 0 {
		c.Reject()
		return nil
	}
	if len(parts) == 1 {
		if c.Must(negIf(neg, pos < len(buffer))) && !neg {
			c.protocolEvidenceEnd = max(c.protocolEvidenceEnd, pos+1)
		}
		return nil
	}
	if !c.Must(len(parts) == 2 && strings.TrimSpace(parts[1]) == "relative") {
		return errors.New("isdataat format error")
	}
	prev, ok := c.GetPrevMatched(mdf)
	if !ok || len(prev) == 0 {
		c.Reject()
		return nil
	}
	filtered := slices.DeleteFunc(prev, func(m data.Matched) bool {
		return negIf(neg, pos > len(buffer)-m.End())
	})
	if !c.Must(len(filtered) > 0) {
		return nil
	}
	evidence := c.prevEvidence
	if !neg && pos > 0 {
		for _, hit := range filtered {
			evidence = recordMatchEvidence(evidence, hit, hit.End()+pos)
		}
	}
	c.setPrevMatchedWithEvidence(mdf, filtered, evidence)
	return nil
}

// dotPrefixBuffer implements Suricata's dotprefix transform: the selected
// sticky buffer is prefixed with a literal dot so a content value such as
// ".example.com" can match the apex domain and its subdomains without also
// matching "notexample.com".
func dotPrefixBuffer(buffer []byte) []byte {
	prefixed := make([]byte, 1, len(buffer)+1)
	prefixed[0] = '.'
	return append(prefixed, buffer...)
}

func multiBufferValues(c *matchContext, mdf modifier.Modifier, names [][]byte) [][]byte {
	switch mdf {
	case modifier.DNSQuery, modifier.DNSQuestionName:
		if c.dns == nil || mdf == modifier.DNSQuery && c.dns.QR {
			return nil
		}
		for _, question := range c.dns.Questions {
			names = append(names, question.Name)
		}
		return names
	case modifier.HTTPRequestHeader, modifier.HTTPResponseHeader:
		if provider, _ := c.Value["httpProvider"].(*httpProvider); provider != nil {
			return provider.GetHeaderLines(mdf)
		}
	case modifier.TLSCerts:
		if provider, _ := c.Value["tls"].(*tlsProvider); provider != nil {
			return provider.certs
		}
	}
	return nil
}

func runPayloadSteps(c *matchContext) error {
	steps := c.prog.payloadSteps
	for i := range steps {
		if err := evalPayloadStep(c, &steps[i]); err != nil {
			return err
		}
		if c.IsRejected() {
			return nil
		}
	}
	return nil
}

func newPayloadStepsSliceHandler(steps []payloadStep) matchHandler {
	return func(c *matchContext) error {
		for i := range steps {
			if err := evalPayloadStep(c, &steps[i]); err != nil {
				return err
			}
			if c.IsRejected() {
				return nil
			}
		}
		return nil
	}
}

func newMultiBufferStepsMatcher(mdf modifier.Modifier, steps []payloadStep) matchHandler {
	return func(c *matchContext) error {
		var singleName [1][]byte
		values := multiBufferValues(c, mdf, singleName[:0])
		var originalVariables map[string]int64
		if len(values) > 1 && len(c.variables) > 0 {
			originalVariables = maps.Clone(c.variables)
		}
		originalBase64, hasBase64 := c.buffer[modifier.Base64Data]
		originalEvidenceEnd := c.protocolEvidenceEnd
		for i, value := range values {
			if i > 0 {
				// Retry a new value with the variables and decoded bytes from
				// before this selection. The previous value failed its chain.
				clear(c.variables)
				maps.Copy(c.variables, originalVariables)
				c.protocolEvidenceEnd = originalEvidenceEnd
				if hasBase64 {
					c.SetBuffer(modifier.Base64Data, originalBase64)
				} else {
					delete(c.buffer, modifier.Base64Data)
				}
			}
			c.Recover()
			c.SetBuffer(mdf, value)
			delete(c.jumpCursor, mdf)
			c.SetPrevMatched(mdf, c.bufferStart[:])
			for j := range steps {
				if err := evalPayloadStep(c, &steps[j]); err != nil {
					return err
				}
				if c.IsRejected() {
					break
				}
			}
			if !c.IsRejected() {
				return nil
			}
		}
		c.Reject()
		return nil
	}
}

func attachPayloadMatcher(c *matchContext) error {
	contentRules := c.Rule.ContentRuleConfig.ContentRules
	if len(contentRules) == 0 {
		if bsize, ok := c.Rule.SettingMap["bsize"]; ok {
			contentRules = append(contentRules, &rule.ContentRule{BSize: bsize})
		}
		if dsize, ok := c.Rule.SettingMap["dsize"]; ok {
			if len(contentRules) == 0 {
				contentRules = append(contentRules, &rule.ContentRule{DSize: dsize})
			} else {
				contentRules[0].DSize = dsize
			}
		}
	}
	if len(contentRules) > 0 {
		steps := make([]payloadStep, len(contentRules))
		hasMultiBuffer := false
		for idx, r := range contentRules {
			mdf := modifier.Default
			if r != nil {
				mdf = r.Modifier
				if modifier.IsMultiBuffer(mdf) {
					hasMultiBuffer = true
				}
			}
			step, err := compilePayloadStep(r, mdf)
			if err != nil {
				return err
			}
			steps[idx] = step
		}
		if !hasMultiBuffer {
			c.prog.payloadSteps = steps
			c.Attach(runPayloadSteps)
		} else {
			for idx := 0; idx < len(contentRules); {
				r := contentRules[idx]
				if r != nil && modifier.IsMultiBuffer(r.Modifier) {
					mdf := r.Modifier
					end := idx + 1
					for end < len(contentRules) && contentRules[end] != nil && contentRules[end].Modifier == mdf && contentRules[end].BufferInstance == r.BufferInstance {
						end++
					}
					c.Attach(newMultiBufferStepsMatcher(mdf, steps[idx:end]))
					idx = end
					continue
				}
				end := idx + 1
				for end < len(contentRules) && (contentRules[end] == nil || !modifier.IsMultiBuffer(contentRules[end].Modifier)) {
					end++
				}
				c.Attach(newPayloadStepsSliceHandler(steps[idx:end]))
				idx = end
			}
		}
	}
	if c.Rule.ContentRuleConfig.ASN1 != nil {
		c.Attach(asn1Matcher)
	}
	if c.Rule.ContentRuleConfig.FileSize != nil {
		c.Attach(fileSizeMatcher)
	}
	attachAppLayerMatchers(c)
	if c.Rule.ContentRuleConfig.FTPBounce {
		c.Attach(ftpBounceMatcher)
	}
	return nil
}

func isCaseOnlyTransforms(transforms []string) bool {
	for _, t := range transforms {
		switch t {
		case "to_lowercase", "to_uppercase":
		default:
			return false
		}
	}
	return true
}

func attachFastPattern(c *matchContext) error {
	rules := c.Rule.ContentRuleConfig.ContentRules
	if len(rules) <= 1 {
		return nil
	}
	cr0 := rules[0]
	cr0Bounded := cr0 != nil && !cr0.Negative && cr0.PCREParsed == nil && len(cr0.Content) > 0 &&
		cr0.OffsetVar == "" && cr0.DepthVar == "" &&
		(cr0.StartsWith || (cr0.Depth != nil && *cr0.Depth <= 64))

	idx := slices.IndexFunc(rules, func(rule *rule.ContentRule) bool {
		return rule != nil && rule.FastPattern && !rule.Negative
	})
	if idx == -1 && !cr0Bounded && cr0 != nil {
		minCandLen := 4
		if len(cr0.Content) <= 2 {
			minCandLen = 3
		}
		bestLen := len(cr0.Content) + 1
		for i := 1; i < len(rules); i++ {
			cand := rules[i]
			if cand == nil || cand.Negative || cand.RawBytes || cand.PCREParsed != nil || len(cand.Content) < minCandLen {
				continue
			}
			if cand.Modifier == modifier.Base64Data || modifier.IsMultiBuffer(cand.Modifier) || cand.DotPrefix || !isCaseOnlyTransforms(cand.Transforms) {
				continue
			}
			if len(cand.Content) > bestLen {
				bestLen = len(cand.Content)
				idx = i
			}
		}
	}
	if idx == -1 {
		return nil
	}

	selected := rules[idx]
	if cr0Bounded && selected.Modifier == cr0.Modifier {
		// cr0 already rejects non-matching buffers within <= 64 bytes; scanning
		// a potentially multi-megabyte stream first would cost more than cr0.
		return nil
	}
	if selected.Modifier == modifier.Base64Data || modifier.IsMultiBuffer(selected.Modifier) {
		// The full payload workflow selects the current value or decoded buffer.
		return nil
	}
	fpSpec := buildFastPatternSpec(selected)
	if fpSpec == nil || len(fpSpec.content) == 0 {
		return nil
	}
	if fpSpec.dotPrefix && fpSpec.modifier == modifier.Default {
		return errors.New("dotprefix requires a sticky buffer")
	}
	c.prog.fastPattern = fpSpec
	c.Attach(fastPatternMatcher)
	return nil
}
