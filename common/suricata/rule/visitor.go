package rule

import "github.com/yaklang/yaklang/common/suricata/config"

type RuleSyntaxVisitor struct {
	Raw                []byte
	CompileRaw         string
	TransactionalLines map[int]string
	Errors             []error
	Rules              []*Rule
	// 设置环境变量规则
	Config *config.Config

	// Per-parse caches for immutable header AddressRule / PortRule AST nodes.
	// Scoped to a single RuleSyntaxVisitor so distinct Parse(..., envs...) calls
	// remain isolated.
	addrCache map[string]*AddressRule
	portCache map[string]*PortRule
}
