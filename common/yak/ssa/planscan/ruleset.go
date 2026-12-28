// Package planscan provides the shared lightweight source scanning primitives
// used by compile-unit planning. Language frontends describe their planning
// directives as anchored regular expressions and scan each file once with a
// compiled minirehs.Database.
package planscan

import (
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/yaklang/minirehs"
)

// Rule is one planning pattern in a RuleSet.
//
// DependencyOnly rules are disabled when a caller plans only unit partitions
// (IncludeDependencies=false). The zero value keeps the rule enabled for both
// modes.
//
// IDs must be unique and contiguous starting at zero. NewRuleSet assigns
// sequential IDs when callers use NewRule(expr) helpers; callers that supply
// explicit IDs keep them so call sites can switch on match.ID.
type Rule struct {
	ID             minirehs.PatternID
	Expr           string
	Flags          minirehs.Flag
	DependencyOnly bool
}

// RuleSet owns one immutable minirehs.Database compiled lazily through
// sync.Once. A RuleSet is safe for concurrent use; each scan has its own
// Session (Scratch) and is not shared across goroutines.
type RuleSet struct {
	name     string
	patterns []minirehs.Pattern
	allowed  []bool // default, IncludeDependencies=true
	partOnly []bool // IncludeDependencies=false

	once sync.Once
	db   minirehs.Database
	err  error
}

var (
	registryMu sync.Mutex
	registry   []*RuleSet
)

// RuleSets returns every RuleSet created through NewRuleSet. It exists for
// diagnostics and cross-language prefilter quality tests; production callers
// keep their package-level RuleSet values directly.
func RuleSets() []*RuleSet {
	registryMu.Lock()
	defer registryMu.Unlock()
	return append([]*RuleSet(nil), registry...)
}

func registerRuleSet(rs *RuleSet) {
	if rs == nil {
		return
	}
	registryMu.Lock()
	registry = append(registry, rs)
	registryMu.Unlock()
}

// NewRuleSet builds a lazily compiled rule set. Rules are compiled with
// minirehs.BackendEngine. Every rule must contain a mandatory literal so that
// minirehs can prefilter it; Compile fails when NumAlwaysOn is non-zero.
func NewRuleSet(name string, rules ...Rule) *RuleSet {
	rs := &RuleSet{name: name}
	registerRuleSet(rs)
	if len(rules) == 0 {
		rs.err = errors.New("planscan: rule set has no rules")
		return rs
	}
	allZeroIDs := true
	for _, rule := range rules {
		if rule.ID != 0 {
			allZeroIDs = false
			break
		}
	}
	maxID := minirehs.PatternID(0)
	for i, rule := range rules {
		id := rule.ID
		if allZeroIDs {
			id = minirehs.PatternID(i)
		}
		if id > maxID || i == 0 {
			maxID = id
		}
		rs.patterns = append(rs.patterns, minirehs.Pattern{
			ID:    id,
			Expr:  rule.Expr,
			Flags: rule.Flags,
		})
	}
	rs.allowed = make([]bool, maxID+1)
	rs.partOnly = make([]bool, maxID+1)
	seen := make(map[minirehs.PatternID]bool, len(rules))
	for i, rule := range rules {
		id := rule.ID
		if allZeroIDs {
			id = minirehs.PatternID(i)
		}
		if seen[id] {
			rs.err = fmt.Errorf("planscan: duplicate rule id %d", id)
			return rs
		}
		seen[id] = true
		rs.allowed[id] = true
		if !rule.DependencyOnly {
			rs.partOnly[id] = true
		}
	}
	if len(seen) != int(maxID)+1 {
		rs.err = fmt.Errorf("planscan: rule ids must be contiguous from 0, got max %d with %d rules", maxID, len(seen))
		return rs
	}
	return rs
}

// MustRuleSet is NewRuleSet for package-level declarations.
func MustRuleSet(name string, rules ...Rule) *RuleSet {
	rs := NewRuleSet(name, rules...)
	if rs.err != nil {
		panic(rs.err)
	}
	return rs
}

// Allowed returns the enable mask for one planning mode. The returned slice is
// owned by the RuleSet and must not be modified.
func (rs *RuleSet) Allowed(includeDependencies bool) []bool {
	if rs == nil {
		return nil
	}
	if includeDependencies {
		return rs.allowed
	}
	return rs.partOnly
}

// Compile compiles the underlying minirehs database once. It is called by
// OpenSession and by tests that inspect prefilter quality.
func (rs *RuleSet) Compile() (minirehs.Database, error) {
	if rs == nil {
		return nil, errors.New("planscan: nil rule set")
	}
	rs.once.Do(func() {
		if rs.err != nil {
			return
		}
		db, err := minirehs.Compile(rs.patterns, minirehs.WithBackend(minirehs.BackendEngine))
		if err != nil {
			rs.err = err
			return
		}
		if info := db.Info(); info.NumAlwaysOn != 0 {
			rs.err = fmt.Errorf("planscan: rule set %s has %d always-on rules", rs.name, info.NumAlwaysOn)
			return
		}
		rs.db = db
	})
	return rs.db, rs.err
}

// Name reports the debugging name of the rule set.
func (rs *RuleSet) Name() string {
	if rs == nil {
		return ""
	}
	return rs.name
}

// Info compiles the rule set and returns minirehs.DatabaseInfo. Tests use this
// to verify that no rule degraded to always-on.
func (rs *RuleSet) Info() (minirehs.DatabaseInfo, error) {
	db, err := rs.Compile()
	if err != nil {
		return minirehs.DatabaseInfo{}, err
	}
	return db.Info(), nil
}

// Session is a single-goroutine scan workspace. It owns one minirehs.Scratch
// and two reusable masking buffers. A Session is reused across all files in
// one PlanCompileUnits call; callers must Close it exactly once.
type Session struct {
	ruleSet       *RuleSet
	db            minirehs.Database
	scratch       minirehs.Scratch
	allowed       []bool
	matches       []minirehs.Match
	scanMask      []byte
	scanMaskOwned bool
	codeMask      []byte
	codeMaskOwned bool
}

// OpenSession creates a scan session for the given rule set and allow mask.
// A nil mask enables every rule. The mask is copied because minirehs requires
// the allow slice passed through RestrictScratch to remain valid until Scan
// returns.
func OpenSession(rs *RuleSet, allowedIDs []bool) (*Session, error) {
	if rs == nil {
		return nil, errors.New("planscan: nil rule set")
	}
	db, err := rs.Compile()
	if err != nil {
		return nil, err
	}
	sc, err := db.NewScratch()
	if err != nil {
		return nil, err
	}
	s := &Session{ruleSet: rs, db: db, scratch: sc}
	if allowedIDs != nil {
		s.allowed = append([]bool(nil), allowedIDs...)
	}
	return s, nil
}

// Close releases the session scratch. It is safe to call on a nil Session.
func (s *Session) Close() error {
	if s == nil || s.scratch == nil {
		return nil
	}
	err := s.scratch.Close()
	s.scratch = nil
	return err
}

// Scan scans data with the session's allow mask. The returned slice is reused
// by the next Scan call on the same Session; matches are sorted by
// (From, To, ID) so callers get stable source order despite minirehs grouping
// matches by pattern.
func (s *Session) Scan(data []byte) ([]minirehs.Match, error) {
	if s == nil || s.db == nil || s.scratch == nil {
		return nil, errors.New("planscan: nil or closed session")
	}
	if len(s.allowed) > 0 {
		minirehs.RestrictScratch(s.scratch, s.allowed)
	}
	s.matches = s.matches[:0]
	err := s.db.Scan(data, s.scratch, func(m minirehs.Match) bool {
		s.matches = append(s.matches, m)
		return true
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(s.matches, func(i, j int) bool {
		a, b := s.matches[i], s.matches[j]
		if a.From != b.From {
			return a.From < b.From
		}
		if a.To != b.To {
			return a.To < b.To
		}
		return a.ID < b.ID
	})
	return s.matches, nil
}

// ScanSource masks comments, scans the masked source with the session rule
// set, drops matches whose start lies inside a string literal, and returns the
// comment-masked bytes together with code-only matches. The returned byte
// slice and match slice are valid until the next ScanSource call on this
// Session. Comments are replaced by spaces while keeping byte offsets and
// newlines; string literals are preserved in the returned masked source so
// callers can extract literal operands, while a second code mask is used only
// to reject matches that start inside strings.
func (s *Session) ScanSource(src []byte, family CommentFamily, cfg MaskConfig) ([]byte, []minirehs.Match, error) {
	if s == nil {
		return nil, nil, errors.New("planscan: nil session")
	}
	// Fast path: most files contain none of a planner's keywords. A raw scan
	// with no matches skips comment/string masking entirely.
	rawMatches, err := s.Scan(src)
	if err != nil || len(rawMatches) == 0 {
		return src, rawMatches, err
	}
	var scanReuse []byte
	if s.scanMaskOwned {
		scanReuse = s.scanMask
	}
	masked := maskInto(src, family, cfg, false, scanReuse, s.scanMaskOwned)
	// Keep only session-owned buffers for reuse; never treat a caller's source
	// slice as scratch space on the next ScanSource call.
	if len(masked) > 0 && len(src) > 0 && &masked[0] != &src[0] {
		s.scanMask = masked
		s.scanMaskOwned = true
	} else {
		s.scanMask = nil
		s.scanMaskOwned = false
	}
	matches, err := s.Scan(masked)
	if err != nil || len(matches) == 0 {
		return masked, matches, err
	}
	var codeReuse []byte
	if s.codeMaskOwned {
		codeReuse = s.codeMask
	}
	code := maskInto(src, family, cfg, true, codeReuse, s.codeMaskOwned)
	if len(code) > 0 && len(src) > 0 && &code[0] != &src[0] {
		s.codeMask = code
		s.codeMaskOwned = true
	} else {
		s.codeMask = nil
		s.codeMaskOwned = false
	}
	if len(code) != len(masked) {
		return masked, matches, nil
	}
	filtered := matches[:0]
	for _, m := range matches {
		if m.From < 0 || m.From >= len(code) {
			continue
		}
		// The regex may intentionally begin with line indentation. Reject a
		// match only when its first non-whitespace source byte is masked as
		// non-code (a comment or string literal).
		accept := false
		for i := m.From; i < m.To && i < len(src); i++ {
			c := src[i]
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
				continue
			}
			accept = code[i] != ' '
			break
		}
		if accept {
			filtered = append(filtered, m)
		}
	}
	s.matches = filtered
	return masked, filtered, nil
}

// MaskedSlice returns the text covered by a match in a masked source slice.
func MaskedSlice(masked []byte, m minirehs.Match) []byte {
	if m.From < 0 || m.To < m.From || m.To > len(masked) {
		return nil
	}
	return masked[m.From:m.To]
}
