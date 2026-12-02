package rule

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/yaklang/antlr/v4"
	config2 "github.com/yaklang/yaklang/common/suricata/config"
	rule "github.com/yaklang/yaklang/common/suricata/parser"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

const parseBatchMaxBytes = 128 << 10

var emptyANTLRInputStream = antlr.NewInputStream("")

type suricataParserRunner struct {
	lexer       *rule.SuricataRuleLexer
	tokenStream *antlr.CommonTokenStream
	parser      *rule.SuricataRuleParser
	bail        antlr.ErrorStrategy
	defErr      antlr.ErrorStrategy
}

var suricataParserRunnerPool = sync.Pool{
	New: func() any {
		lexer := rule.NewSuricataRuleLexer(emptyANTLRInputStream)
		ts := antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel)
		p := rule.NewSuricataRuleParser(ts)
		return &suricataParserRunner{
			lexer:       lexer,
			tokenStream: ts,
			parser:      p,
			bail:        antlr4util.NewBailErrorStrategy(),
			defErr:      antlr.NewDefaultErrorStrategy(),
		}
	},
}

func acquireSuricataParserRunner() *suricataParserRunner {
	return suricataParserRunnerPool.Get().(*suricataParserRunner)
}

func releaseSuricataParserRunner(r *suricataParserRunner) {
	if r == nil {
		return
	}
	r.lexer.RemoveErrorListeners()
	r.parser.RemoveErrorListeners()
	r.lexer.SetInputStream(emptyANTLRInputStream)
	r.tokenStream.SetTokenSource(r.lexer)
	r.parser.SetInputStream(r.tokenStream)
	suricataParserRunnerPool.Put(r)
}

// ParseSuricata 解析 Suricata 规则字符串，返回解析后的规则对象列表。
// 它接受一个包含一条或多条 Suricata 规则的字符串，以及可选的环境变量配置。
// 支持标准的 Suricata 规则语法，包括 action、protocol、地址、端口和规则选项。
// 环境变量格式为 "key=value"，用于替换规则中的变量（如 $HOME_NET、$EXTERNAL_NET）。
// Example:
// ```
// 解析单条规则
// rules, err = suricata.ParseSuricata(`alert tcp any any -> any 80 (msg:"HTTP Attack"; content:"attack"; sid:1001;)`)
// 解析多条规则
// rules, err = suricata.ParseSuricata(`
// alert tcp $HOME_NET any -> $EXTERNAL_NET 80 (msg:"Outbound HTTP"; sid:1001;)
// alert dns any any -> any 53 (msg:"DNS Query"; sid:1002;)
// `)
// 使用自定义环境变量
// rules, err = suricata.ParseSuricata(ruleContent, "HOME_NET=192.168.1.0/24", "EXTERNAL_NET=any")
// ```
func Parse(data string, envs ...string) ([]*Rule, error) {
	rules, _, err := parseRules(data, false, envs...)
	return rules, err
}

func ParseStrictRule(data string, envs ...string) ([]*Rule, error) {
	rules, _, err := parseRules(data, true, envs...)
	return rules, err
}

// ParseWithDiagnostics behaves like Parse and also reports the parse errors
// encountered while recovering rules from mixed valid and invalid input.
func ParseWithDiagnostics(data string, envs ...string) (rules []*Rule, diagnostics []error, err error) {
	return parseRules(data, false, envs...)
}

func parseRules(data string, strict bool, envs ...string) ([]*Rule, []error, error) {
	config := config2.DefaultConfig
	var envErrors []error
	if len(envs) > 0 {
		config = config2.DefaultConfig.Clone()
		for _, env := range envs {
			name, value, ok := strings.Cut(env, "=")
			if !ok {
				envErrors = append(envErrors, fmt.Errorf("suricata env %q must use key=value format", env))
				continue
			}
			name = strings.Trim(strings.TrimSpace(name), "${}")
			if name == "" {
				envErrors = append(envErrors, fmt.Errorf("suricata env %q has an empty name", env))
				continue
			}
			if err := config.AddVar(name, strings.TrimSpace(value)); err != nil {
				envErrors = append(envErrors, fmt.Errorf("add suricata env %s: %w", name, err))
			}
		}
	}

	visitor := &RuleSyntaxVisitor{Config: config}
	if len(data) > 4096 {
		est := min(65536, max(16, len(data)/512))
		visitor.Rules = make([]*Rule, 0, est)
	}

	runner := acquireSuricataParserRunner()
	defer releaseSuricataParserRunner(runner)

	var malformedRules []error
	var syntaxErrors []error
	hasActiveContent := false

	cursor := 0
	lineNum := 0
	for cursor < len(data) {
		batchStart := cursor
		batchStartLine := lineNum
		batchActive := false
		batchASCII := true
		needsRewrite := false
		batchLines := 0

		for cursor < len(data) {
			nl := strings.IndexByte(data[cursor:], '\n')
			var nextCursor int
			var rawLine string
			if nl < 0 {
				rawLine = data[cursor:]
				nextCursor = len(data)
			} else {
				rawLine = data[cursor : cursor+nl]
				nextCursor = cursor + nl + 1
			}
			trimmed := trimLineSpace(rawLine)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
				cursor = nextCursor
				lineNum++
				batchLines++
				continue
			}
			if batchActive && (batchLines >= 400 || (cursor-batchStart) >= parseBatchMaxBytes) && isRuleActionLine(trimmed) {
				break
			}
			cursor = nextCursor
			lineNum++
			batchLines++
			batchActive = true
			hasActiveContent = true

			if batchASCII && !isASCIIString(rawLine) {
				batchASCII = false
			}
			if !needsRewrite {
				if isRuleActionLine(trimmed) && !hasBalancedRuleQuotes(trimmed) {
					needsRewrite = true
				} else if indexFoldASCII(trimmed, "pcre:") >= 0 {
					if escaped := escapeInnerPCREQuotes(trimmed); escaped != trimmed {
						needsRewrite = true
					}
				}
			}
		}

		if !batchActive {
			continue
		}

		chunk := data[batchStart:cursor]
		var origLines map[int]string
		chunkActive := true
		if needsRewrite {
			chunk, origLines, chunkActive, malformedRules = rewriteRuleBatch(
				chunk, batchStartLine, malformedRules,
			)
		}
		if !chunkActive {
			continue
		}

		ctx, input, errListener := parseChunkWithSLLFirst(runner, chunk)
		if ctx == nil {
			return nil, nil, errors.Join(append(envErrors, errors.New("suricata parser returned no rule context"))...)
		}
		if strict && len(errListener.GetErrors()) > 0 {
			return nil, nil, errors.Join(append(envErrors, errListener.Error())...)
		}
		if syntaxErr := errListener.Error(); syntaxErr != nil {
			syntaxErrors = append(syntaxErrors, syntaxErr)
		}

		prevLen := len(visitor.Rules)
		visitor.CompileRaw = chunk
		visitor.ChunkASCII = batchASCII
		visitor.Input = input
		visitor.OrigLines = origLines
		visitor.VisitRules(ctx)
		for _, parsed := range visitor.Rules[prevLen:] {
			ParseRuleMetadata(parsed)
		}
	}

	visitor.CompileRaw = ""
	visitor.Input = nil
	visitor.OrigLines = nil

	diagnostics := make([]error, 0, len(malformedRules)+len(visitor.Errors)+len(syntaxErrors))
	diagnostics = append(diagnostics, malformedRules...)
	diagnostics = append(diagnostics, visitor.Errors...)
	diagnostics = append(diagnostics, syntaxErrors...)

	parseErrors := envErrors
	if strict || len(visitor.Rules) == 0 {
		parseErrors = append(parseErrors, diagnostics...)
	}
	if len(visitor.Rules) == 0 && len(parseErrors) == 0 {
		if !hasActiveContent {
			// Comment-only or whitespace-only inputs are valid empty rule sets.
			return nil, nil, nil
		}
		parseErrors = append(parseErrors, errors.New("no valid suricata rules found"))
	}
	return visitor.Rules, diagnostics, errors.Join(parseErrors...)
}

func rewriteRuleBatch(rawBatch string, startLine int, malformed []error) (string, map[int]string, bool, []error) {
	var buf strings.Builder
	buf.Grow(len(rawBatch))
	var origLines map[int]string
	active := false
	lineNum := startLine
	localLine := 0
	pos := 0
	for pos < len(rawBatch) {
		nl := strings.IndexByte(rawBatch[pos:], '\n')
		var line string
		if nl < 0 {
			line = rawBatch[pos:]
			pos = len(rawBatch)
		} else {
			line = rawBatch[pos : pos+nl]
			pos += nl + 1
		}
		lineNum++
		localLine++
		trimmed := trimLineSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
			buf.WriteByte('\n')
			continue
		}
		orig := trimmed
		escaped := escapeInnerPCREQuotes(trimmed)
		// A rule with an unterminated quoted value leaves the ANTLR lexer in
		// quoted mode and swallows following lines until the next quote.
		// Drop only the malformed physical line so valid rules remain intact.
		if isRuleActionLine(escaped) && !hasBalancedRuleQuotes(escaped) {
			malformed = append(malformed, fmt.Errorf("line %d: rule has unbalanced quotes", lineNum))
			buf.WriteByte('\n')
			continue
		}
		if escaped != orig {
			if origLines == nil {
				origLines = make(map[int]string, 4)
			}
			origLines[localLine] = orig
		}
		active = true
		buf.WriteString(escaped)
		buf.WriteByte('\n')
	}
	return buf.String(), origLines, active, malformed
}

func parseChunkWithSLLFirst(runner *suricataParserRunner, chunk string) (*rule.RulesContext, *antlr.InputStream, *antlr4util.ErrorListener) {
	input := antlr.NewInputStream(chunk)

	runMode := func(mode int, errHandler antlr.ErrorStrategy) (*rule.RulesContext, *antlr4util.ErrorListener, bool) {
		errListener := antlr4util.NewErrorListener()
		runner.lexer.RemoveErrorListeners()
		runner.lexer.AddErrorListener(errListener)
		runner.lexer.SetInputStream(input)
		runner.tokenStream.SetTokenSource(runner.lexer)
		runner.parser.SetErrorHandler(errHandler)
		runner.parser.SetError(nil)
		runner.parser.SetInputStream(runner.tokenStream)
		runner.parser.RemoveErrorListeners()
		runner.parser.AddErrorListener(errListener)

		if interp := runner.parser.GetInterpreter(); interp != nil {
			interp.SetPredictionMode(mode)
		}

		var ctx *rule.RulesContext
		cancelled := false
		func() {
			defer func() {
				if r := recover(); r != nil {
					if _, ok := r.(*antlr.ParseCancellationException); ok {
						cancelled = true
						return
					}
					if s, ok := r.(string); ok && s == "implement me" && mode == antlr.PredictionModeSLL {
						cancelled = true
						return
					}
					panic(r)
				}
			}()
			parsed, ok := runner.parser.Rules().(*rule.RulesContext)
			if ok {
				ctx = parsed
			}
		}()
		return ctx, errListener, cancelled
	}

	ctx, errListener, cancelled := runMode(antlr.PredictionModeSLL, runner.bail)
	if !cancelled && len(errListener.GetErrors()) == 0 {
		return ctx, input, errListener
	}

	input.Seek(0)
	ctx, errListener, _ = runMode(antlr.PredictionModeLL, runner.defErr)
	return ctx, input, errListener
}

func trimLineSpace(s string) string {
	start := 0
	for start < len(s) {
		c := s[start]
		if c == ' ' || c == '\t' || c == '\r' || c == '\v' || c == '\f' {
			start++
			continue
		}
		if c >= 0x80 {
			return strings.TrimSpace(s[start:])
		}
		break
	}
	end := len(s)
	for end > start {
		c := s[end-1]
		if c == ' ' || c == '\t' || c == '\r' || c == '\v' || c == '\f' {
			end--
			continue
		}
		if c >= 0x80 {
			return strings.TrimSpace(s[start:end])
		}
		break
	}
	return s[start:end]
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func indexFoldASCII(s, needleLower string) int {
	n := len(needleLower)
	if n == 0 {
		return 0
	}
	if len(s) < n {
		return -1
	}
	limit := len(s) - n
	firstLo := needleLower[0]
	firstHi := firstLo
	if firstLo >= 'a' && firstLo <= 'z' {
		firstHi = firstLo - ('a' - 'A')
	}
	for i := 0; i <= limit; i++ {
		c := s[i]
		if c != firstLo && c != firstHi {
			continue
		}
		matched := true
		for j := 1; j < n; j++ {
			b := s[i+j]
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if b != needleLower[j] {
				matched = false
				break
			}
		}
		if matched {
			return i
		}
	}
	return -1
}

// escapeInnerPCREQuotes protects quote characters embedded in a pcre value
// from the grammar's quoted-string lexer. The closing quote is the last quote
// before the option-terminating semicolon; all earlier quotes belong to the
// regular expression.
func escapeInnerPCREQuotes(line string) string {
	search := 0
	for search < len(line) {
		relative := indexFoldASCII(line[search:], "pcre:")
		if relative < 0 {
			break
		}
		start := search + relative
		if start > 0 {
			previous := start - 1
			for previous >= 0 && (line[previous] == ' ' || line[previous] == '\t') {
				previous--
			}
			if previous >= 0 && line[previous] != ';' && line[previous] != '(' {
				search = start + len("pcre:")
				continue
			}
		}
		quote := start + len("pcre:")
		if quote >= len(line) || line[quote] != '"' {
			search = quote
			continue
		}
		end := optionEnd(line, quote+1)
		relativeClose := strings.LastIndex(line[quote+1:end], `"`)
		if relativeClose < 0 {
			break
		}
		close := quote + 1 + relativeClose
		body := line[quote+1 : close]
		escaped := escapeUnescapedQuotes(body)
		if escaped == body {
			search = close + 1
			continue
		}
		line = line[:quote+1] + escaped + line[close:]
		search = quote + 1 + len(escaped) + 1
	}
	return line
}

func optionEnd(line string, start int) int {
	escaped := false
	for index := start; index < len(line); index++ {
		switch {
		case escaped:
			escaped = false
		case line[index] == '\\':
			escaped = true
		case line[index] == ';':
			return index
		}
	}
	return len(line)
}

func escapeUnescapedQuotes(value string) string {
	var builder strings.Builder
	backslashes := 0
	for index := 0; index < len(value); index++ {
		switch value[index] {
		case '\\':
			backslashes++
		case '"':
			if backslashes%2 == 0 {
				if builder.Len() == 0 {
					builder.Grow(len(value) + 4)
					builder.WriteString(value[:index])
				}
				builder.WriteByte('\\')
			}
			backslashes = 0
		default:
			backslashes = 0
		}
		if builder.Len() > 0 {
			builder.WriteByte(value[index])
		}
	}
	if builder.Len() == 0 {
		return value
	}
	return builder.String()
}

func isRuleActionLine(line string) bool {
	end := strings.IndexAny(line, " \t")
	if end < 0 {
		return false
	}
	switch line[:end] {
	case "alert", "pass", "drop", "reject", "rejectsrc", "rejectdst", "rejectboth":
		return true
	default:
		return false
	}
}

func hasBalancedRuleQuotes(line string) bool {
	quotes := 0
	escaped := false
	for index := 0; index < len(line); index++ {
		switch line[index] {
		case '\\':
			escaped = !escaped
		case '"':
			if !escaped {
				quotes++
			}
			escaped = false
		default:
			escaped = false
		}
	}
	return quotes%2 == 0
}

var (
	ruleJSONFieldOnce  sync.Once
	ruleJSONFieldIndex map[string]int
)

func getRuleJSONFieldIndex() map[string]int {
	ruleJSONFieldOnce.Do(func() {
		t := reflect.TypeOf(Rule{})
		idxMap := make(map[string]int, t.NumField())
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if f.Type.Kind() != reflect.String {
				continue
			}
			if tag := f.Tag.Get("json"); tag != "" {
				idxMap[tag] = i
			}
		}
		ruleJSONFieldIndex = idxMap
	})
	return ruleJSONFieldIndex
}

func ParseRuleMetadata(rule *Rule) {
	defer func() {
		if recover() != nil {
			return
		}
	}()
	if rule == nil || len(rule.Metadata) == 0 {
		return
	}
	fieldMap := getRuleJSONFieldIndex()
	var rv reflect.Value
	for _, meta := range rule.Metadata {
		for _, item := range strings.Split(meta, ",") {
			trimmed := strings.TrimSpace(item)
			sp := strings.IndexByte(trimmed, ' ')
			if sp <= 0 || sp == len(trimmed)-1 || strings.IndexByte(trimmed[sp+1:], ' ') >= 0 {
				continue
			}
			key, val := trimmed[:sp], trimmed[sp+1:]
			fieldIdx, ok := fieldMap[key]
			if !ok {
				continue
			}
			switch key {
			case "CVE", "updated_at", "created_at", "reviewed_at":
				val = strings.ReplaceAll(val, "_", "-")
			}
			if !rv.IsValid() {
				rv = reflect.ValueOf(rule).Elem()
			}
			rv.Field(fieldIdx).SetString(strings.Clone(val))
		}
	}
}
