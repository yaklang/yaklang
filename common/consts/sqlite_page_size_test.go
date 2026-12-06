package consts

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSQLitePageSizeOnFirstOpen(t *testing.T) {
	for _, size := range []int{0, 4096} {
		path := filepath.Join(t.TempDir(), "project.db")
		if size != 0 {
			raw, err := sql.Open("sqlite3", path)
			require.NoError(t, err)
			_, err = raw.Exec("PRAGMA page_size=4096; CREATE TABLE legacy(v); INSERT INTO legacy VALUES (7)")
			require.NoError(t, err)
			require.NoError(t, raw.Close())
		}
		db, err := createAndConfigDatabase(path, SQLite)
		require.NoError(t, err)
		var actual int
		require.NoError(t, db.DB().QueryRow("PRAGMA page_size").Scan(&actual))
		if size == 0 {
			require.Equal(t, 16384, actual)
		} else {
			require.Equal(t, size, actual)
			var value int
			require.NoError(t, db.DB().QueryRow("SELECT v FROM legacy").Scan(&value))
			require.Equal(t, 7, value)
		}
		require.NoError(t, db.Close())
	}
}
