package ssadb

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestUniqueIndexSpecRejectsForeignKeys guards the rule that a stored index only
// qualifies when its key parts match exactly, in order and without extra ones.
func TestUniqueIndexSpecRejectsForeignKeys(t *testing.T) {
	spec := UniqueIndexSpec{
		IndexSpec: IndexSpec{
			Name:    "ux_key",
			Table:   "t",
			Columns: []string{"program_name", "type_id"},
			Unique:  true,
		},
	}
	tests := []struct {
		name  string
		probe indexProbe
		want  bool
	}{
		{"exact", indexProbe{Unique: true, Usable: true, Parts: []string{"program_name", "type_id"}}, true},
		{"mysql prefix", indexProbe{Unique: true, Usable: true, Parts: []string{"program_name(191)", "type_id"}}, true},
		{"reversed", indexProbe{Unique: true, Usable: true, Parts: []string{"type_id", "program_name"}}, false},
		{"extra column", indexProbe{Unique: true, Usable: true, Parts: []string{"program_name", "type_id", "kind"}}, false},
		{"non unique", indexProbe{Unique: false, Usable: true, Parts: []string{"program_name", "type_id"}}, false},
		{"partial", indexProbe{Unique: true, Usable: false, Parts: []string{"program_name", "type_id"}}, false},
		{"invalid", indexProbe{Unique: true, Usable: false, Parts: []string{"program_name", "type_id"}}, false},
		{"expression part", indexProbe{Unique: true, Usable: true, Parts: []string{"program_name", "coalesce(type_id,'')"}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, spec.satisfiedByProbe(tt.probe))
		})
	}
}
