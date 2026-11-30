package ssaapi

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// isolateFrontendKinds replaces the global registry for one test. Tests in
// this package run sequentially, and ssa_compile (which registers the real
// kinds) is not linked here.
func isolateFrontendKinds(t *testing.T) {
	t.Helper()
	frontendKindMu.Lock()
	saved := frontendKindRegistrations
	frontendKindRegistrations = make(map[ssaconfig.FrontendKind][]FrontendKindRegistration)
	frontendKindMu.Unlock()
	t.Cleanup(func() {
		frontendKindMu.Lock()
		frontendKindRegistrations = saved
		frontendKindMu.Unlock()
	})
}

func registerTestKinds(t *testing.T) {
	t.Helper()
	isELF := func(_ context.Context, path string) (bool, error) {
		raw, err := os.ReadFile(path)
		if err != nil || len(raw) < 4 {
			return false, nil
		}
		return string(raw[:4]) == "\x7fELF", nil
	}
	require.NoError(t, RegisterFrontendKind(FrontendKindRegistration{
		Kind:     ssaconfig.FrontendKindSource,
		Describe: "test source",
	}))
	require.NoError(t, RegisterFrontendKind(FrontendKindRegistration{
		Kind:     ssaconfig.FrontendKindBinary,
		Subtype:  "native",
		Language: ssaconfig.C,
		Match:    isELF,
		Describe: "test native",
	}))
}

func minimalELFFile(t *testing.T, dir string) string {
	t.Helper()
	raw := make([]byte, 64)
	copy(raw, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	binary.LittleEndian.PutUint16(raw[16:], 2)
	binary.LittleEndian.PutUint16(raw[18:], 62)
	binary.LittleEndian.PutUint32(raw[20:], 1)
	path := filepath.Join(dir, "sample.bin")
	require.NoError(t, os.WriteFile(path, raw, 0o644))
	return path
}

func TestRegisterFrontendKindValidation(t *testing.T) {
	isolateFrontendKinds(t)

	require.Error(t, RegisterFrontendKind(FrontendKindRegistration{Kind: "unknown"}),
		"unknown top-level kind")
	require.Error(t, RegisterFrontendKind(FrontendKindRegistration{Kind: ssaconfig.FrontendKindBinary}),
		"binary registration needs a subtype")
	require.Error(t, RegisterFrontendKind(FrontendKindRegistration{Kind: ssaconfig.FrontendKindSource, Subtype: "native"}),
		"source kind has no subtypes")

	registerTestKinds(t)
	require.Error(t, RegisterFrontendKind(FrontendKindRegistration{
		Kind: ssaconfig.FrontendKindBinary, Subtype: "native",
	}), "duplicate (kind, subtype) must be rejected")

	kinds := FrontendKindsWithRegistrations()
	require.Equal(t, []ssaconfig.FrontendKind{ssaconfig.FrontendKindSource, ssaconfig.FrontendKindBinary}, kinds)
	require.Len(t, FrontendKindRegistrations(ssaconfig.FrontendKindBinary), 1)
}

func TestMatchBinaryInput(t *testing.T) {
	isolateFrontendKinds(t)
	registerTestKinds(t)

	dir := t.TempDir()
	elf := minimalELFFile(t, dir)
	text := filepath.Join(dir, "notes.txt")
	require.NoError(t, os.WriteFile(text, []byte("plain text"), 0o644))

	reg, err := MatchBinaryInput(context.Background(), elf)
	require.NoError(t, err)
	require.NotNil(t, reg)
	require.Equal(t, "native", reg.Subtype)

	reg, err = MatchBinaryInput(context.Background(), text)
	require.NoError(t, err)
	require.Nil(t, reg)
}

func TestResolveFrontendKindPlansDefaultIsSourceOnly(t *testing.T) {
	isolateFrontendKinds(t)
	registerTestKinds(t)

	dir := t.TempDir()
	target := filepath.Join(dir, "src")
	require.NoError(t, os.MkdirAll(target, 0o755))

	plans, err := ResolveFrontendKindPlans(context.Background(), nil, target)
	require.NoError(t, err)
	require.Len(t, plans, 1)
	require.Equal(t, ssaconfig.FrontendKindSource, plans[0].Kind)
	require.True(t, plans[0].Run)
	require.False(t, plans[0].HideArchives)
}

func TestResolveFrontendKindPlansBinaryClaimsFile(t *testing.T) {
	isolateFrontendKinds(t)
	registerTestKinds(t)

	elf := minimalELFFile(t, t.TempDir())
	plans, err := ResolveFrontendKindPlans(context.Background(),
		[]ssaconfig.FrontendKind{ssaconfig.FrontendKindSource, ssaconfig.FrontendKindBinary}, elf)
	require.NoError(t, err)
	require.Len(t, plans, 2)

	require.Equal(t, ssaconfig.FrontendKindSource, plans[0].Kind)
	require.False(t, plans[0].Run, "the binary kind claims the file")
	require.Contains(t, plans[0].Reason, "binary")

	require.Equal(t, ssaconfig.FrontendKindBinary, plans[1].Kind)
	require.True(t, plans[1].Run)
	require.Equal(t, "native", plans[1].Subtype)
	require.Equal(t, ssaconfig.C, plans[1].Language)
}

func TestResolveFrontendKindPlansNonBinaryFileKeepsSource(t *testing.T) {
	isolateFrontendKinds(t)
	registerTestKinds(t)

	dir := t.TempDir()
	target := filepath.Join(dir, "notes.txt")
	require.NoError(t, os.WriteFile(target, []byte("plain text"), 0o644))

	plans, err := ResolveFrontendKindPlans(context.Background(),
		[]ssaconfig.FrontendKind{ssaconfig.FrontendKindSource, ssaconfig.FrontendKindBinary}, target)
	require.NoError(t, err)
	require.True(t, plans[0].Run)
	require.False(t, plans[1].Run)
	require.Contains(t, plans[1].Reason, "does not match")
}

func TestResolveFrontendKindPlansDirectoryHidesArchives(t *testing.T) {
	isolateFrontendKinds(t)
	registerTestKinds(t)

	target := t.TempDir()
	plans, err := ResolveFrontendKindPlans(context.Background(),
		[]ssaconfig.FrontendKind{ssaconfig.FrontendKindSource, ssaconfig.FrontendKindBinary}, target)
	require.NoError(t, err)
	require.Len(t, plans, 2)
	require.True(t, plans[0].Run)
	require.True(t, plans[0].HideArchives, "archives in the tree belong to the binary kind")
	require.True(t, plans[1].Run, "a directory is discovered by the binary walk")
}

func TestResolveFrontendKindPlansUnavailableKind(t *testing.T) {
	isolateFrontendKinds(t)
	registerTestKinds(t)

	_, err := ResolveFrontendKindPlans(context.Background(),
		[]ssaconfig.FrontendKind{ssaconfig.FrontendKindSource, "jar"}, t.TempDir())
	require.Error(t, err, "an unknown kind must not be silently skipped")
}

func TestResolveFrontendKindPlansRemoteTargetSkipsBinary(t *testing.T) {
	isolateFrontendKinds(t)
	registerTestKinds(t)

	plans, err := ResolveFrontendKindPlans(context.Background(),
		[]ssaconfig.FrontendKind{ssaconfig.FrontendKindSource, ssaconfig.FrontendKindBinary},
		"https://example.com/repo.git")
	require.NoError(t, err)
	require.True(t, plans[0].Run)
	require.False(t, plans[1].Run)
	require.Contains(t, plans[1].Reason, "remote")
}
