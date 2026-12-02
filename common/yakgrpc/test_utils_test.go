package yakgrpc

import (
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/configtest"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

var initializeTestDatabaseOnce sync.Once

// Tests in this package share one default DB. Register/import builtins only
// once, even when several test files request package-level initialization.
func initializeTestDatabase() {
	initializeTestDatabaseOnce.Do(yakit.InitialDatabase)
}

func newTestRPCClient(t *testing.T, server *Server) *Client {
	t.Helper()
	client, err := newInMemoryClient(server)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	return client
}

func newProjectTestClient(t *testing.T, models ...any) *Client {
	t.Helper()
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.AutoMigrate(models...).Error)
	return newTestRPCClient(t, &Server{projectDatabase: db})
}

func NewLocalClientAndServerWithTempDatabase(t *testing.T) (ypb.YakClient, *Server, error) {
	t.Helper()
	dir := t.TempDir()
	s, err := newServerEx(WithProfileDatabasePath(filepath.Join(dir, "profile.db")), WithProjectDatabasePath(filepath.Join(dir, "project.db")))
	if err != nil {
		return nil, nil, err
	}
	t.Cleanup(func() {
		if s.projectReadDatabase != nil {
			_ = s.projectReadDatabase.Close()
		}
		_ = s.projectDatabase.Close()
		_ = s.profileDatabase.Close()
	})
	configtest.RequirePristine(t, s.GetProfileDatabase(), nil, dir)
	client, err := newInMemoryClient(s)
	if err != nil {
		return nil, nil, err
	}
	t.Cleanup(func() { _ = client.Close() })
	return client, s, nil
}

func NewLocalClientWithTempDatabase(t *testing.T) (ypb.YakClient, error) {
	t.Helper()
	client, _, err := NewLocalClientAndServerWithTempDatabase(t)
	return client, err
}
