package rule

import (
	"strings"
	"unicode/utf8"

	"github.com/davecgh/go-spew/spew"
	"github.com/yaklang/yaklang/common/go-funk"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/suricata/parser"
	"github.com/yaklang/yaklang/common/utils"
)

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

	for _, rule := range ctx.AllRule_() {
		if rule == nil {
			continue
		}
		v.VisitRule(rule.(*parser.RuleContext))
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

func (v *RuleSyntaxVisitor) VisitRule(rule *parser.RuleContext) interface{} {
	if rule == nil {
		return nil
	}
	defer func() {
		if err := recover(); err != nil {
			start := rule.GetStart()
			end := rule.GetStop()
			v.Errorf("visit rule %v (%v:%v-%v:%v) failed: %v",
				rule.GetText(),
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
		} else if s, e := startTok.GetStart(), stopTok.GetStop(); s >= 0 && e >= s {
			if v.ChunkASCII && e < len(v.CompileRaw) {
				data = v.CompileRaw[s : e+1]
			} else if v.Input != nil && e < v.Input.Size() {
				data = v.Input.GetText(s, e)
			}
		}
	}
	rawStr := data
	if !v.ChunkASCII && (!utf8.ValidString(data) || strings.ContainsRune(data, utf8.RuneError)) {
		rawStr = utils.EscapeInvalidUTF8Byte([]byte(data))
	} else {
		rawStr = strings.Clone(data)
	}
	direction := "->"
	if rule.BothDirect() != nil {
		direction = "<>"
	} else if rule.TransDirect() != nil {
		direction = "=>"
	}
	ruleIns := &Rule{
		Raw:               rawStr,
		ContentRuleConfig: &ContentRuleConfig{},
		Action:            strings.Clone(trim(v.tokenSpan(rule.GetAct()))),
		Protocol:          strings.Clone(trim(v.tokenSpan(rule.GetProto()))),
		Direction:         direction,
	}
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
	params := rule.Params()
	if params == nil {
		v.Errorf("params cannot be empty")
		return nil
	}

	err := v.VisitParams(params.(*parser.ParamsContext), ruleIns)
	if err != nil {
		v.Errorf("visit params failed: %v", err)
		return nil
	}
	v.Rules = append(v.Rules, ruleIns)
	return nil
}
