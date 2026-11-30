package iotdevfp

import (
	"regexp"
	"sync"

	"github.com/yaklang/yaklang/common/fp/imagecache"
	"github.com/yaklang/yaklang/common/minirehs"
)

type flagPrefilter struct {
	db      minirehs.Database
	exprs   []string
	indexes map[*regexp.Regexp]int
}

var builtInFlagRegexps []*regexp.Regexp
var defaultFlagPrefilter = sync.OnceValue(compileFlagPrefilter)

func compileFlagPrefilter() *flagPrefilter {
	filter := &flagPrefilter{indexes: make(map[*regexp.Regexp]int, len(builtInFlagRegexps))}
	ids := make(map[string]int, len(builtInFlagRegexps))
	patterns := make([]minirehs.Pattern, 0, len(builtInFlagRegexps))
	for _, re := range builtInFlagRegexps {
		expr := re.String()
		id, ok := ids[expr]
		if !ok {
			id = len(patterns)
			ids[expr] = id
			filter.exprs = append(filter.exprs, expr)
			patterns = append(patterns, minirehs.Pattern{ID: minirehs.PatternID(id), Expr: expr})
		}
		filter.indexes[re] = id
	}
	// If another process owns the cache lock, Open can compile in memory and
	// keep this match independent from that process's lifetime.
	db, err := imagecache.Open("iot", patterns,
		minirehs.WithBackend(minirehs.BackendMVS),
		minirehs.WithReportLocation(false),
		minirehs.WithImageCacheLockWait(0),
	)
	if err != nil {
		return nil
	}
	filter.db = db
	return filter
}

func (p *flagPrefilter) candidates(banner []byte) []bool {
	if p == nil {
		return nil
	}
	matched := make([]bool, len(p.exprs))
	if err := p.db.Scan(banner, nil, func(m minirehs.Match) bool {
		matched[m.ID] = true
		return true
	}); err != nil {
		return nil
	}
	return matched
}

// Custom or changed regexps still run through the original matcher. For a
// built-in hit, match also confirms it and extracts versions with Go's regexp.
func (p *flagPrefilter) allows(re *regexp.Regexp, matched []bool) bool {
	id, ok := p.indexes[re]
	return !ok || matched[id] || re.String() != p.exprs[id]
}
