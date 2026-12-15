package sfvm

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestConfigPublishesWorkBudgetOnContext guards the bridge used by
// program-wide value searches: those only receive the frame context, so a
// budget attached to the config must also be visible there.
func TestConfigPublishesWorkBudgetOnContext(t *testing.T) {
	budget := NewRuleWorkBudget(10, nil)
	config := NewConfig(WithContext(context.Background()))

	WithWorkBudget(budget)(config)
	require.Same(t, budget, WorkBudgetFromContext(config.GetContext()))

	// Replacing the context must keep the same budget published.
	WithContext(context.WithValue(context.Background(), struct{}{}, "x"))(config)
	require.Same(t, budget, WorkBudgetFromContext(config.GetContext()))

	// Clearing the budget must also clear the context value, otherwise a
	// sibling query that reuses the config would charge a budget its owner has
	// already released.
	WithWorkBudget(nil)(config)
	require.Nil(t, WorkBudgetFromContext(config.GetContext()))
	require.Nil(t, WorkBudgetFromContext(nil))
	require.Nil(t, WorkBudgetFromContext(context.Background()))
}

// TestWithContextRestoresSavedContextIdentity pins the shared-VM restore
// contract: without a budget the context is stored as-is, so a caller that
// saved GetContext() can put it back by identity. A budget must still be
// published on the installed context, and restoring a context whose budget the
// config no longer owns must not resurrect it.
func TestWithContextRestoresSavedContextIdentity(t *testing.T) {
	base := context.Background()
	config := NewConfig(WithContext(base))
	require.Equal(t, base, config.GetContext(), "an unbudgeted context must not be wrapped")

	// The restore path of a nested/shared query.
	child := context.WithValue(base, struct{}{}, "child")
	WithContext(child)(config)
	WithContext(base)(config)
	require.Equal(t, base, config.GetContext())

	// With a budget the context must still expose it.
	budget := NewRuleWorkBudget(10, nil)
	WithWorkBudget(budget)(config)
	WithContext(child)(config)
	require.NotEqual(t, child, config.GetContext())
	require.Same(t, budget, WorkBudgetFromContext(config.GetContext()))

	// Restoring the exact saved context, which already carries the budget,
	// keeps its identity instead of nesting another valueCtx.
	saved := config.GetContext()
	WithContext(child)(config)
	WithContext(saved)(config)
	require.Equal(t, saved, config.GetContext())

	// Clearing the budget and restoring an outer context that still carries it
	// must not inherit that stale budget. The context is necessarily wrapped to
	// shadow the value, so identity is not expected here.
	WithWorkBudget(nil)(config)
	outer := WithWorkBudgetContext(base, budget)
	WithContext(outer)(config)
	require.Nil(t, WorkBudgetFromContext(config.GetContext()))
}
