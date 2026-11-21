package ssa

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/utils"
)

// Parameter members are 92% of the values created on a dense Go package. Two
// explanations fit: the same (parent, key) is created again on every access, or
// the source really reaches that many distinct members. This counter answers
// the question with data instead of a guess; it never changes what the builder
// emits.
const (
	memberDupStatsEnv  = "YAK_SSA_MEMBER_DUP_STATS"
	memberDupSampleCap = 3_000_000
	memberDupTopKeyCap = 5_000
)

var memberDupEnabled = os.Getenv(memberDupStatsEnv) == "1"

type memberDupKey struct {
	parent int64
	text   string
}

type memberDupStats struct {
	total    atomic.Int64
	distinct atomic.Int64
	sampled  atomic.Int64

	mu      sync.Mutex
	seen    map[memberDupKey]int64
	topKeys map[string]int64
	capped  bool
}

var globalMemberDupStats memberDupStats

// record counts one parameter-member creation. Callers create the value either
// way; only the counters change.
func recordMemberDup(parent int64, key Value) {
	if !memberDupEnabled || parent <= 0 || utils.IsNil(key) {
		return
	}
	text := key.String()
	if len(text) > 120 {
		text = text[:120]
	}
	stats := &globalMemberDupStats
	stats.total.Add(1)
	k := memberDupKey{parent: parent, text: text}
	stats.mu.Lock()
	if stats.seen == nil {
		stats.seen = make(map[memberDupKey]int64, 4096)
	}
	if previous, ok := stats.seen[k]; ok {
		stats.seen[k] = previous + 1
		if stats.topKeys == nil {
			stats.topKeys = make(map[string]int64, 64)
		}
		if len(stats.topKeys) < memberDupTopKeyCap {
			stats.topKeys[text]++
		}
	} else if len(stats.seen) < memberDupSampleCap {
		stats.seen[k] = 1
		stats.distinct.Add(1)
	} else {
		stats.capped = true
	}
	stats.mu.Unlock()
}

// LogMemberDupStats reports how many parameter members repeated an existing
// (parent, key) pair, plus the keys that repeated most.
func LogMemberDupStats(tag string) {
	if !memberDupEnabled {
		return
	}
	stats := &globalMemberDupStats
	stats.mu.Lock()
	total := stats.total.Load()
	distinct := stats.distinct.Load()
	repeated := int64(0)
	type entry struct {
		key   memberDupKey
		count int64
	}
	entries := make([]entry, 0, len(stats.seen))
	for k, v := range stats.seen {
		if v > 1 {
			repeated++
			entries = append(entries, entry{key: k, count: v})
		}
	}
	type textCount struct {
		text  string
		count int64
	}
	texts := make([]textCount, 0, len(stats.topKeys))
	for text, count := range stats.topKeys {
		texts = append(texts, textCount{text: text, count: count})
	}
	capped := stats.capped
	stats.mu.Unlock()

	sort.Slice(entries, func(i, j int) bool { return entries[i].count > entries[j].count })
	sort.Slice(texts, func(i, j int) bool { return texts[i].count > texts[j].count })
	if len(texts) > 5 {
		texts = texts[:5]
	}
	top := make([]string, 0, len(texts))
	for _, t := range texts {
		top = append(top, fmt.Sprintf("%s=%d", t.text, t.count))
	}
	if len(entries) > 5 {
		entries = entries[:5]
	}
	topPairs := make([]string, 0, len(entries))
	for _, e := range entries {
		topPairs = append(topPairs, fmt.Sprintf("parent=%d key=%s count=%d", e.key.parent, e.key.text, e.count))
	}
	if len(top) > 8 {
		top = top[:8]
	}
	ratio := 0.0
	if total > 0 {
		ratio = float64(total-distinct) / float64(total)
	}
	log.Errorf("[ssa-member-dup] %s total=%d distinct=%d repeated_pairs=%d duplicate_ratio=%.3f sampled_capped=%v top_texts=[%s] top_pairs=[%s]",
		tag, total, distinct, repeated, ratio, capped,
		strings.Join(top, ", "), strings.Join(topPairs, " | "))
}

// LogMemberDupStats reports the counters for this program. They are process
// wide, because a compile shares one program tree.
func (prog *Program) LogMemberDupStats(tag string) { LogMemberDupStats(tag) }

var memberDupReporterOnce sync.Once

// startMemberDupReporter logs the live counters every minute. A batch that
// explodes never reaches its own barrier line, so the summary must be
// printable while it runs.
func startMemberDupReporter() {
	if !memberDupEnabled {
		return
	}
	memberDupReporterOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(60 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				LogMemberDupStats("live")
			}
		}()
	})
}

func init() { startMemberDupReporter() }
