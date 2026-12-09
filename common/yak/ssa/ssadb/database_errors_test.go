package ssadb

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIsMissingTableError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"sqlite", errors.New("no such table: ir_consts_v1"), true},
		{"postgres text", errors.New(`pq: relation "ir_consts_v1" does not exist`), true},
		{"postgres code", errors.New(`ERROR: relation "ir_consts_v1" does not exist (SQLSTATE 42P01)`), true},
		{"mysql code", errors.New(`Error 1146 (42S02): Table 'ssa.ir_consts_v1' doesn't exist`), true},
		{"mysql text", errors.New("table ssa.ir_consts_v1 doesn't exist"), true},
		// DM localizes the text but keeps the -2106 error code.
		{"dm code", errors.New("Error -2106: 无效的表或视图名"), true},
		{"dm code english", errors.New("Error -2106: invalid table or view name"), true},
		// A missing column is a schema bug, not an optional table. It must stay
		// visible instead of being swallowed by the optional-table path.
		{"missing column", errors.New(`pq: column "ir_db_path" does not exist`), false},
		{"other error", errors.New("database is locked"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, isMissingTableError(tt.err))
		})
	}
}
