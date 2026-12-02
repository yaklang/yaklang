package match

import (
	"slices"

	"github.com/yaklang/yaklang/common/suricata/data/modifier"
	"github.com/yaklang/yaklang/common/suricata/rule"
)

type fastPatternSpec struct {
	content      []byte
	transforms   []string
	modifier     modifier.Modifier
	subDirection uint8
	nocase       bool
	dotPrefix    bool
	rawBytes     bool
}

func buildFastPatternSpec(c *rule.ContentRule) *fastPatternSpec {
	if c == nil || len(c.Content) == 0 {
		return nil
	}
	var transforms []string
	if len(c.Transforms) > 0 {
		transforms = slices.Clone(c.Transforms)
	}
	return &fastPatternSpec{
		content:      c.Content,
		transforms:   transforms,
		modifier:     c.Modifier,
		subDirection: c.SubDirection,
		nocase:       c.Nocase,
		dotPrefix:    c.DotPrefix,
		rawBytes:     c.RawBytes,
	}
}

func fastPatternMatcher(c *matchContext) error {
	fp := c.prog.fastPattern
	if fp == nil {
		return nil
	}
	buffer := c.GetBufferDirected(fp.modifier, fp.subDirection)
	if fp.rawBytes && c.PK != nil {
		buffer = c.PK.Data()
	}
	buffer = applyBufferTransforms(buffer, fp.transforms, fp.dotPrefix)
	if jump, ok := c.takeJumpCursor(fp.modifier); ok {
		buffer = buffer[min(max(jump, 0), len(buffer)):]
	}
	c.Must(containsLiteral(buffer, fp.content, fp.nocase))
	return nil
}
