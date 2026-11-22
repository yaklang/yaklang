package ssa

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/utils"
)

// Parameter members are 92% of the values created on a dense Go package. Two
// explanations fit: the same member is created again on every access, or the
// source really reaches that many distinct members. This counter answers the
// question with data instead of a guess; it never changes what the builder
// emits.
//
// Two identities are counted:
//   - pair: (parent object id, key text). This sees a repeat only when the very
//     same parent object gets the same key twice.
//   - path: (function name, parameter name, key chain). A rebuilt chain gets
//     fresh object ids but keeps its path, so this is the identity that shows a
//     semantic repetition.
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
	total atomic.Int64
	// sampledTotal counts the creations that were actually classified. It stops
	// once both tables are full: after that a new identity and a repeated one
	// look the same, and a ratio computed on the full counter would drift to 1.
	sampledTotal  atomic.Int64
	distinctPairs atomic.Int64
	distinctPaths atomic.Int64
	reused        atomic.Int64

	mu      sync.Mutex
	pairs   map[memberDupKey]int64
	paths   map[uint64]int64
	topKeys map[string]int64
	capped  bool
}

var globalMemberDupStats memberDupStats

func memberDupTableFull(stats *memberDupStats) bool {
	return len(stats.pairs)+len(stats.paths) >= memberDupSampleCap
}

func recordTopKey(stats *memberDupStats, text string) {
	if stats.topKeys == nil {
		stats.topKeys = make(map[string]int64, 64)
	}
	if len(stats.topKeys) < memberDupTopKeyCap {
		stats.topKeys[text]++
	}
}

// recordMemberCreation counts one parameter-member creation by both identities.
// The caller creates the value either way; only the counters change.
func recordMemberCreation(parent int64, path uint64, key Value) {
	if !memberDupEnabled || utils.IsNil(key) {
		return
	}
	text := key.String()
	if len(text) > 120 {
		text = text[:120]
	}
	stats := &globalMemberDupStats
	stats.total.Add(1)
	stats.mu.Lock()
	defer stats.mu.Unlock()
	if memberDupTableFull(stats) {
		stats.capped = true
		return
	}
	stats.sampledTotal.Add(1)

	if parent > 0 {
		if stats.pairs == nil {
			stats.pairs = make(map[memberDupKey]int64, 4096)
		}
		pair := memberDupKey{parent: parent, text: text}
		if previous, ok := stats.pairs[pair]; ok {
			stats.pairs[pair] = previous + 1
			recordTopKey(stats, text)
		} else {
			stats.pairs[pair] = 1
			stats.distinctPairs.Add(1)
		}
	}
	if path != 0 {
		if stats.paths == nil {
			stats.paths = make(map[uint64]int64, 4096)
		}
		if previous, ok := stats.paths[path]; ok {
			stats.paths[path] = previous + 1
			recordTopKey(stats, text)
		} else {
			stats.paths[path] = 1
			stats.distinctPaths.Add(1)
		}
	}
}

// memberPathRoot is the hash root of a member chain: the function and the
// parameter name.
//
// It uses the function id, not the name: the id scopes reuse to one build of
// one function. A rebuilt function gets fresh ids, and handing it a member of
// the previous build would emit stale IR.
func memberPathRoot(builder *FunctionBuilder, paramName string) uint64 {
	fnName := ""
	if builder != nil && builder.Function != nil {
		if id := builder.Function.GetId(); id > 0 {
			fnName = strconv.FormatInt(id, 10)
		} else {
			fnName = builder.Function.GetName()
		}
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(fnName))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(paramName))
	return h.Sum64()
}

// memberPathExtend appends one key text to a chain hash.
func memberPathExtend(parent uint64, keyText string) uint64 {
	if parent == 0 {
		return 0
	}
	h := fnv.New64a()
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], parent)
	_, _ = h.Write(buf[:])
	_, _ = h.Write([]byte(keyText))
	return h.Sum64()
}

// LogMemberDupStats reports repeats for both identities plus the keys that
// repeated most.
func LogMemberDupStats(tag string) {
	if !memberDupEnabled {
		return
	}
	stats := &globalMemberDupStats
	stats.mu.Lock()
	total := stats.total.Load()
	sampledTotal := stats.sampledTotal.Load()
	distinctPairs := stats.distinctPairs.Load()
	distinctPaths := stats.distinctPaths.Load()

	type pairEntry struct {
		key   memberDupKey
		count int64
	}
	pairEntries := make([]pairEntry, 0, 8)
	for k, v := range stats.pairs {
		if v > 1 {
			pairEntries = append(pairEntries, pairEntry{key: k, count: v})
		}
	}
	pathRepeats := int64(0)
	var maxPathRepeat int64
	pathDistinctRepeated := int64(0)
	for _, v := range stats.paths {
		if v > 1 {
			pathDistinctRepeated++
			pathRepeats += v - 1
			if v > maxPathRepeat {
				maxPathRepeat = v
			}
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

	sort.Slice(pairEntries, func(i, j int) bool { return pairEntries[i].count > pairEntries[j].count })
	sort.Slice(texts, func(i, j int) bool { return texts[i].count > texts[j].count })
	if len(texts) > 5 {
		texts = texts[:5]
	}
	top := make([]string, 0, len(texts))
	for _, t := range texts {
		top = append(top, fmt.Sprintf("%s=%d", t.text, t.count))
	}
	if len(pairEntries) > 3 {
		pairEntries = pairEntries[:3]
	}
	topPairs := make([]string, 0, len(pairEntries))
	for _, e := range pairEntries {
		topPairs = append(topPairs, fmt.Sprintf("parent=%d key=%s count=%d", e.key.parent, e.key.text, e.count))
	}

	// The ratio is only defined on the classified window. Beyond the cap a new
	// identity and a repeated one look the same, so report the unclassified
	// remainder instead of folding it into a fake ratio.
	ratio := 0.0
	if sampledTotal > 0 {
		ratio = float64(sampledTotal-distinctPaths) / float64(sampledTotal)
	}
	log.Errorf("[ssa-member-reuse] %s reused=%d total_creations=%d", tag, stats.reused.Load(), total)
	log.Errorf("[ssa-member-dup] %s total=%d classified=%d unclassified=%d distinct_pairs=%d distinct_paths=%d repeated_paths=%d repeated_path_extra=%d max_path_repeat=%d duplicate_ratio=%.3f (paths, sampled only) sampled_capped=%v top_texts=[%s] top_pairs=[%s]",
		tag, total, sampledTotal, total-sampledTotal, distinctPairs, distinctPaths,
		pathDistinctRepeated, pathRepeats, maxPathRepeat, ratio, capped,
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

// recordMemberReuse counts one access that reused an existing member.
func recordMemberReuse() {
	if !memberDupEnabled {
		return
	}
	globalMemberDupStats.reused.Add(1)
}

// reuseParameterMember returns the member this path already produced in this
// build, and records the new access position on its variable so reporting keeps
// every call site.
func (f *FunctionBuilder) reuseParameterMember(path uint64) *ParameterMember {
	if f == nil || path == 0 || len(f.paramMemberPaths) == 0 {
		return nil
	}
	existing := f.paramMemberPaths[path]
	if existing == nil {
		return nil
	}
	recordMemberReuse()
	if f.CurrentRange != nil {
		for _, variable := range existing.GetAllVariables() {
			if variable != nil {
				variable.AddRange(f.CurrentRange, false)
			}
		}
	}
	return existing
}

func (f *FunctionBuilder) rememberParameterMemberPath(path uint64, member *ParameterMember) {
	if f == nil || path == 0 || member == nil {
		return
	}
	if f.paramMemberPaths == nil {
		f.paramMemberPaths = make(map[uint64]*ParameterMember, 8)
	}
	f.paramMemberPaths[path] = member
}
