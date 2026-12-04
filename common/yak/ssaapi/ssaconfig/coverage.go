package ssaconfig

import "sync"

// InputCoverage reports how much of one scan input produced a program. It is a
// generic record, not a binary-only type: any frontend that can enumerate its
// inputs may return one per input, and a frontend that cannot enumerate them
// returns none.
//
// Scanned counts members that produced scannable source, including degraded
// ones. Failed counts members that produced none, such as a class-file version
// the decompiler rejects and replaces with a comment. Excluded counts
// intentional skips. Partial is true when any member failed or was degraded. An
// input that yields no scannable source still returns a record with Scanned 0,
// so a batch scan can name every input it attempted.
type InputCoverage struct {
	Input    string   `json:"input"`
	Language string   `json:"language"`
	Scanned  int      `json:"scanned"`
	Excluded int      `json:"excluded"`
	Failed   int      `json:"failed"`
	Reasons  []string `json:"reasons,omitempty"`
	Partial  bool     `json:"partial"`
}

// InputCoverageCollector records one input while a frontend reads it. A
// frontend records each member once; repeated reads do not double count.
type InputCoverageCollector struct {
	input    string
	language string

	mu       sync.Mutex
	seen     map[string]struct{}
	scanned  int
	excluded int
	failed   int
	degraded int
	reasons  []string
}

// NewInputCoverageCollector starts a collector for one input.
func NewInputCoverageCollector(input, language string) *InputCoverageCollector {
	return &InputCoverageCollector{
		input:    input,
		language: language,
		seen:     make(map[string]struct{}),
	}
}

func (c *InputCoverageCollector) begin(member string) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.seen[member]; ok {
		return false
	}
	c.seen[member] = struct{}{}
	return true
}

// RecordScanned counts a member whose source is complete.
func (c *InputCoverageCollector) RecordScanned(member string) {
	if !c.begin(member) {
		return
	}
	c.mu.Lock()
	c.scanned++
	c.mu.Unlock()
}

// RecordDegraded counts a member that produced usable but partial source.
func (c *InputCoverageCollector) RecordDegraded(member, reason string) {
	if !c.begin(member) {
		return
	}
	c.mu.Lock()
	c.scanned++
	c.degraded++
	if reason != "" {
		c.reasons = append(c.reasons, reason)
	}
	c.mu.Unlock()
}

// RecordExcluded counts a member skipped on purpose. It does not make the
// input partial.
func (c *InputCoverageCollector) RecordExcluded(member string) {
	if !c.begin(member) {
		return
	}
	c.mu.Lock()
	c.excluded++
	c.mu.Unlock()
}

// RecordFailed counts a member that produced no scannable source.
func (c *InputCoverageCollector) RecordFailed(member, reason string) {
	if !c.begin(member) {
		return
	}
	c.mu.Lock()
	c.failed++
	if reason != "" {
		c.reasons = append(c.reasons, reason)
	}
	c.mu.Unlock()
}

// Coverage returns a snapshot of the collected record.
func (c *InputCoverageCollector) Coverage() InputCoverage {
	if c == nil {
		return InputCoverage{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return InputCoverage{
		Input:    c.input,
		Language: c.language,
		Scanned:  c.scanned,
		Excluded: c.excluded,
		Failed:   c.failed,
		Reasons:  append([]string(nil), c.reasons...),
		Partial:  c.failed > 0 || c.degraded > 0,
	}
}

const inputCoverageCollectorKey = "ssa/input-coverage-collector"

// WithInputCoverageCollector attaches a collector to the compile that opens
// the input. The frontend that reads the input fills it per member.
func WithInputCoverageCollector(collector *InputCoverageCollector) Option {
	return func(c *Config) error {
		if c == nil || collector == nil {
			return nil
		}
		c.SetExtraInfo(inputCoverageCollectorKey, collector)
		return nil
	}
}

// GetInputCoverageCollector returns the collector attached to the compile.
func (c *Config) GetInputCoverageCollector() *InputCoverageCollector {
	if c == nil {
		return nil
	}
	values, ok := c.GetExtraInfo(inputCoverageCollectorKey)
	if !ok || len(values) == 0 {
		return nil
	}
	collector, _ := values[len(values)-1].(*InputCoverageCollector)
	return collector
}
