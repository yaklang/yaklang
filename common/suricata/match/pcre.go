package match

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/yaklang/yaklang/common/suricata/data"
	"github.com/yaklang/yaklang/common/suricata/data/modifier"
	"github.com/yaklang/yaklang/common/suricata/pcre"
	"github.com/yaklang/yaklang/common/suricata/rule"
)

type pcreStepSpec struct {
	matcher    *pcre.Matcher
	pattern    string
	transforms []string
	modifier   modifier.Modifier
	rawBytes   bool
	relative   bool
	anchored   bool
	negative   bool
	dotPrefix  bool
}

func compilePCREStep(r *rule.ContentRule) (*pcreStepSpec, error) {
	matcher, err := r.PCREParsed.Matcher()
	if err != nil {
		return nil, fmt.Errorf("compile pcre %q: %w", r.PCRE, err)
	}
	var transforms []string
	if len(r.Transforms) > 0 {
		transforms = slices.Clone(r.Transforms)
	}
	return &pcreStepSpec{
		matcher:    matcher,
		pattern:    r.PCRE,
		transforms: transforms,
		modifier:   r.Modifier,
		rawBytes:   r.PCREParsed.RawBytes() || r.RawBytes,
		relative:   r.PCREParsed.Relative(),
		anchored:   r.PCREParsed.Anchored(),
		negative:   r.Negative,
		dotPrefix:  r.DotPrefix,
	}, nil
}

func evalPCREMatch(c *matchContext, s *pcreStepSpec) error {
	buffer := c.GetBuffer(s.modifier)
	if s.rawBytes && c.PK != nil {
		buffer = c.PK.Data()
	}
	buffer = applyBufferTransforms(buffer, s.transforms, s.dotPrefix)
	jumpPosition, hasJump := c.takeJumpCursor(s.modifier)

	if anchors, exists := c.GetPrevMatched(s.modifier); s.relative && exists {
		if err := matchRelativePCRE(c, s.modifier, s.negative, s.matcher, buffer, anchors); err != nil {
			c.Reject()
			return fmt.Errorf("match pcre %q: %w", s.pattern, err)
		}
		return nil
	}

	var hits []data.Matched
	var err error
	if hasJump && s.anchored {
		hits, err = s.matcher.MatchAt(buffer, jumpPosition)
	} else {
		hits, err = s.matcher.Match(buffer)
		if hasJump {
			hits = slices.DeleteFunc(hits, func(hit data.Matched) bool { return hit.Pos < jumpPosition })
		}
	}
	if err != nil {
		c.Reject()
		return fmt.Errorf("match pcre %q: %w", s.pattern, err)
	}
	if c.Must(negIf(s.negative, len(hits) > 0)) && !s.negative {
		c.SetPrevMatched(s.modifier, hits)
	}
	return nil
}

func newPCREMatch(r *rule.ContentRule) (matchHandler, error) {
	spec, err := compilePCREStep(r)
	if err != nil {
		return nil, err
	}
	return func(c *matchContext) error {
		return evalPCREMatch(c, spec)
	}, nil
}

func matchRelativePCRE(c *matchContext, mdf modifier.Modifier, negative bool, matcher *pcre.Matcher, buffer []byte, anchors []data.Matched) error {
	var hits, current []data.Matched
	var evidence map[data.Matched]int
	if negative {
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
			if !negative {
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
		if negative {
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
	if !negative && len(anchors) > 1 {
		slices.SortFunc(hits, func(a, b data.Matched) int {
			if byEnd := cmp.Compare(a.End(), b.End()); byEnd != 0 {
				return byEnd
			}
			return cmp.Compare(a.Pos, b.Pos)
		})
		hits = slices.Compact(hits)
	}
	c.setPrevMatchedWithEvidence(mdf, hits, evidence)
	return nil
}
