package project

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

var (
	fixtureDatabase  string
	fixtureProjectID string
)

func TestMain(m *testing.M) {
	code := func() int {
		dir, err := os.MkdirTemp("", "reify-project-fixture-")
		if err != nil {
			fmt.Fprintln(os.Stderr, "fixture dir:", err)
			return 1
		}
		defer os.RemoveAll(dir)
		executable, err := os.Executable()
		if err != nil {
			fmt.Fprintln(os.Stderr, "fixture executable:", err)
			return 1
		}
		store, err := OpenStore(dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fixture store:", err)
			return 1
		}
		project, err := store.Import(context.Background(), executable)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fixture import:", err)
			return 1
		}
		fixtureDatabase = project.DatabasePath()
		fixtureProjectID = project.ID()
		if err := project.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "fixture close:", err)
			return 1
		}
		return m.Run()
	}()
	os.Exit(code)
}

type countingAnalyzer struct {
	calls atomic.Int64
	delay time.Duration
}

func (c *countingAnalyzer) Analyze(ctx context.Context, req AnalyzeRequest) (*AnalyzeResult, error) {
	c.calls.Add(1)
	if c.delay > 0 {
		select {
		case <-time.After(c.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return defaultAnalyzer{}.Analyze(ctx, req)
}

func (c *countingAnalyzer) Calls() int64 { return c.calls.Load() }

// copyFixtureDatabase copies the imported project into a fresh store so each
// test owns its derived-layer state.
func copyFixtureDatabase(t *testing.T) (string, string) {
	t.Helper()
	if fixtureDatabase == "" {
		t.Fatal("fixture database was not created")
	}
	dir := t.TempDir()
	data, err := os.ReadFile(fixtureDatabase)
	if err != nil {
		t.Fatalf("read fixture database: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, fixtureProjectID+".sqlite"), data, 0o600); err != nil {
		t.Fatalf("write fixture database: %v", err)
	}
	return dir, fixtureProjectID
}

func openFixtureProject(t *testing.T, dir, id string, opts ...Option) *Project {
	t.Helper()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	project, err := store.OpenID(context.Background(), id, opts...)
	if err != nil {
		t.Fatalf("open project: %v", err)
	}
	t.Cleanup(func() { _ = project.Close() })
	return project
}

func newTestProject(t *testing.T, opts ...Option) *Project {
	t.Helper()
	dir, id := copyFixtureDatabase(t)
	return openFixtureProject(t, dir, id, opts...)
}

// pickTestFunction returns a bounded function whose name contains needle.
func pickTestFunction(t *testing.T, project *Project, needle string) Function {
	t.Helper()
	page, err := project.Functions(context.Background(), FunctionQuery{NameContains: needle, Limit: 20})
	if err != nil {
		t.Fatalf("list functions: %v", err)
	}
	if len(page.Items) == 0 {
		t.Fatalf("no function matches %q", needle)
	}
	for _, function := range page.Items {
		if function.Size >= 16 {
			return function
		}
	}
	return page.Items[0]
}
