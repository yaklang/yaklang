package match

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/yaklang/yaklang/common/suricata/data"
	"github.com/yaklang/yaklang/common/suricata/pcre"
	"github.com/yaklang/yaklang/common/suricata/rule"
)

func newPCREMatch(r *rule.ContentRule) (matchHandler, error) {
	matcher, err := r.PCREParsed.Matcher()
	if err != nil {
		return nil, fmt.Errorf("compile pcre %q: %w", r.PCRE, err)
	}
	return func(c *matchContext) error {
		buffer := c.GetBuffer(r.Modifier)
		if (r.PCREParsed.RawBytes() || r.RawBytes) && c.PK != nil {
			buffer = c.PK.Data()
		}
		buffer = applyBufferTransforms(buffer, r.Transforms, r.DotPrefix)
		jumpPosition, hasJump := c.takeJumpCursor(r.Modifier)

		if anchors, exists := c.GetPrevMatched(r.Modifier); r.PCREParsed.Relative() && exists {
			if err := matchRelativePCRE(c, r, matcher, buffer, anchors); err != nil {
				c.Reject()
				return fmt.Errorf("match pcre %q: %w", r.PCRE, err)
			}
			return nil
		}

		var hits []data.Matched
		var err error
		if hasJump && r.PCREParsed.Anchored() {
			hits, err = matcher.MatchAt(buffer, jumpPosition)
		} else {
			hits, err = matcher.Match(buffer)
			if hasJump {
				hits = slices.DeleteFunc(hits, func(hit data.Matched) bool { return hit.Pos < jumpPosition })
			}
		}
		if err != nil {
			c.Reject()
			return fmt.Errorf("match pcre %q: %w", r.PCRE, err)
		}
		if c.Must(negIf(r.Negative, len(hits) > 0)) && !r.Negative {
			c.SetPrevMatched(r.Modifier, hits)
		}
		return nil
	}, nil
}

func matchRelativePCRE(c *matchContext, r *rule.ContentRule, matcher *pcre.Matcher, buffer []byte, anchors []data.Matched) error {
	var hits, current []data.Matched
	var evidence map[data.Matched]int
	if r.Negative {
		hits, evidence = anchors[:0], c.prevEvidence
	}
	previousOffset := -1
	var subjectBytes, resultCount int
	for _, anchor := range anchors {
		offset := anchor.End()
		if offset < 0 || offset > len(buffer) {
			continue
		}
		if offset != previousOffset {
			// A relative PCRE receives a new subject at each anchor. Share
			// the existing limits across those searches, including empty ones.
			subjectBytes += max(1, len(buffer)-offset)
			if subjectBytes > pcre.DefaultSubjectLimit {
				return pcre.ErrSubjectLimit
			}
			var err error
			current, err = matcher.Match(buffer[offset:])
			if err != nil {
				return err
			}
			resultCount += len(current)
			if resultCount > pcre.DefaultResultLimit {
				return pcre.ErrResultLimit
			}
			previousOffset = offset
			if !r.Negative {
				for i := range current {
					current[i].Pos += offset
				}
				if len(hits) == 0 {
					hits = current
				} else {
					hits = append(hits, current...)
				}
			}
		}
		if r.Negative {
			if len(current) == 0 {
				hits = append(hits, anchor)
			}
		} else if len(c.prevEvidence) > 0 {
			for _, hit := range current {
				evidence = recordMatchEvidence(evidence, hit, matchEvidenceEnd(anchor, c.prevEvidence))
			}
		}
	}

	if !c.Must(len(hits) > 0) {
		return nil
	}
	if !r.Negative && len(anchors) > 1 {
		slices.SortFunc(hits, func(a, b data.Matched) int {
			if byEnd := cmp.Compare(a.End(), b.End()); byEnd != 0 {
				return byEnd
			}
			return cmp.Compare(a.Pos, b.Pos)
		})
		hits = slices.Compact(hits)
	}
	c.setPrevMatchedWithEvidence(r.Modifier, hits, evidence)
	return nil
}
