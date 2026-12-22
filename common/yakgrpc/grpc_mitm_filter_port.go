//go:build !yakit_exclude

package yakgrpc

import (
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/log"
)

type portRange struct {
	start int
	end   int
}

// PortMatcher 根据端口表达式匹配端口。
// 支持 "8000-9000" 范围、单个端口 "80"、逗号/分号/空白分隔的多端口
// （如 "80,443,8080"），以及通配符 "*"（表示全部端口）。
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

func splitPortExpression(expression string) []string {
	return strings.FieldsFunc(expression, func(r rune) bool {
		switch r {
		case ',', ';', '\n', '\r', '\t', ' ':
			return true
		default:
			return false
		}
	})
}

func parsePortRange(token string) (portRange, bool) {
	if !strings.Contains(token, "-") {
		port, err := strconv.Atoi(token)
		if err != nil || !isValidPort(port) {
			return portRange{}, false
		}
		return portRange{start: port, end: port}, true
	}

	parts := strings.Split(token, "-")
	if len(parts) != 2 {
		return portRange{}, false
	}
	start := 1
	end := 65535
	if startStr := strings.TrimSpace(parts[0]); startStr != "" {
		value, err := strconv.Atoi(startStr)
		if err != nil {
			return portRange{}, false
		}
		start = value
	}
	if endStr := strings.TrimSpace(parts[1]); endStr != "" {
		value, err := strconv.Atoi(endStr)
		if err != nil {
			return portRange{}, false
		}
		end = value
	}
	if !isValidPort(start) || !isValidPort(end) || start > end {
		return portRange{}, false
	}
	return portRange{start: start, end: end}, true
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
