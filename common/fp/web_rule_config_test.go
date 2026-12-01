package fp

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/fp/fingerprint/rule"
)

func TestWebFingerprintConfigsKeepTheirOwnCustomRules(t *testing.T) {
	defaults, err := GetDefaultWebFingerprintRules()
	require.NoError(t, err)
	require.NotEmpty(t, defaults)

	first := rule.NewEmptyFingerPrintRule()
	second := rule.NewEmptyFingerPrintRule()
	firstRules := NewConfig(WithWebFingerprintRule([]*rule.FingerPrintRule{first})).GetWebFingerprintRules()
	secondRules := NewConfig(WithWebFingerprintRule([]*rule.FingerPrintRule{second})).GetWebFingerprintRules()
	require.Len(t, firstRules, len(defaults)+1)
	require.Len(t, secondRules, len(defaults)+1)
	require.Same(t, first, firstRules[len(defaults)])
	require.Same(t, second, secondRules[len(defaults)])
}

func TestMatchConfigCopiesKeepTheirOwnAppendedWebRules(t *testing.T) {
	config := NewConfig()
	config.WebFingerprintRules = make([]*rule.FingerPrintRule, 1, 3)
	config.WebFingerprintRules[0] = rule.NewEmptyFingerPrintRule()

	first, err := config.copyForMatch()
	require.NoError(t, err)
	second, err := config.copyForMatch()
	require.NoError(t, err)

	firstExtra := rule.NewEmptyFingerPrintRule()
	secondExtra := rule.NewEmptyFingerPrintRule()
	first.Configure(WithWebFingerprintRule([]*rule.FingerPrintRule{firstExtra}))
	second.Configure(WithWebFingerprintRule([]*rule.FingerPrintRule{secondExtra}))
	require.Same(t, firstExtra, first.WebFingerprintRules[1])
	require.Same(t, secondExtra, second.WebFingerprintRules[1])
	require.Len(t, config.WebFingerprintRules, 1)
}

func TestWebFingerprintRulesInitDuringMatchConfigCopy(t *testing.T) {
	_, err := GetDefaultWebFingerprintRules()
	require.NoError(t, err)

	config := NewConfig()
	matcher, err := NewDefaultFingerprintMatcher(config)
	require.NoError(t, err)

	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		config.GetWebFingerprintRules()
	}()
	go func() {
		defer wg.Done()
		<-start
		_, err := matcher.MatchWithContext(context.Background(), "127.0.0.1", 443,
			WithOnlyEnableWebFingerprint(true), WithDisableWebFingerprint(true))
		if err == nil {
			t.Error("conflicting options unexpectedly allowed a match")
		}
	}()
	close(start)
	wg.Wait()
}
