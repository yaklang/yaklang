package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/log"
)

func TestProbeErrorDetailRedactsPassword(t *testing.T) {
	const password = "probe-fixture-secret"
	scheduler := Scheduler{Prober: ProberFunc(func(_ context.Context, _ Target, cred Credential, _ Options) Result {
		return Result{Outcome: OutcomeUnknown, Err: ErrIO, ErrDetail: "fixture diagnostic " + cred.Password}
	})}
	result := scheduler.probeWithRecover(context.Background(), Combination{
		Target: "fixture.invalid", Password: password,
	})
	require.Equal(t, "fixture diagnostic <redacted>", result.ErrDetail)
	require.NotContains(t, result.String(), password)

	result = scheduler.probeWithRecover(context.Background(), Combination{
		Target: "fixture.invalid:" + password, Password: password,
	})
	require.Equal(t, ErrProtocolParse, result.Err)
	require.Contains(t, result.ErrDetail, "<redacted>")
	require.NotContains(t, result.ErrDetail, password)
}

func TestRecoveredPanicsSuppressDiagnosticPayload(t *testing.T) {
	const marker = "panic-fixture-secret"
	logPath := filepath.Join(t.TempDir(), "diagnostics.log")
	file, err := os.Create(logPath)
	require.NoError(t, err)
	log.SetOutput(file)
	t.Cleanup(func() {
		log.SetOutput(os.Stderr)
		_ = file.Close()
	})

	scheduler := Scheduler{
		Protocol: "fixture",
		Prober:   ProberFunc(func(context.Context, Target, Credential, Options) Result { panic(marker) }),
		Sink:     func(Result) { panic(marker) },
	}
	result := scheduler.probeWithRecover(context.Background(), Combination{Target: "fixture.invalid"})
	require.Equal(t, ErrPanic, result.Err)
	require.NotContains(t, result.ErrDetail, marker)
	require.NotContains(t, result.ErrDetail, "stack:")
	scheduler.safeSink(&result)

	raw, err := os.ReadFile(logPath)
	require.NoError(t, err)
	diagnostics := string(raw)
	require.Contains(t, diagnostics, "brute probe panic")
	require.Contains(t, diagnostics, "brute result sink panic")
	require.Contains(t, diagnostics, "stack:")
	require.NotContains(t, diagnostics, marker)
}
