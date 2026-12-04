package iotdevfp

import (
	"bytes"
	"regexp"
	"testing"

	"github.com/davecgh/go-spew/spew"
	"github.com/stretchr/testify/require"
)

func TestIotDevRule_Match(t *testing.T) {
	var result = false
	for _, r := range append(IoTDeviceRules, ApplicationDeviceRules...) {
		match, err := r.Match([]byte(`Powered by <a href="https://www.siteserver`))
		if err != nil {
			continue
		}
		spew.Dump(match)
		result = true
	}

	if !result {
		t.FailNow()
	}
}

func TestMatchAllKeepsDefaultAndCustomMatches(t *testing.T) {
	t.Setenv("YAK_MINIREHS_CACHE", t.TempDir())
	require.NotNil(t, defaultFlagPrefilter())

	previous := ApplicationDeviceRules
	t.Cleanup(func() { ApplicationDeviceRules = previous })
	custom := &IotDevRule{
		AppName:          "fixture:custom",
		AppVersion:       "7",
		AppVersionRegexp: regexp.MustCompile("7"),
		Flag:             "asset fixture 7",
		FlagRegexp:       regexp.MustCompile("asset fixture 7"),
	}
	ApplicationDeviceRules = append(append([]*IotDevRule(nil), previous...), custom)

	nginx := []byte("HTTP/1.1 200 OK\r\nServer: NGINX/1.24.0\r\n\r\nasset fixture 7")
	for _, banner := range [][]byte{
		nginx,
		bytes.Join([][]byte{nginx, bytes.Repeat([]byte("x"), 20*1024)}, nil),
		[]byte("Powered by <a href=\"https://www.siteserver"),
		[]byte("Server: NGINX/1.24.0\r\n\r\nKKſ\xff"),
		nil,
	} {
		var want []*IoTDevMatchResult
		for _, rules := range [...][]*IotDevRule{IoTDeviceRules, ApplicationDeviceRules} {
			for _, r := range rules {
				if result, err := r.Match(banner); err == nil {
					want = append(want, result)
				}
			}
		}
		require.ElementsMatch(t, want, MatchAll(banner))
	}
}
