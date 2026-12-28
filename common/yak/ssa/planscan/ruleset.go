package planscan

import (
	"fmt"
	"sort"
	"sync"

	"github.com/yaklang/minirehs"
)

type Rule struct {
	ID             minirehs.PatternID
	Expr           string
	Flags          minirehs.Flag
	DependencyOnly bool
}
type RuleSet struct {
	name              string
	patterns          []minirehs.Pattern
	allowed, partOnly []bool
	compile           func() (minirehs.Database, error)
}

var registry []*RuleSet

func RuleSets() []*RuleSet { return append([]*RuleSet(nil), registry...) }
func NewRuleSet(name string, rules ...Rule) *RuleSet {
	rs := &RuleSet{name: name, allowed: make([]bool, len(rules)), partOnly: make([]bool, len(rules))}
	registry = append(registry, rs)
	for _, r := range rules {
		id := r.ID
		rs.patterns = append(rs.patterns, minirehs.Pattern{ID: id, Expr: r.Expr, Flags: r.Flags})
		rs.allowed[id], rs.partOnly[id] = true, !r.DependencyOnly
	}
	rs.compile = sync.OnceValues(func() (minirehs.Database, error) {
		db, err := minirehs.Compile(rs.patterns, minirehs.WithBackend(minirehs.BackendEngine))
		if err == nil && db.Info().NumAlwaysOn != 0 {
			err = fmt.Errorf("planscan: rule set %s has %d always-on rules", name, db.Info().NumAlwaysOn)
		}
		return db, err
	})
	return rs
}
func MustRuleSet(name string, rules ...Rule) *RuleSet { return NewRuleSet(name, rules...) }
func (rs *RuleSet) Allowed(includeDependencies bool) []bool {
	return [2][]bool{rs.partOnly, rs.allowed}[boolIndex[includeDependencies]]
}
func (rs *RuleSet) Name() string                        { return rs.name }
func (rs *RuleSet) Compile() (minirehs.Database, error) { return rs.compile() }
func (rs *RuleSet) Info() (minirehs.DatabaseInfo, error) {
	db, err := rs.Compile()
	if err != nil {
		return minirehs.DatabaseInfo{}, err
	}
	return db.Info(), nil
}

type ScanResult struct {
	Masked, Code []byte
	Matches      []minirehs.Match
}
type Session struct {
	db                 minirehs.Database
	scratch            minirehs.Scratch
	allowed            []bool
	matches            []minirehs.Match
	maskedBuf, codeBuf []byte
}

func OpenSession(rs *RuleSet, allowed []bool) (*Session, error) {
	db, err := rs.Compile()
	if err != nil {
		return nil, err
	}
	scratch, err := db.NewScratch()
	if err != nil {
		return nil, err
	}
	return &Session{db: db, scratch: scratch, allowed: allowed}, nil
}
func (s *Session) Close() error {
	if s == nil || s.scratch == nil {
		return nil
	}
	return s.scratch.Close()
}
func (s *Session) Scan(data []byte) ([]minirehs.Match, error) {
	minirehs.RestrictScratch(s.scratch, s.allowed)
	s.matches = s.matches[:0]
	if err := s.db.Scan(data, s.scratch, func(m minirehs.Match) bool { s.matches = append(s.matches, m); return true }); err != nil {
		return nil, err
	}
	sort.Slice(s.matches, func(i, j int) bool {
		return s.matches[i].From < s.matches[j].From || s.matches[i].From == s.matches[j].From && (s.matches[i].To < s.matches[j].To || s.matches[i].To == s.matches[j].To && s.matches[i].ID < s.matches[j].ID)
	})
	return s.matches, nil
}
func (s *Session) ScanSource(src []byte, family CommentFamily, cfg MaskConfig) (ScanResult, error) {
	raw, err := s.Scan(src)
	if err != nil {
		return ScanResult{}, err
	}
	if len(raw) == 0 {
		return ScanResult{Masked: src, Code: src, Matches: raw}, nil
	}
	masked, code, comments := stripSource(src, stripPatternFor(family, cfg), &s.maskedBuf, &s.codeBuf)
	if comments {
		if raw, err = s.Scan(masked); err != nil {
			return ScanResult{}, err
		}
	}
	out := raw[:0]
	for _, m := range raw {
		if loc := nonSpaceRe.FindIndex(src[m.From:m.To]); loc != nil && code[m.From+loc[0]] != ' ' {
			out = append(out, m)
		}
	}
	return ScanResult{Masked: masked, Code: code, Matches: out}, nil
}
