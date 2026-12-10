package rule

import (
	"strings"
	"unicode/utf8"

	"github.com/davecgh/go-spew/spew"
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/go-funk"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/suricata/parser"
	"github.com/yaklang/yaklang/common/utils"
)

type ruleWithConfig struct {
	rule Rule
	cfg  ContentRuleConfig
}

func internRuleAction(s string) string {
	switch s {
	case "alert":
		return "alert"
	case "drop":
		return "drop"
	case "pass":
		return "pass"
	case "reject":
		return "reject"
	case "rejectsrc":
		return "rejectsrc"
	case "rejectdst":
		return "rejectdst"
	case "rejectboth":
		return "rejectboth"
	default:
		return strings.Clone(s)
	}
}

func internRuleProtocol(s string) string {
	switch s {
	case "tcp":
		return "tcp"
	case "http":
		return "http"
	case "http1":
		return "http1"
	case "http2":
		return "http2"
	case "udp":
		return "udp"
	case "tls":
		return "tls"
	case "dns":
		return "dns"
	case "ip":
		return "ip"
	case "ipv4":
		return "ipv4"
	case "ipv6":
		return "ipv6"
	case "smb":
		return "smb"
	case "icmp":
		return "icmp"
	case "icmpv6":
		return "icmpv6"
	case "ssh":
		return "ssh"
	case "ftp":
		return "ftp"
	case "smtp":
		return "smtp"
	case "tcp-pkt":
		return "tcp-pkt"
	case "dcerpc":
		return "dcerpc"
	case "pkthdr":
		return "pkthdr"
	default:
		return strings.Clone(s)
	}
}

func (v *RuleSyntaxVisitor) Errorf(msg string, items ...interface{}) {
	if len(items) == 0 {
		v.Errors = append(v.Errors, utils.Error(msg))
		return
	}
	v.Errors = append(v.Errors, utils.Errorf(msg, items...))
}

func (v *RuleSyntaxVisitor) ShowErrors() {
	if len(v.Errors) > 0 {
		for _, e := range v.Errors {
			log.Error(e.Error())
		}
	}
}

func (v *RuleSyntaxVisitor) VisitRules(ctx *parser.RulesContext) interface{} {
	if ctx == nil {
		v.Errorf("visit rule met emtpy rules...")
		return nil
	}

	rulesList := ctx.GetR()
	if len(rulesList) == 0 {
		return nil
	}
	v.ensureContentSlab(min(512, max(2, len(rulesList)*2)))
	slab := make([]ruleWithConfig, len(rulesList))
	totalTokens := len(v.Tokens)
	for idx, rawRule := range rulesList {
		if rawRule == nil {
			continue
		}
		rc := rawRule.(*parser.RuleContext)
		nextStart := totalTokens
		for look := idx + 1; look < len(rulesList); look++ {
			if rulesList[look] != nil {
				if st := rulesList[look].GetStart(); st != nil && st.GetTokenIndex() >= 0 {
					nextStart = st.GetTokenIndex()
					break
				}
			}
		}
		holder := &slab[idx]
		v.visitRuleInto(rc, &holder.rule, &holder.cfg, nextStart)
	}
	return nil
}

func (v *RuleSyntaxVisitor) MergeErrors() error {
	if len(v.Errors) == 0 {
		return nil
	}
	errors := funk.Map(v.Errors, func(er error) string {
		return er.Error()
	}).([]string)
	return utils.Error(strings.Join(errors, "\n"))
}

func trim(s string) string {
	return strings.TrimSpace(s)
}

func (v *RuleSyntaxVisitor) spanText(startTok, stopTok antlr.Token) string {
	if startTok == nil || stopTok == nil {
		return ""
	}
	s, e := startTok.GetStart(), stopTok.GetStop()
	if s < 0 || e < s {
		return ""
	}
	if v != nil {
		if v.ChunkASCII && e < len(v.CompileRaw) {
			return v.CompileRaw[s : e+1]
		}
		if v.CharStream != nil && e < v.CharStream.Size() {
			return v.CharStream.GetText(s, e)
		}
	}
	return ""
}

func (v *RuleSyntaxVisitor) VisitRule(rule *parser.RuleContext) interface{} {
	return v.visitRuleInto(rule, new(Rule), new(ContentRuleConfig), len(v.Tokens))
}

func (v *RuleSyntaxVisitor) visitRuleInto(rule *parser.RuleContext, ruleIns *Rule, cfg *ContentRuleConfig, nextRuleStartTok int) interface{} {
	if rule == nil {
		return nil
	}
	defer func() {
		if err := recover(); err != nil {
			start := rule.GetStart()
			end := rule.GetStop()
			v.Errorf("visit rule %v (%v:%v-%v:%v) failed: %v",
				v.spanText(start, end),
				start.GetLine(), start.GetColumn(),
				end.GetLine(), end.GetColumn(),
				err,
			)
		}
	}()
	startTok := rule.GetStart()
	stopTok := rule.GetStop()
	var data string
	if startTok != nil && stopTok != nil {
		if orig, ok := v.OrigLines[startTok.GetLine()]; ok {
			data = orig
		} else {
			data = v.spanText(startTok, stopTok)
		}
	}
	rawStr := data
	if !v.ChunkASCII && (!utf8.ValidString(data) || strings.ContainsRune(data, utf8.RuneError)) {
		rawStr = utils.EscapeInvalidUTF8Byte([]byte(data))
	} else {
		rawStr = strings.Clone(data)
	}
	direction := "->"
	if dirTok := rule.GetDir(); dirTok != nil {
		switch dirTok.GetTokenType() {
		case parser.SuricataRuleParserBothDirect:
			direction = "<>"
		case parser.SuricataRuleParserTransDirect:
			direction = "=>"
		}
	}
	ruleIns.Raw = rawStr
	ruleIns.ContentRuleConfig = cfg
	ruleIns.Action = internRuleAction(trim(v.tokenSpan(rule.GetAct())))
	ruleIns.Protocol = internRuleProtocol(trim(v.tokenSpan(rule.GetProto())))
	ruleIns.Direction = direction

	if sa, _ := rule.GetSrcAddr().(*parser.AddressContext); sa != nil {
		ruleIns.SourceAddress = v.VisitAddress(sa)
	}
	if da, _ := rule.GetDstAddr().(*parser.AddressContext); da != nil {
		ruleIns.DestinationAddress = v.VisitAddress(da)
	}
	if sp, _ := rule.GetSrcPort().(*parser.PortContext); sp != nil {
		ruleIns.SourcePort = v.VisitPortRule(sp)
	}
	if dp, _ := rule.GetDstPort().(*parser.PortContext); dp != nil {
		ruleIns.DestinationPort = v.VisitPortRule(dp)
	}

	valid := ruleIns.Action != "" && ruleIns.Protocol != "" &&
		ruleIns.SourcePort != nil && ruleIns.DestinationPort != nil &&
		ruleIns.SourceAddress != nil && ruleIns.DestinationAddress != nil

	if !valid {
		spew.Dump(ruleIns)
		v.Errorf("met error, parse failed")
		return nil
	}

	/*
		parse contents
	*/
	params, _ := rule.GetPrm().(*parser.ParamsContext)
	if params == nil {
		v.Errorf("params cannot be empty")
		return nil
	}

	err := v.visitParamsTokens(params, ruleIns, nextRuleStartTok)
	if err != nil {
		v.Errorf("visit params failed: %v", err)
		return nil
	}
	v.Rules = append(v.Rules, ruleIns)
	return nil
}
