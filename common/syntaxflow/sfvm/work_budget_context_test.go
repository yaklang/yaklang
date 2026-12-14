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
