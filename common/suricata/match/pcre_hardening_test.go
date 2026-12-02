package match

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	pcre2lite "github.com/VillanCh/go-pcre2-lite"
	"github.com/yaklang/yaklang/common/suricata/data/modifier"
	"github.com/yaklang/yaklang/common/suricata/rule"
)

func TestPCREConcurrentMatcherClones(t *testing.T) {
	matcher := compileTestRule(t, `alert tcp-pkt any any -> any any (pcre:"/marker/"; sid:1;)`)
	for worker := 0; worker < 8; worker++ {
		t.Run(strconv.Itoa(worker), func(t *testing.T) {
			t.Parallel()
			clone := matcher.Clone()
			packet := buildTCPPacket(t, []byte("first-marker"))
			for i := 0; i < 32; i++ {
				matched, err := clone.MatchPackageWithError(packet)
				if err != nil || !matched {
					t.Fatalf("clone match=(%v, %v), want (true, nil)", matched, err)
				}
			}
		})
	}
}

func TestPCREMatchLimitFailsClosed(t *testing.T) {
	rules, err := rule.Parse(`alert tcp any any -> any any (pcre:"/(a+)+$/"; sid:1;)`)
	if err != nil {
		t.Fatal(err)
	}
	matcher, err := CompileRule(rules[0])
	if err != nil {
		t.Fatal(err)
	}
	packet := buildTCPPacket(t, []byte(strings.Repeat("a", 64)+"!"))

	err, matched := matcher.matcher.Match(packet)
	if err == nil {
		t.Fatal("expected PCRE match limit error")
	}
	if matched {
		t.Fatal("match workflow must fail closed on PCRE execution errors")
	}
	if !strings.Contains(err.Error(), pcre2lite.ErrMatchLimit.Error()) {
		t.Fatalf("match limit error was not propagated through workflow: %v", err)
	}
	if matcher.MatchPackage(packet) {
		t.Fatal("public matcher must fail closed on PCRE execution errors")
	}
}

func TestNewPCREMatchPreservesLimitError(t *testing.T) {
	rules, err := rule.Parse(`alert tcp any any -> any any (pcre:"/(a+)+$/"; sid:1;)`)
	if err != nil {
		t.Fatal(err)
	}
	contentRule := rules[0].ContentRuleConfig.ContentRules[0]
	handler, err := newPCREMatch(contentRule)
	if err != nil {
		t.Fatal(err)
	}
	ctx := &matchContext{
		Rule:  rules[0],
		Value: make(map[string]any),
		buffer: map[modifier.Modifier][]byte{
			modifier.Default: []byte(strings.Repeat("a", 64) + "!"),
		},
	}

	err = handler(ctx)
	if !errors.Is(err, pcre2lite.ErrMatchLimit) {
		t.Fatalf("expected wrapped match limit error, got %v", err)
	}
	if !ctx.IsRejected() {
		t.Fatal("PCRE execution error must reject the match context")
	}
}

func TestSharedMatcherConcurrentEvaluation(t *testing.T) {
	matcher := compileTestRule(t, `alert tcp-pkt any any -> any any (content:"alpha"; offset:0; depth:12; content:"omega"; distance:1; within:16; pcre:"/alpha.*omega/"; sid:2;)`)
	hitPkt := buildTCPPacket(t, []byte("alpha-mid-omega"))
	missPkt := buildTCPPacket(t, []byte("alpha-mid-wrong"))
	for worker := 0; worker < 8; worker++ {
		t.Run(strconv.Itoa(worker), func(t *testing.T) {
			t.Parallel()
			for i := 0; i < 64; i++ {
				matched, err := matcher.MatchPackageWithError(hitPkt)
				if err != nil || !matched {
					t.Fatalf("shared hit match=(%v, %v), want (true, nil)", matched, err)
				}
				matched, err = matcher.MatchPackageWithError(missPkt)
				if err != nil || matched {
					t.Fatalf("shared miss match=(%v, %v), want (false, nil)", matched, err)
				}
			}
		})
	}
}
