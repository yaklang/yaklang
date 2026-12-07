package main

import (
	_ "embed"
	"fmt"

	"github.com/yaklang/yaklang/tools/reflect-prune-link/linkfilter"
)

// keep_allowlist.txt is the fixed, reviewable seed allowlist shipped with the
// tool. `--profile allowlist` works out of the box (zero extra files), while
// `--keep-file <path>` overrides it with ANY externally generated allowlist.
//
//go:embed keep_allowlist.txt
var embeddedKeepAllowlist string

// The allowlist registry API is intentionally a thin, pluggable layer:
//
//   - KeepRule / KeepRuleKind describe one entry;
//   - ParseKeepAllowlist / FormatKeepAllowlist are the stable file format;
//   - LoadKeepAllowlist / DefaultKeepAllowlist are the two built-in producers;
//   - FilterReachableKeepRules validates a produced allowlist against the
//     linker report so unreachable entries never ship.
//
// A future allowlist generator only has to emit this file format (or implement
// linkfilter.KeepAllowlistProvider) and pass it via --keep-file.
type KeepRule = linkfilter.KeepRule
type KeepRuleKind = linkfilter.KeepRuleKind

const (
	KeepRuleType           = linkfilter.KeepRuleType
	KeepRulePackage        = linkfilter.KeepRulePackage
	KeepRulePackageSubtree = linkfilter.KeepRulePackageSubtree
)

// KeepAllowlistProvider is the pluggable allowlist producer interface.
type KeepAllowlistProvider = linkfilter.KeepAllowlistProvider

// ParseKeepAllowlist parses the line-based allowlist file format.
func ParseKeepAllowlist(raw string) ([]KeepRule, error) {
	return linkfilter.ParseKeepAllowlist(raw)
}

// ParseKeepRule parses a single allowlist entry.
func ParseKeepRule(entry string) (KeepRule, error) {
	return linkfilter.ParseKeepRule(entry)
}

// FormatKeepAllowlist renders rules in the canonical line-based format.
func FormatKeepAllowlist(rules []KeepRule) string {
	return linkfilter.FormatKeepAllowlist(rules)
}

// LoadKeepAllowlist loads an external (generator-produced) allowlist file.
func LoadKeepAllowlist(path string) ([]KeepRule, error) {
	return linkfilter.LoadKeepAllowlist(path)
}

// FilterReachableKeepRules splits rules into reachable and unreachable ones
// using a YAK_REFLECT_PRUNE_REPORT kept_by_rule map.
func FilterReachableKeepRules(rules []KeepRule, keptByRule map[string]int) (reachable, unreachable []KeepRule) {
	return linkfilter.FilterReachableKeepRules(rules, keptByRule)
}

// DefaultKeepAllowlist returns the embedded, fixed seed allowlist.
func DefaultKeepAllowlist() ([]KeepRule, error) {
	rules, err := ParseKeepAllowlist(embeddedKeepAllowlist)
	if err != nil {
		return nil, fmt.Errorf("embedded keep_allowlist.txt: %w", err)
	}
	if len(rules) == 0 {
		return nil, fmt.Errorf("embedded keep_allowlist.txt contains no rules")
	}
	return rules, nil
}
