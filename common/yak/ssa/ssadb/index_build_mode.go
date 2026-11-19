package ssadb

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Index builds are the one place where SQLite writes a large amount of data
// that is derivable from rows that are already durable. Every CREATE INDEX
// copies rowids and key columns into a new B-tree, and with journaling on each
// of those pages is first appended to the WAL (or to a rollback journal) and
// fsynced. On a 10GB IR database the secondary index set is ~1GB, so the build
// writes ~1GB of WAL on top of ~1GB of index pages, and the checkpoint at the
// end copies all of it into the main file again.
//
// indexJournalModeEnv lets an operator keep the safe profile:
//
//	YAK_SSA_INDEX_JOURNAL=wal   keep WAL journaling for the build
//
// The default turns journaling off for the duration of the build.
const indexJournalModeEnv = "YAK_SSA_INDEX_JOURNAL"

// indexJournalingDisabled reports whether the build may turn journaling off.
func indexJournalingDisabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(indexJournalModeEnv))) {
	case "", "off", "none", "0", "false":
		return true
	default:
		return false
	}
}

// sqliteConnPragmaString reads a string-valued PRAGMA on one connection.
func sqliteConnPragmaString(ctx context.Context, conn *sql.Conn, pragma string) string {
	var value string
	if err := conn.QueryRowContext(ctx, pragma).Scan(&value); err != nil {
		return ""
	}
	return value
}

// sqliteConnPragmaInt reads an integer-valued PRAGMA on one connection.
func sqliteConnPragmaInt(ctx context.Context, conn *sql.Conn, pragma string) (int64, bool) {
	var value int64
	if err := conn.QueryRowContext(ctx, pragma).Scan(&value); err != nil {
		return 0, false
	}
	return value, true
}

// beginIndexBuildOnConn relaxes durability for an index build on this
// connection and returns a function that restores the previous profile.
//
// Safety: the build only writes B-tree pages that describe existing rows; no
// table row and no page of a table is modified. With journal_mode=OFF a crash
// (process kill, power loss) can leave the new index pages half written, and
// because there is no journal SQLite cannot roll that back. The recovery path
// is to drop that index and rebuild it — which is exactly this code — so the
// cost of a crash is a rebuild, not lost IR: the rows live in pages the build
// never touches. A caller that cannot tolerate a rebuild sets
// YAK_SSA_INDEX_JOURNAL=wal and gets the journaled behaviour.
//
// The function must be called on the connection that runs the DDL: SQLite
// PRAGMAs are per-connection, and pinning is the caller's job. If SQLite
// refuses to change the journal mode (another connection holds the database)
// the build continues with the current mode instead of failing.
func beginIndexBuildOnConn(ctx context.Context, conn *sql.Conn) func() {
	if conn == nil {
		return func() {}
	}
	journalMode := sqliteConnPragmaString(ctx, conn, "PRAGMA journal_mode")
	synchronous := ""
	if v, ok := sqliteConnPragmaInt(ctx, conn, "PRAGMA synchronous"); ok {
		synchronous = strconv.FormatInt(v, 10)
	}
	autocheckpoint, _ := sqliteConnPragmaInt(ctx, conn, "PRAGMA wal_autocheckpoint")
	cacheSize, _ := sqliteConnPragmaInt(ctx, conn, "PRAGMA cache_size")
	tempStore := ""
	if v, ok := sqliteConnPragmaInt(ctx, conn, "PRAGMA temp_store"); ok {
		tempStore = strconv.FormatInt(v, 10)
	}

	switched := ""
	if indexJournalingDisabled() {
		switched = sqliteConnPragmaString(ctx, conn, "PRAGMA journal_mode=OFF")
	}
	_, _ = conn.ExecContext(ctx, "PRAGMA synchronous=OFF")
	_, _ = conn.ExecContext(ctx, "PRAGMA wal_autocheckpoint=0")
	_, _ = conn.ExecContext(ctx, "PRAGMA cache_size=-1048576")

	log.Infof(
		"index build mode: journal=%s (off requested=%t) synchronous=OFF cache=1GiB",
		firstNonEmpty(strings.ToLower(switched), journalMode), indexJournalingDisabled(),
	)
	started := time.Now()
	return func() {
		// Restore the journal mode first: it is the database-level setting and
		// also decides how the following PRAGMAs are interpreted. Switching
		// back needs an exclusive moment; a pooled connection that is still
		// finishing a read makes SQLite answer with the old mode instead of an
		// error, so retry and report the mode that actually took effect.
		if journalMode != "" {
			restored := ""
			for attempt := 0; attempt < 5; attempt++ {
				restored = sqliteConnPragmaString(ctx, conn, "PRAGMA journal_mode="+journalMode)
				if strings.EqualFold(restored, journalMode) {
					break
				}
				time.Sleep(time.Duration(attempt+1) * 20 * time.Millisecond)
			}
			if !strings.EqualFold(restored, journalMode) {
				log.Warnf("index build mode: journal mode is %q after restore, wanted %q", restored, journalMode)
			}
		}
		if synchronous != "" {
			_, _ = conn.ExecContext(ctx, "PRAGMA synchronous="+synchronous)
		} else {
			_, _ = conn.ExecContext(ctx, "PRAGMA synchronous=FULL")
		}
		if autocheckpoint > 0 {
			_, _ = conn.ExecContext(ctx, fmt.Sprintf("PRAGMA wal_autocheckpoint=%d", autocheckpoint))
		} else {
			_, _ = conn.ExecContext(ctx, "PRAGMA wal_autocheckpoint=20000")
		}
		if cacheSize != 0 {
			_, _ = conn.ExecContext(ctx, fmt.Sprintf("PRAGMA cache_size=%d", cacheSize))
		}
		if tempStore != "" {
			_, _ = conn.ExecContext(ctx, "PRAGMA temp_store="+tempStore)
		}
		log.Infof("index build mode restored in %s", time.Since(started))
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
