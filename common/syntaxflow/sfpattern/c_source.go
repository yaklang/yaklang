package sfpattern

import (
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/cfamily/preprocess"
)

// C source searches opt in explicitly. The normal raw-text pre-scan may
// neither supply nor eliminate hits produced by macro expansion.
func cSourceProfile(params map[string]string) string {
	switch profile := params["preprocess"]; profile {
	case "c", "cpp":
		return profile
	}
	return ""
}

func matchCSource(root *sfvm.PatternRoot, path, profile string, patterns []string, notList bool) (sfvm.Values, error) {
	if root == nil || path == "" || len(patterns) == 0 {
		return nil, utils.Error("sfpattern: missing C source search input")
	}
	key := "active-lines:" + profile + ":" + sourceSearchKey(path, notList, patterns)
	hits, err := root.SourceHitsOrLoad(key, func() ([]Hit, error) {
		matchPath := compilePathMatcher(path)
		positive := patterns
		var exclude func(string) []byteIndex
		if notList {
			positive = patterns[:1]
			exclude = compileContentMatchers(patterns[1:])
		}
		search := compileContentMatchers(positive)
		if search == nil {
			return nil, utils.Error("sfpattern: no content patterns")
		}
		var defines map[string]string
		if profile == "cpp" {
			defines = map[string]string{"__cplusplus": "201402L"}
		}
		var hits []Hit
		for _, name := range root.FilePaths() {
			if !matchPath(name) {
				continue
			}
			src, err := root.FileContent(name)
			if err != nil {
				return nil, err
			}
			view, lines, err := activeSource(src, defines)
			if err != nil {
				return nil, err
			}
			var negatives []byteIndex
			if exclude != nil {
				negatives = exclude(view)
			}
			for _, m := range search(view) {
				if m.Start < 0 || m.End > len(view) || m.End < m.Start || len(lines) == 0 {
					continue
				}
				if overlapsNegative(m.Start, m.End, negatives) {
					continue
				}
				lo := lines.sourceOffset(m.Start, false)
				hi := lines.sourceOffset(m.End, true)
				hits = append(hits, Hit{Path: name, Text: detachString(src[lo:hi]), Start: lo, End: hi})
			}
		}
		return hits, nil
	})
	if err != nil {
		return nil, err
	}
	if len(hits) == 0 {
		return nil, emptySearchError(root, path, patterns)
	}
	return sourceHitsToValues(root, hits)
}

// Scan the complete view so regexps can span more than one line. Only the
// mapping needs to know which lines were dropped or changed in length.
type sourceLineMap []sourceLine
type sourceLine struct {
	offset, start, end int
	expanded           bool
}

func activeSource(src string, defines map[string]string) (string, sourceLineMap, error) {
	var view strings.Builder
	var lines sourceLineMap
	err := preprocess.VisitActiveLinesChecked(src, defines, func(start, end int, text string, expanded bool) {
		if len(lines) != 0 {
			view.WriteByte('\n')
		}
		lines = append(lines, sourceLine{view.Len(), start, end, expanded})
		view.WriteString(text)
	})
	if err != nil {
		return "", nil, err
	}
	return view.String(), lines, nil
}

func (lines sourceLineMap) sourceOffset(pos int, end bool) int {
	i := sort.Search(len(lines), func(i int) bool { return lines[i].offset > pos }) - 1
	line := lines[i]
	if line.expanded {
		if end && pos > line.offset {
			return line.end
		}
		return line.start
	}
	return line.start + pos - line.offset
}
