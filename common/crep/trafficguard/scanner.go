package trafficguard

import (
	"bytes"
	"fmt"
	"regexp"
	"sync"
	"unicode/utf8"

	pcre2 "github.com/VillanCh/go-pcre2-lite"
	"github.com/yaklang/minirehs"
	"github.com/yaklang/yaklang/common/log"
)

// Scanner 是 trafficguard 凭证规则组的编译产物, 采用两阶段架构以降低热路径开销:
//
//	阶段一 (热路径): 把每条高危正则必然包含的字面量编译为 minirehs MVS existence-only 数据库,
//
// 对输入只扫描一次即可判定"哪些规则有可能命中" (走纯位运算快路径 + Aho-Corasick 字面量预过滤)。
// 纯净流量(绝大多数)在这一步即可快速排除, 代价极低。
//
//	阶段二 (冷路径): 仅当阶段一报告"有命中"时, 对命中的具体规则用 go-pcre2-lite 的底层接口
//
// (pcre2lite: cgo PCRE2 解释器, 字节级偏移) 精确定位并提取命中值(用于脱敏展示与指纹)。
// PCRE2 支持完整正则语法且线性时间、低回溯, 比 stdlib RE2 表达力更强、更精准。
// 候选字面量只是无漏报的宽松门禁, 最终结果始终以原始 PCRE2 规则和校验器为准。
//
// 这正是任务书要求的"existence-only 快速候选扫描 -> 命中后再精确定位"模型,
// 保证 MITM 实时热路径: 纯净流量一次扫描快速排除, 命中流量额外只付出极少定位开销。
//
// 该功能默认随 MITM 开启, 可通过 MITMRequest/MITMV2Request.DisableTrafficGuard 关闭
// (流式消息携带 UpdateDisableTrafficGuard=true 可在运行中热更新) —— 详见 DefaultScanner 与 grpc_mitm/grpc_mitm_v2 集成点。
type Scanner struct {
	// exist scans mandatory literals only. candidateRuleIndexes maps each
	// existence pattern back to the exact PCRE2 rule it gates.
	exist                *minirehs.Group
	rules                []rule
	candidateRuleIndexes []int
	discordRuleIndex     int
	// extractors[i] 是 rules[i].Regex 的 PCRE2 编译(pcre2lite 底层接口), 仅供阶段二精确定位用。
	extractors []*pcre2.Regexp
	initErr    error
}

// requiredLiterals returns a conservative OR-list: every match of the rule
// contains at least one item. The candidate scan is case-insensitive; exact
// casing and structure are still enforced by the rule's PCRE2 extractor.
func requiredLiterals(ruleID int) []string {
	switch ruleID {
	case 1:
		return []string{"private key-----"}
	case 2:
		return []string{"akia", "asia", "aida", "aroa", "aipa", "anpa", "agpa", "acca"}
	case 3:
		return []string{"aws_secret_access_key", "aws_secret_key", "secret_access_key"}
	case 4:
		return []string{"aiza"}
	case 5:
		return []string{"ya29."}
	case 6:
		return []string{"accountkey="}
	case 7:
		return []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_"}
	case 8:
		return []string{"glpat-"}
	case 9:
		return []string{"xoxb-", "xoxa-", "xoxp-", "xoxr-", "xoxs-"}
	case 10:
		return []string{"https://hooks.slack.com/services/t"}
	case 11:
		return []string{"sk_live_", "rk_live_"}
	case 12:
		return []string{"sk-"}
	case 13:
		return []string{"sg."}
	case 14:
		return []string{"sk"}
	case 15:
		return []string{"key-"}
	case 16:
		return []string{"sq0atp-", "sq0csp-"}
	case 17:
		return []string{"amzn.mws."}
	case 18:
		return nil // Discord tokens are gated by hasDiscordTokenCandidate.
	case 19:
		return []string{"eyj"}
	case 22:
		return []string{"mongo", "postgres", "mysql", "redis", "amqp", "mssql", "db2", "nacos"}
	case 23:
		return []string{"pass", "pwd", "secret", "api", "access", "client", "auth"}
	case 24:
		return []string{"api", "access", "client", "secret"}
	case 25:
		return []string{"api", "auth", "secret"}
	default:
		return nil
	}
}

func isTokenAlphabet(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}

func hasDiscordTokenCandidateAt(data []byte, start int) bool {
	const tokenLength = 24 + 1 + 6 + 1 + 27
	if start < 0 || start+tokenLength > len(data) || data[start] != 'M' && data[start] != 'N' {
		return false
	}
	for index := start + 1; index < start+24; index++ {
		if !isTokenAlphabet(data[index]) {
			return false
		}
	}
	if data[start+24] != '.' {
		return false
	}
	for index := start + 25; index < start+31; index++ {
		if !isTokenAlphabet(data[index]) {
			return false
		}
	}
	if data[start+31] != '.' {
		return false
	}
	for index := start + 32; index < start+tokenLength; index++ {
		if !isTokenAlphabet(data[index]) {
			return false
		}
	}
	return true
}

func hasDiscordTokenCandidateLinear(data []byte) bool {
	const tokenLength = 24 + 1 + 6 + 1 + 27
	for start := 0; start+tokenLength <= len(data); start++ {
		if data[start] != 'M' && data[start] != 'N' {
			continue
		}
		valid := true
		for index := start + 1; index < start+24; index++ {
			if !isTokenAlphabet(data[index]) {
				valid = false
				break
			}
		}
		if !valid || data[start+24] != '.' {
			continue
		}
		for index := start + 25; index < start+31; index++ {
			if !isTokenAlphabet(data[index]) {
				valid = false
				break
			}
		}
		if !valid || data[start+31] != '.' {
			continue
		}
		for index := start + 32; index < start+tokenLength; index++ {
			if !isTokenAlphabet(data[index]) {
				valid = false
				break
			}
		}
		if valid {
			return true
		}
	}
	return false
}

// hasDiscordTokenCandidate is equivalent to rule 18's fixed character shape.
// It avoids making a one-byte dot literal an always-on NFA for every response.
func hasDiscordTokenCandidate(data []byte) bool {
	const (
		tokenLength              = 24 + 1 + 6 + 1 + 27
		densePrefixWindowMatches = 8
		densePrefixWindowBytes   = 256
	)
	limit := len(data) - tokenLength + 1
	if limit <= 0 || bytes.IndexByte(data, '.') < 0 {
		return false
	}
	for _, prefix := range []byte{'M', 'N'} {
		windowMatches := 0
		windowStart := 0
		for offset := 0; offset < limit; {
			index := bytes.IndexByte(data[offset:limit], prefix)
			if index < 0 {
				break
			}
			start := offset + index
			if hasDiscordTokenCandidateAt(data, start) {
				return true
			}
			if windowMatches == 0 {
				windowStart = start
			}
			windowMatches++
			if windowMatches == densePrefixWindowMatches {
				if start-windowStart <= densePrefixWindowBytes {
					return hasDiscordTokenCandidateLinear(data)
				}
				windowMatches = 0
			}
			offset = start + 1
		}
	}
	return false
}

var (
	defaultScannerOnce sync.Once
	defaultScanner     *Scanner
)

// DefaultScanner 返回进程级单例 Scanner(惰性编译)。
//
// 注意: 这里刻意不暴露任何"关闭/禁用"开关 —— 该高危凭证检测默认随 MITM 启用,
// 以保证用户始终能感知最高危的凭证泄漏。
func DefaultScanner() *Scanner {
	defaultScannerOnce.Do(func() {
		s, err := NewScanner()
		if err != nil {
			log.Errorf("trafficguard: compile builtin super-regex group failed: %v (sensitive detection disabled until restart)", err)
			defaultScanner = &Scanner{initErr: err}
			return
		}
		defaultScanner = s
		log.Infof("trafficguard: builtin super-regex group ready, rules=%d backend=mvs(existence) always_on=%d",
			s.Len(), s.NumAlwaysOn())
	})
	return defaultScanner
}

// NewScanner 用内置超级正则组编译一个新的 Scanner。
func NewScanner() (*Scanner, error) {
	rules := builtinRules
	var candidateExprs []string
	var candidateRuleIndexes []int
	discordRuleIndex := -1
	extractors := make([]*pcre2.Regexp, len(rules))
	for i, r := range rules {
		if r.ID == 18 {
			discordRuleIndex = i
		} else {
			literals := requiredLiterals(r.ID)
			if len(literals) == 0 {
				return nil, fmt.Errorf("trafficguard: rule %d has no mandatory literal gate", r.ID)
			}
			for _, literal := range literals {
				candidateExprs = append(candidateExprs, regexp.QuoteMeta(literal))
				candidateRuleIndexes = append(candidateRuleIndexes, i)
			}
		}
		// 阶段二用 PCRE2 精确定位。inline (?i) 等修饰由 PCRE2 原生支持, 无需转换。
		re, err := pcre2.Compile(r.Regex, pcre2.CompileOptions{UTF: true, UCP: true})
		if err != nil {
			log.Errorf("trafficguard: rule %d pcre2 compile failed: %v", r.ID, err)
			return nil, err
		}
		extractors[i] = re
	}
	// Stage one scans only mandatory literals. Case-insensitive candidates are a
	// safe superset; the original PCRE2 regex below remains authoritative.
	exist, err := minirehs.BuildGroup(candidateExprs,
		minirehs.WithGroupBackend("mvs"),
		minirehs.WithGroupExistenceOnly(true),
		minirehs.WithGroupCaseInsensitive(true),
		minirehs.WithGroupMinLiteralLen(2),
	)
	if err != nil {
		// 编译失败也要释放已编译的 PCRE2 资源。
		for _, re := range extractors {
			if re != nil {
				re.Close()
			}
		}
		return nil, err
	}
	return &Scanner{
		exist:                exist,
		rules:                rules,
		extractors:           extractors,
		candidateRuleIndexes: candidateRuleIndexes,
		discordRuleIndex:     discordRuleIndex,
	}, nil
}

// Len 返回编译进组的规则条数。
func (s *Scanner) Len() int { return len(s.rules) }

// NumAlwaysOn 返回无稳定字面量、每次都要跑的规则数(性能风险提示)。
func (s *Scanner) NumAlwaysOn() int {
	if s.exist == nil {
		return -1
	}
	return s.exist.Info().NumAlwaysOn
}

// Ready 表示 Scanner 是否编译成功可用。
func (s *Scanner) Ready() bool { return s != nil && s.exist != nil && s.initErr == nil }

func (s *Scanner) candidateRules(data []byte) []int {
	matchedCandidates, err := s.exist.MatchedIndexesErr(data)
	if err != nil {
		// Candidate filtering is optional. Confirm every rule if it fails;
		// neither a partial candidate prefix nor NoMatch is authoritative.
		log.Errorf("trafficguard: candidate scan failed, confirming all rules: %v", err)
		all := make([]int, len(s.rules))
		for i := range all {
			all[i] = i
		}
		return all
	}
	discordCandidate := s.discordRuleIndex >= 0 && hasDiscordTokenCandidate(data)
	if len(matchedCandidates) == 0 && !discordCandidate {
		return nil
	}

	matchedRules := make([]int, 0, len(matchedCandidates)+1)
	appendRule := func(ruleIndex int) {
		for _, seen := range matchedRules {
			if seen == ruleIndex {
				return
			}
		}
		matchedRules = append(matchedRules, ruleIndex)
	}
	for _, candidateIndex := range matchedCandidates {
		if candidateIndex >= 0 && candidateIndex < len(s.candidateRuleIndexes) {
			appendRule(s.candidateRuleIndexes[candidateIndex])
		}
	}
	if discordCandidate {
		appendRule(s.discordRuleIndex)
	}
	return matchedRules
}

// scanBuffer 三阶段扫描单个缓冲区。
//
// 阶段一: exist.MatchedIndexes(data) -> 若无命中直接返回(纯净流量快路径)。
// 阶段二: 仅对阶段一命中的规则, 用 PCRE2 底层接口精确定位提取命中值。
// 阶段三: validateFinding 按 host/方向/值形态做上下文校验, 剔除明显误报(见 validators.go)。
//
// host 为该缓冲区所属流量的目标 host(小写、无端口); 为空时跳过依赖 host 的校验(如厂商自有域抑制)。
func (s *Scanner) scanBuffer(host string, data []byte, direction, surface string, out []Finding) []Finding {
	if len(data) == 0 {
		return out
	}
	// 阶段一: existence-only 必需字面量候选扫描, 外加 Discord 固定形态门禁。
	// 纯净流量(绝大多数)在这里直接排除, 不进入逐规则 PCRE2 提取。
	matchedRules := s.candidateRules(data)
	if len(matchedRules) == 0 {
		return out
	}
	// Extractors are compiled in PCRE2 UTF mode. Binary HTTP bodies may pass
	// the byte-oriented existence scan but cannot be searched by those
	// extractors; skipping preserves the existing fail-open behavior without
	// emitting an error for normal binary traffic.
	if !utf8.Valid(data) {
		return out
	}
	// 阶段二: 对候选规则精确定位(冷路径, 命中极少)。
	for _, idx := range matchedRules {
		if idx < 0 || idx >= len(s.rules) || idx >= len(s.extractors) || s.extractors[idx] == nil {
			continue
		}
		r := s.rules[idx]
		// PCRE2 底层接口: 一次 FindAll 批量取回所有命中, 字节偏移在 Groups[0]。
		matches, err := s.extractors[idx].FindAll(data, -1)
		if err != nil {
			log.Errorf("trafficguard: pcre2 extract rule %d failed: %v", r.ID, err)
			continue
		}
		for _, m := range matches {
			if len(m.Groups) == 0 {
				continue
			}
			span := m.Groups[0]
			if span.IsUnset() {
				continue
			}
			raw := data[span.Start:span.End]
			// 阶段三: 上下文/值形态校验, 剔除明显误报(厂商自有域、非真 JWT、源码型口令字段、
			// 登录框本地化文案等)。传完整 data + 偏移, 以便口令字段校验回看注释等上下文。
			if !validateFinding(&r, data, span.Start, span.End, validateCtx{host: host, direction: direction}) {
				continue
			}
			out = append(out, Finding{
				RuleID:      r.ID,
				RuleName:    r.Name,
				Category:    r.Category,
				Severity:    r.Severity,
				Description: r.Description,
				Solution:    r.Solution,
				Direction:   direction,
				Surface:     surface,
				From:        span.Start,
				To:          span.End,
				RawValue:    append([]byte(nil), raw...),
				MaskedValue: redact(string(raw), r.RedactHead, r.RedactTail),
				Fingerprint: fingerprint(raw),
				ValueLength: len(raw),
			})
		}
	}
	return out
}

// ScanRequest 扫描一个完整的 HTTP 请求报文(含请求行、Header、Body)。
// host 为空: 不做厂商自有域抑制(适合无上下文的单元测试/独立调用)。
func (s *Scanner) ScanRequest(request []byte) []Finding {
	if !s.Ready() {
		return nil
	}
	return s.scanBuffer("", request, "request", "request", nil)
}

// ScanResponse 扫描一个完整的 HTTP 响应报文(含状态行、Header、Body)。
func (s *Scanner) ScanResponse(response []byte) []Finding {
	if !s.Ready() {
		return nil
	}
	return s.scanBuffer("", response, "response", "response", nil)
}

// ScanHTTPFlow 一次性扫描请求 + 响应,返回全部命中(请求命中在前,响应命中在后)。
// 这是 MITM 集成点调用的主入口。host 为目标 host(小写、无端口), 用于第三阶段上下文校验。
func (s *Scanner) ScanHTTPFlow(host string, request, response []byte) []Finding {
	if !s.Ready() {
		return nil
	}
	out := make([]Finding, 0, 4)
	out = s.scanBuffer(host, request, "request", "request", out)
	out = s.scanBuffer(host, response, "response", "response", out)
	return out
}

// Dedup 按 (规则 + 值指纹 + 方向) 去重,避免同一明文在同方向重复刷屏。
func Dedup(findings []Finding) []Finding {
	if len(findings) == 0 {
		return findings
	}
	seen := make(map[string]struct{}, len(findings))
	out := findings[:0]
	for _, f := range findings {
		key := f.Direction + "|" + f.Fingerprint + "|" + itoa(f.RuleID)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, f)
	}
	return out
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var b [20]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		pos--
		b[pos] = '-'
	}
	return string(b[pos:])
}
