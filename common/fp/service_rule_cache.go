package fp

import (
	"fmt"
	"slices"
)

const (
	serviceRuleOffset64 = 14695981039346656037
	serviceRulePrime64  = 1099511628211
)

// serviceRuleHasher writes the length-prefixed FNV-1a encoding directly from
// strings, avoiding a temporary byte slice for every rule field.
type serviceRuleHasher uint64

func newServiceRuleHasher() serviceRuleHasher {
	return serviceRuleOffset64
}

func (h *serviceRuleHasher) number(value uint64) {
	sum := *h
	for range 8 {
		sum = (sum ^ serviceRuleHasher(byte(value))) * serviceRulePrime64
		value >>= 8
	}
	*h = sum
}

func (h *serviceRuleHasher) text(value string) {
	h.number(uint64(len(value)))
	sum := *h
	for i := 0; i < len(value); i++ {
		sum = (sum ^ serviceRuleHasher(value[i])) * serviceRulePrime64
	}
	*h = sum
}

func (h *serviceRuleHasher) matches(matches []*NmapMatch) {
	h.number(uint64(len(matches)))
	for _, match := range matches {
		if match == nil {
			h.number(0)
			continue
		}
		h.number(1)
		if re, ok := match.MatchRule.(*lazyRegexp); ok && re != nil {
			h.number(1)
			h.text(re.raw)
			h.number(uint64(re.options))
		} else {
			h.number(0)
			// Custom matchers need their implementation identity as well as their
			// expression. Do not eagerly compile lazyRegexp just to get String().
			h.text(fmt.Sprintf("%T:%p", match.MatchRule, match.MatchRule))
			if match.MatchRule != nil {
				h.text(match.MatchRule.String())
			}
		}
		h.text(match.ServiceName)
		h.text(match.ProductVerbose)
		h.text(match.Info)
		h.text(match.Version)
		h.text(match.Hostname)
		h.text(match.OperationVerbose)
		h.text(match.DeviceType)
		h.text(match.Raw)
		h.number(uint64(len(match.CPEs)))
		for _, cpe := range match.CPEs {
			h.text(cpe)
		}
	}
}

func nmapMatchesStamp(matches []*NmapMatch) uint64 {
	h := newServiceRuleHasher()
	h.matches(matches)
	return uint64(h)
}

func rulesCacheStamp(rules map[*NmapProbe][]*NmapMatch) uint64 {
	entries := make([]uint64, 0, len(rules))
	for probe, matches := range rules {
		h := newServiceRuleHasher()
		if probe != nil {
			h.number(1)
			h.number(uint64(probe.Index))
			h.number(uint64(probe.Rarity))
			h.text(string(probe.Proto))
			h.text(probe.Name)
			h.text(probe.Payload)
			h.text(probe.Raw)
			h.number(uint64(len(probe.DefaultPorts)))
			for _, port := range probe.DefaultPorts {
				h.number(uint64(port))
			}
		} else {
			h.number(0)
		}
		h.matches(matches)
		entries = append(entries, uint64(h))
	}
	// Sort entry digests so map iteration order does not affect the key. Hash
	// the sequence instead of XOR so duplicate probe contents do not cancel.
	slices.Sort(entries)
	h := newServiceRuleHasher()
	h.number(uint64(len(entries)))
	for _, entry := range entries {
		h.number(entry)
	}
	return uint64(h)
}
