package ssaconfig

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseFrontendKind(t *testing.T) {
	cases := []struct {
		raw      string
		expected FrontendKind
	}{
		{"", FrontendKindSource},
		{"source", FrontendKindSource},
		{"LANGUAGE", FrontendKindSource},
		{" language ", FrontendKindSource},
		{"binary", FrontendKindBinary},
		{"BIN", FrontendKindBinary},
	}
	for _, c := range cases {
		got, err := ParseFrontendKind(c.raw)
		require.NoError(t, err, "raw=%q", c.raw)
		require.Equal(t, c.expected, got, "raw=%q", c.raw)
	}

	_, err := ParseFrontendKind("jar")
	require.Error(t, err, "java archives are a binary subtype, not a top-level kind")
}

func TestFrontendKindDefaultsToSource(t *testing.T) {
	cfg, err := New(ModeAll)
	require.NoError(t, err)
	require.Equal(t, FrontendKindSource, cfg.GetFrontendKind())
	require.Equal(t, []FrontendKind{FrontendKindSource}, cfg.GetFrontendKinds())
}

func TestFrontendKindOptions(t *testing.T) {
	cfg, err := New(ModeAll, WithFrontendKind(FrontendKindBinary))
	require.NoError(t, err)
	require.Equal(t, FrontendKindBinary, cfg.GetFrontendKind())
	require.Equal(t, []FrontendKind{FrontendKindSource}, cfg.GetFrontendKinds(),
		"a per-compile kind must not silently change the requested scan kinds")

	cfg, err = New(ModeAll, WithFrontendKinds(FrontendKindSource, FrontendKindBinary, FrontendKindBinary))
	require.NoError(t, err)
	require.Equal(t, []FrontendKind{FrontendKindSource, FrontendKindBinary}, cfg.GetFrontendKinds())

	cfg, err = New(ModeAll, WithFrontendKinds())
	require.NoError(t, err)
	require.Equal(t, []FrontendKind{FrontendKindSource}, cfg.GetFrontendKinds())

	_, err = New(ModeAll, WithFrontendKind("nope"))
	require.Error(t, err)
}

func TestFrontendKindJSONRoundTrip(t *testing.T) {
	cfg, err := New(ModeAll,
		WithFrontendKinds(FrontendKindSource, FrontendKindBinary),
		WithFrontendKind(FrontendKindBinary),
	)
	require.NoError(t, err)

	raw, err := cfg.ToJSONRaw()
	require.NoError(t, err)

	loaded, err := NewCLIScanConfig(WithJsonRawConfig(raw))
	require.NoError(t, err)
	require.Equal(t, FrontendKindBinary, loaded.GetFrontendKind())
	require.Equal(t, []FrontendKind{FrontendKindSource, FrontendKindBinary}, loaded.GetFrontendKinds())
}

func TestFrontendKindJSONRejectsUnknownKind(t *testing.T) {
	raw := []byte(`{"Frontend":{"include":["source","jar"]}}`)
	_, err := NewCLIScanConfig(WithJsonRawConfig(raw))
	require.Error(t, err, "a misspelled kind must not degrade to source")

	raw = []byte(`{"Frontend":{"kind":"binary"}}`)
	cfg, err := NewCLIScanConfig(WithJsonRawConfig(raw))
	require.NoError(t, err)
	require.Equal(t, FrontendKindBinary, cfg.GetFrontendKind())
}

func TestNormalizeFrontendKind(t *testing.T) {
	require.Equal(t, FrontendKindSource, NormalizeFrontendKind(""))
	require.Equal(t, FrontendKindBinary, NormalizeFrontendKind(FrontendKindBinary))
	require.True(t, FrontendKind("").IsSource())
	require.False(t, FrontendKindBinary.IsSource())
	require.Equal(t, []FrontendKind{FrontendKindSource, FrontendKindBinary}, GetAllFrontendKinds())
}
