package ssadb

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseIndexKeyList(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{
			name: "sqlite statement",
			in:   `CREATE UNIQUE INDEX "ux" ON "t" (program_name, COALESCE("variable_name", ''))`,
			want: []string{"program_name", `COALESCE("variable_name", '')`},
		},
		{
			name: "postgres statement",
			in:   `CREATE UNIQUE INDEX ux ON public.t USING btree (program_name, COALESCE(variable_name, ''::text))`,
			want: []string{"program_name", `COALESCE(variable_name, ''::text)`},
		},
		{
			name: "nested call and prefix length",
			in:   "CREATE INDEX `ux` ON `t` (`a`(191), lower(`b`))",
			want: []string{"`a`(191)", "lower(`b`)"},
		},
		{
			name: "no key list",
			in:   "not an index",
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, parseIndexKeyList(tt.in))
		})
	}
}

// TestNormalizeKeyPart folds the three dialect spellings of the same key part
// into one comparable form.
func TestNormalizeKeyPart(t *testing.T) {
	for _, spelling := range []string{
		`COALESCE("variable_name", '')`,
		`COALESCE(variable_name, ''::text)`,
		"coalesce(`variable_name`,_utf8mb4'')",
		`COALESCE( variable_name, '' :: character varying )`,
	} {
		require.Equal(t, "coalesce(variable_name,'')", normalizeKeyPart(spelling), spelling)
	}
	require.Equal(t, "program_name(191)", normalizeKeyPart("`PROGRAM_NAME`(191)"))
}
