package aicommon

import (
	"fmt"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
)

type clarificationBudget struct {
	taskID      string
	replyToTool bool
}

// SetClarificationPolicy scopes questions to a runtime role/phase. It is not
// inherited by child runtimes; workers explicitly disable user interaction.
func (c *Config) SetClarificationPolicy(policy func() (allowed, blocking bool, limit int64)) {
	c.clarificationMu.Lock()
	c.clarificationPolicy = policy
	c.clarificationMu.Unlock()
}

func (c *Config) clarificationPolicyValues(replyToTool bool) (bool, bool, int64) {
	c.clarificationMu.Lock()
	if c.m != nil {
		c.m.Lock()
	}
	allowed, blocking := c.AllowRequireForUserInteract, !c.EnableGoalMode && !c.disableBlockingClarification
	policy, explicit, limit := c.clarificationPolicy, c.userInteractLimitExplicit, c.PerTaskUserInteractiveLimitedTimes
	c.clarificationMu.Unlock()
	if c.m != nil {
		c.m.Unlock()
	}
	// Tools may require multiple independent confirmations in a single task.
	// Keep the model budget separate and respect explicit and role limits.
	if limit <= 0 || (replyToTool && !explicit && limit == 1) {
		limit = 3
	}
	if policy != nil {
		roleAllowed, roleBlocking, roleLimit := policy()
		allowed, blocking = allowed && roleAllowed, blocking && roleBlocking
		if roleLimit > 0 && (!explicit || roleLimit < limit) {
			limit = roleLimit
		}
	}
	return allowed, blocking, limit
}

func (c *Config) ClarificationUsage(taskID string) (count, limit int64) {
	_, _, limit = c.clarificationPolicyValues(false)
	c.clarificationMu.Lock()
	defer c.clarificationMu.Unlock()
	return c.clarificationCounts[clarificationBudget{taskID: taskID}], limit
}

// ClarificationRoleAllowed reports whether this runtime role/phase permits user
// interaction at all, independent of whether the per-task new-question budget
// has already been consumed.
func (c *Config) ClarificationRoleAllowed() bool {
	allowed, _, _ := c.clarificationPolicyValues()
	return allowed
}

// ClarificationBlockingAllowed reports whether this runtime role/phase permits
// blocking on user replies (disabled in unattended Goal mode and EXEC phase).
func (c *Config) ClarificationBlockingAllowed() bool {
	allowed, canBlock, _ := c.clarificationPolicyValues()
	return allowed && canBlock
}

func (c *Config) checkClarificationLocked(budget clarificationBudget, blocking, allowed, canBlock bool, limit int64) error {
	if !allowed {
		return fmt.Errorf("user clarification is disabled for this runtime or planning phase; report missing information to the parent if this is a worker")
	}
	if blocking && !canBlock {
		return fmt.Errorf("blocking clarification is disabled here; use ask_for_clarification_async and continue independent work")
	}
	if c.clarificationCounts[budget] >= limit {
		if budget.replyToTool {
			return fmt.Errorf("%w (%d requests per task)", mcp.ErrElicitationLimit, limit)
		}
		return fmt.Errorf("user clarification limit (%d calls per task, shared by synchronous and asynchronous questions) reached", limit)
	}
	return nil
}

func (c *Config) CheckClarificationAllowed(taskID string, blocking bool) error {
	return c.checkClarificationAllowed(clarificationBudget{taskID: taskID}, blocking)
}

func (c *Config) checkClarificationAllowed(budget clarificationBudget, blocking bool) error {
	allowed, canBlock, limit := c.clarificationPolicyValues(budget.replyToTool)
	c.clarificationMu.Lock()
	defer c.clarificationMu.Unlock()
	return c.checkClarificationLocked(budget, blocking, allowed, canBlock, limit)
}

// AcquireClarification consumes one call (a batch of up to three questions).
// Admission is atomic, so parallel callers cannot bypass the shared task budget.
func (c *Config) AcquireClarification(taskID string, blocking bool) error {
	return c.acquireClarification(clarificationBudget{taskID: taskID}, blocking)
}

func (c *Config) acquireClarification(budget clarificationBudget, blocking bool) error {
	allowed, canBlock, limit := c.clarificationPolicyValues(budget.replyToTool)
	c.clarificationMu.Lock()
	defer c.clarificationMu.Unlock()
	if err := c.checkClarificationLocked(budget, blocking, allowed, canBlock, limit); err != nil {
		return err
	}
	if c.clarificationCounts == nil {
		c.clarificationCounts = make(map[clarificationBudget]int64)
	}
	c.clarificationCounts[budget]++
	return nil
}

// ReleaseClarification refunds a request that failed before it was emitted.
func (c *Config) ReleaseClarification(taskID string) {
	c.releaseClarification(clarificationBudget{taskID: taskID})
}

func (c *Config) releaseClarification(budget clarificationBudget) {
	c.clarificationMu.Lock()
	defer c.clarificationMu.Unlock()
	if c.clarificationCounts[budget] > 0 {
		c.clarificationCounts[budget]--
	}
}

func (c *Config) PlanClarificationSettings() (bool, int64) {
	if c.m != nil {
		c.m.Lock()
		defer c.m.Unlock()
	}
	limit := c.PlanUserInteractMaxCount
	if limit <= 0 {
		limit = 3
	}
	return c.AllowPlanUserInteract, limit
}
