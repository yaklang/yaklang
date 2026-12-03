package consts

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/yakitenv"
)

// TestTestDatabaseIsolationError locks the guard that stops a test binary from
// opening the developer's real Yakit databases.
func TestTestDatabaseIsolationError(t *testing.T) {
	realHome := yakitenv.DefaultHome()
	if realHome == "" {
		t.Skip("user home directory is not configured")
	}
	require.Error(t, testDatabaseIsolationError("profile", filepath.Join(realHome, YAK_PROFILE_PLUGIN_DB_NAME_RECOVERED)))
	require.Error(t, testDatabaseIsolationError("project", filepath.Join(realHome, YAK_PROJECT_DATA_DB_NAME_RECOVERED)))

	require.NoError(t, testDatabaseIsolationError("profile", filepath.Join(t.TempDir(), "profile.db")))
	require.NoError(t, testDatabaseIsolationError("profile", ""))
}

func TestPathWithinDir(t *testing.T) {
	base := filepath.Join(t.TempDir(), "home")
	require.True(t, pathWithinDir(base, base))
	require.True(t, pathWithinDir(base, filepath.Join(base, "nested", "db.sqlite")))
	require.False(t, pathWithinDir(base, filepath.Join(base, "..", "outside.db")))
	require.False(t, pathWithinDir("", filepath.Join(base, "db.sqlite")))
	require.False(t, pathWithinDir(base, ""))
}

// TestTestDatabaseIsolationPanicsInChild proves the guard is wired into lazy
// database initialization: a child test process whose database name is pinned
// to the (simulated) user home must fail instead of opening real data.
func TestTestDatabaseIsolationPanicsInChild(t *testing.T) {
	if os.Getenv("YAK_TEST_ISOLATION_GUARD_CHILD") == "1" {
		fakeHome := os.Getenv("YAK_TEST_ISOLATION_FAKE_HOME")
		defer func() {
			recovered := recover()
			if recovered == nil {
				fmt.Println("isolation guard did not refuse the production database")
				os.Exit(2)
			}
			fmt.Println(recovered)
			os.Exit(0)
		}()
		// Simulate a test process that pins the profile database by absolute
		// path, which bypasses YAKIT_HOME isolation.
		resetYakitDatabaseForBindTest(t)
		SetDefaultYakitProfileDatabaseName(filepath.Join(fakeHome, "yakit-projects", "yakit-profile-plugin.db"))
		initYakitDatabase()
		return
	}

	fakeHome := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(fakeHome, "yakit-projects"), 0o700))

	executable, err := os.Executable()
	require.NoError(t, err)
	cmd := exec.Command(executable, "-test.run=^TestTestDatabaseIsolationPanicsInChild$", "-test.count=1")
	cmd.Env = append(os.Environ(),
		"YAK_TEST_ISOLATION_GUARD_CHILD=1",
		"YAK_TEST_ISOLATION_FAKE_HOME="+fakeHome,
		"HOME="+fakeHome,
		"USERPROFILE="+fakeHome,
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child failed unexpectedly: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "refusing to open the real Yakit profile database") {
		t.Fatalf("isolation guard did not fire:\n%s", output)
	}
}
