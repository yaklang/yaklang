//go:build !yakit_exclude

package yakgrpc

import (
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/yaklang/yaklang/common/log"
)

type portRange struct {
	start int
	end   int
}

// PortMatcher 根据端口表达式匹配端口。
// 支持闭区间 "8000-9000"、单个端口 "80"、逗号/分号/空白分隔的多端口
// （如 "80,443,8080"），以及通配符 "*"（表示全部端口）。
// 解析规则与前端端口校验保持一致，非法 token 会被忽略，不会扩展为全端口。
type PortMatcher struct {
	allowAll bool
	ranges   []portRange
}

// NewPortMatcher 解析端口表达式；空列表返回 nil 表示不限制端口。
// 若表达式全部非法，也返回 nil，避免误把全部流量过滤掉。
func NewPortMatcher(expressions []string) *PortMatcher {
	if len(expressions) == 0 {
		return nil
	}
	matcher := &PortMatcher{}
	hasRule := false
	for _, expression := range expressions {
		for _, token := range splitPortExpression(expression) {
			if token == "*" {
				matcher.allowAll = true
				continue
			}
			rng, ok := parsePortRange(token)
			if !ok {
				log.Warnf("invalid mitm port filter expression: %q", token)
				continue
			}
			matcher.ranges = append(matcher.ranges, rng)
			hasRule = true
		}
	}
	if !matcher.allowAll && !hasRule {
		return nil
	}
	return matcher
}

var portRangeSpaceRe = regexp.MustCompile(` *- *`)

// normalizePortExpression 与前端 normalizePortFilterValues 保持一致：
// 统一全角分隔符与各类空白，并去掉端口区间 "-" 两侧的空白，
// 避免 "8000 - 9000" 被空白拆出独立的 "-" token。
func normalizePortExpression(expression string) string {
	normalized := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r == '，':
			return ','
		case r == '；':
			return ';'
		default:
			return r
		}
	}, strings.TrimSpace(expression))
	return portRangeSpaceRe.ReplaceAllString(normalized, "-")
}

func splitPortExpression(expression string) []string {
	return strings.FieldsFunc(normalizePortExpression(expression), func(r rune) bool {
		return r == ',' || r == ';' || r == ' '
	})
}

func parsePortRange(token string) (portRange, bool) {
	startStr, endStr, hasRange := strings.Cut(token, "-")
	if !hasRange {
		port, ok := parsePortNumber(startStr)
		if !ok {
			return portRange{}, false
		}
		return portRange{start: port, end: port}, true
	}
	// 仅接受闭区间 "start-end"，与前端校验一致：
	// 拒绝 "-"、"80-"、"-80"、"1-2-3" 等写法。
	if strings.Contains(endStr, "-") {
		return portRange{}, false
	}
	start, ok := parsePortNumber(startStr)
	if !ok {
		return portRange{}, false
	}
	end, ok := parsePortNumber(endStr)
	if !ok || start > end {
		return portRange{}, false
	}
	return portRange{start: start, end: end}, true
}

// parsePortNumber 仅接受 1-5 位 ASCII 数字且在 1-65535 之间，
// 与前端 isValidPortToken 的校验规则保持一致。
func parsePortNumber(token string) (int, bool) {
	if len(token) == 0 || len(token) > 5 {
		return 0, false
	}
	for i := 0; i < len(token); i++ {
		if token[i] < '0' || token[i] > '9' {
			return 0, false
		}
	}
	port, err := strconv.Atoi(token)
	if err != nil || !isValidPort(port) {
		return 0, false
	}
	return port, true
}

func isValidPort(port int) bool {
	return port >= 1 && port <= 65535
}

// Match 判断端口是否命中；nil matcher 视为不限制。
func (m *PortMatcher) Match(port int) bool {
	if m == nil {
		return true
	}
	if m.allowAll {
		return true
	}
	if !isValidPort(port) {
		return false
	}
	for _, rng := range m.ranges {
		if port >= rng.start && port <= rng.end {
			return true
		}
	}
	return false
}

// extractHost 从 hostport 中取出不含端口的主机名；解析失败时保留原值。
func extractHost(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return hostport
}

// extractPort 从 hostport 或 urlStr 推断端口：优先使用显式端口，
// 其次按 scheme 使用默认端口（http/ws=80、https/wss=443）。
func extractPort(hostport, urlStr string) int {
	if _, p, err := net.SplitHostPort(hostport); err == nil {
		if parsed, err := strconv.Atoi(p); err == nil && isValidPort(parsed) {
			return parsed
		}
	}
	if urlStr == "" {
		return 0
	}
	u, err := url.Parse(urlStr)
	if err != nil || u.Host == "" {
		return 0
	}
	if p := u.Port(); p != "" {
		if parsed, err := strconv.Atoi(p); err == nil && isValidPort(parsed) {
			return parsed
		}
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "ws":
		return 80
	case "https", "wss":
		return 443
	default:
		return 0
	}
}
