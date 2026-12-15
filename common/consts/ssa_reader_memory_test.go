package consts

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSSAReaderMemoryBudget(t *testing.T) {
	RegisterDriverOnce.Do(registerDriver)
	previous := debug.SetMemoryLimit(-1)
	defer debug.SetMemoryLimit(previous)
	for _, tc := range []struct {
		label string
		limit int64
		cache int
		mmap  int
	}{
		{"small", 2560 << 20, -8192, 0},
		{"edge", 4 << 30, -8192, 0},
		{"large", 8 << 30, -32768, 256 << 20},
	} {
		t.Run(tc.label, func(t *testing.T) {
			debug.SetMemoryLimit(tc.limit)
			profile, err := shardProfile(filepath.Join(t.TempDir(), "test.db"), false)
			require.NoError(t, err)
			require.Contains(t, profile.initSQL, fmt.Sprintf("PRAGMA mmap_size=%d;", tc.mmap))
			path := filepath.Join(t.TempDir(), "program.db")
			db, err := sql.Open(SQLiteExtend, path)
			require.NoError(t, err)
			_, err = db.Exec("CREATE TABLE records (id INTEGER PRIMARY KEY); INSERT INTO records VALUES(9)")
			require.NoError(t, err)
			require.NoError(t, db.Close())

			verify := func(t *testing.T, pool *sql.DB) {
				t.Helper()
				for i := 0; i < 4; i++ {
					ctx := context.Background()
					conn, err := pool.Conn(ctx)
					require.NoError(t, err)
					defer conn.Close()
					var cache, mmap, id int
					require.NoError(t, conn.QueryRowContext(ctx, "PRAGMA cache_size").Scan(&cache))
					require.Equal(t, tc.cache, cache)
					// SQLite can be compiled with mmap disabled or with a lower ceiling.
					err = conn.QueryRowContext(ctx, "PRAGMA mmap_size").Scan(&mmap)
					if err != sql.ErrNoRows {
						require.NoError(t, err)
						require.GreaterOrEqual(t, mmap, 0)
						require.LessOrEqual(t, mmap, tc.mmap)
					}
					require.NoError(t, conn.QueryRowContext(ctx, "SELECT id FROM records").Scan(&id))
					require.Equal(t, 9, id)
					_, err = conn.ExecContext(ctx, "UPDATE records SET id=1")
					require.Error(t, err)
				}
			}
			writer, err := OpenSSAProgramShard(path, true)
			require.NoError(t, err)
			defer writer.Close()
			require.NoError(t, SealSSAProgramShard(writer, path))
			verify(t, writer.DB())
			reader, err := OpenSSAProgramShard(path, false)
			require.NoError(t, err)
			defer reader.Close()
			verify(t, reader.DB())
		})
	}
}
