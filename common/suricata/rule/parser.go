package rule

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yaklang/antlr/v4"
	config2 "github.com/yaklang/yaklang/common/suricata/config"
	rule "github.com/yaklang/yaklang/common/suricata/parser"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

const parseBatchMaxBytes = 128 << 10

var emptyANTLRInputStream = antlr.NewInputStream("")

type suricataParserRunner struct {
	asciiInput  *antlr.ASCIIInputStream
	tokenArena  *antlr.ArenaTokenFactory
	lexer       *rule.SuricataRuleLexer
	tokenStream *antlr.CommonTokenStream
	parser      *rule.SuricataRuleParser
	bail        antlr.ErrorStrategy
	defErr      antlr.ErrorStrategy
}

var suricataParserRunnerPool = sync.Pool{
	New: func() any {
		arena := antlr.NewArenaTokenFactory(2048)
		lexer := rule.NewSuricataRuleLexer(emptyANTLRInputStream)
		lexer.SetTokenFactory(arena)
		ts := antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel)
		p := rule.NewSuricataRuleParser(ts)
		p.BuildParseTrees = false
		return &suricataParserRunner{
			asciiInput:  antlr.NewASCIIInputStream(""),
			tokenArena:  arena,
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
	r.asciiInput.ResetString("")
	r.tokenStream.SetTokenSource(r.lexer)
	r.parser.SetInputStream(r.tokenStream)
	r.parser.BuildParseTrees = false
	r.tokenArena.Reset()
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

type ruleBatchSpec struct {
	chunk        string
	startLine    int
	activeLines  int
	ascii        bool
	needsRewrite bool
}

type ruleBatchResult struct {
	rules       []*Rule
	malformed   []error
	visitorErrs []error
	syntaxErr   error
	fatalErr    error
}

type lexErrorFlagListener struct {
	*antlr.DefaultErrorListener
	sawError bool
}

func (l *lexErrorFlagListener) SyntaxError(_ antlr.Recognizer, _ interface{}, _, _ int, _ string, _ antlr.RecognitionException) {
	l.sawError = true
}

func parseBatchChunk(
	runner *suricataParserRunner,
	visitor *RuleSyntaxVisitor,
	spec ruleBatchSpec,
	strict bool,
) ruleBatchResult {
	chunk := spec.chunk
	var origLines map[int]string
	var malformed []error
	chunkActive := true
	if spec.needsRewrite {
		chunk, origLines, chunkActive, malformed = rewriteRuleBatch(
			chunk, spec.startLine, nil,
		)
	}
	if !chunkActive {
		return ruleBatchResult{malformed: malformed}
	}

	ctx, charStream, errListener := parseChunkWithSLLFirst(runner, chunk, spec.ascii)
	defer runner.tokenArena.Reset()
	if ctx == nil {
		return ruleBatchResult{
			malformed: malformed,
			fatalErr:  errors.New("suricata parser returned no rule context"),
		}
	}
	if strict && len(errListener.GetErrors()) > 0 {
		return ruleBatchResult{
			malformed: malformed,
			fatalErr:  errListener.Error(),
		}
	}
	syntaxErr := errListener.Error()

	est := spec.activeLines
	if est < 1 {
		est = 1
	}
	visitor.CompileRaw = chunk
	visitor.ChunkASCII = spec.ascii
	visitor.CharStream = charStream
	visitor.Tokens = runner.tokenStream.GetAllTokens()
	visitor.OrigLines = origLines
	visitor.Rules = make([]*Rule, 0, est)
	visitor.Errors = nil
	visitor.VisitRules(ctx)

	rulesOut := visitor.Rules
	for _, parsed := range rulesOut {
		ParseRuleMetadata(parsed)
	}
	visitorErrs := visitor.Errors
	visitor.CompileRaw = ""
	visitor.CharStream = nil
	visitor.Tokens = nil
	visitor.OrigLines = nil
	visitor.Rules = nil
	visitor.Errors = nil

	return ruleBatchResult{
		rules:       rulesOut,
		malformed:   malformed,
		visitorErrs: visitorErrs,
		syntaxErr:   syntaxErr,
	}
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

	var batches []ruleBatchSpec
	if len(data) > 4096 {
		batches = make([]ruleBatchSpec, 0, max(2, len(data)/parseBatchMaxBytes+1))
	}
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
		activeLines := 0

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
			activeLines++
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
		batches = append(batches, ruleBatchSpec{
			chunk:        data[batchStart:cursor],
			startLine:    batchStartLine,
			activeLines:  activeLines,
			ascii:        batchASCII,
			needsRewrite: needsRewrite,
		})
	}

	var allRules []*Rule
	var malformedRules []error
	var visitorErrors []error
	var syntaxErrors []error

	maxProcs := runtime.GOMAXPROCS(0)
	if len(batches) <= 1 || maxProcs <= 1 {
		runner := acquireSuricataParserRunner()
		defer releaseSuricataParserRunner(runner)
		visitor := &RuleSyntaxVisitor{Config: config}
		if len(batches) == 1 {
			res := parseBatchChunk(runner, visitor, batches[0], strict)
			if res.fatalErr != nil {
				return nil, nil, errors.Join(append(envErrors, res.fatalErr)...)
			}
			allRules = res.rules
			malformedRules = res.malformed
			visitorErrors = res.visitorErrs
			if res.syntaxErr != nil {
				syntaxErrors = append(syntaxErrors, res.syntaxErr)
			}
		} else {
			totalActive := 0
			for _, b := range batches {
				totalActive += b.activeLines
			}
			allRules = make([]*Rule, 0, totalActive)
			for _, b := range batches {
				res := parseBatchChunk(runner, visitor, b, strict)
				if res.fatalErr != nil {
					return nil, nil, errors.Join(append(envErrors, res.fatalErr)...)
				}
				allRules = append(allRules, res.rules...)
				malformedRules = append(malformedRules, res.malformed...)
				visitorErrors = append(visitorErrors, res.visitorErrs...)
				if res.syntaxErr != nil {
					syntaxErrors = append(syntaxErrors, res.syntaxErr)
				}
			}
		}
	} else {
		workers := maxProcs
		if workers > len(batches) {
			workers = len(batches)
		}
		results := make([]ruleBatchResult, len(batches))
		var nextIdx atomic.Int64
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				runner := acquireSuricataParserRunner()
				defer releaseSuricataParserRunner(runner)
				visitor := &RuleSyntaxVisitor{Config: config}
				for {
					idx := int(nextIdx.Add(1) - 1)
					if idx >= len(batches) {
						return
					}
					results[idx] = parseBatchChunk(runner, visitor, batches[idx], strict)
				}
			}()
		}
		wg.Wait()

		totalRules := 0
		for i := range results {
			if results[i].fatalErr != nil {
				return nil, nil, errors.Join(append(envErrors, results[i].fatalErr)...)
			}
			totalRules += len(results[i].rules)
		}
		allRules = make([]*Rule, 0, totalRules)
		for i := range results {
			allRules = append(allRules, results[i].rules...)
			malformedRules = append(malformedRules, results[i].malformed...)
			visitorErrors = append(visitorErrors, results[i].visitorErrs...)
			if results[i].syntaxErr != nil {
				syntaxErrors = append(syntaxErrors, results[i].syntaxErr)
			}
		}
	}

	diagnostics := make([]error, 0, len(malformedRules)+len(visitorErrors)+len(syntaxErrors))
	diagnostics = append(diagnostics, malformedRules...)
	diagnostics = append(diagnostics, visitorErrors...)
	diagnostics = append(diagnostics, syntaxErrors...)

	parseErrors := envErrors
	if strict || len(allRules) == 0 {
		parseErrors = append(parseErrors, diagnostics...)
	}
	if len(allRules) == 0 && len(parseErrors) == 0 {
		if !hasActiveContent {
			// Comment-only or whitespace-only inputs are valid empty rule sets.
			return nil, nil, nil
		}
		parseErrors = append(parseErrors, errors.New("no valid suricata rules found"))
	}
	return allRules, diagnostics, errors.Join(parseErrors...)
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

func parseChunkWithSLLFirst(runner *suricataParserRunner, chunk string, ascii bool) (*rule.RulesContext, antlr.CharStream, *antlr4util.ErrorListener) {
	var charStream antlr.CharStream
	if ascii {
		runner.asciiInput.ResetString(chunk)
		charStream = runner.asciiInput
	} else {
		charStream = antlr.NewInputStream(chunk)
	}

	execParser := func(mode int, errHandler antlr.ErrorStrategy) (*rule.RulesContext, bool) {
		runner.parser.BuildParseTrees = false
		runner.parser.SetErrorHandler(errHandler)
		runner.parser.SetError(nil)
		runner.parser.SetInputStream(runner.tokenStream)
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
			if parsed, ok := runner.parser.Rules().(*rule.RulesContext); ok {
				ctx = parsed
			}
		}()
		return ctx, cancelled
	}

	// Stage 1: SLL + BailErrorStrategy with reusable token arena & ASCII stream.
	lexFlag := lexErrorFlagListener{DefaultErrorListener: antlr.NewDefaultErrorListener()}
	parseErrListener := antlr4util.NewErrorListener()
	runner.lexer.RemoveErrorListeners()
	runner.lexer.AddErrorListener(&lexFlag)
	runner.lexer.SetInputStream(charStream)
	runner.tokenStream.SetTokenSource(runner.lexer)
	runner.parser.RemoveErrorListeners()
	runner.parser.AddErrorListener(parseErrListener)

	ctx, cancelled := execParser(antlr.PredictionModeSLL, runner.bail)
	if !cancelled && !lexFlag.sawError && len(parseErrListener.GetErrors()) == 0 {
		return ctx, charStream, parseErrListener
	}

	// Stage 2: LL + DefaultErrorStrategy recovery.
	errListener := antlr4util.NewErrorListener()
	runner.lexer.RemoveErrorListeners()
	runner.lexer.AddErrorListener(errListener)
	runner.parser.RemoveErrorListeners()
	runner.parser.AddErrorListener(errListener)

	if !lexFlag.sawError {
		// All tokens lexed so far had no lexer errors; finish lexing the rest
		// of the chunk and rewind the token stream without re-lexing the prefix.
		runner.tokenStream.Fill()
		runner.tokenStream.Seek(0)
	} else {
		// Lexer saw an invalid token in SLL; rewind char stream and re-lex so
		// errListener collects both lexer and parser errors in order.
		runner.tokenArena.Reset()
		charStream.Seek(0)
		runner.lexer.SetInputStream(charStream)
		runner.tokenStream.SetTokenSource(runner.lexer)
	}

	ctx, _ = execParser(antlr.PredictionModeLL, runner.defErr)
	return ctx, charStream, errListener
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

var commonMetadataValues = map[string]string{
	"Perimeter":                  "Perimeter",
	"Client_Endpoint":            "Client_Endpoint",
	"Server_Endpoint":            "Server_Endpoint",
	"Web_Client":                 "Web_Client",
	"Web_Server":                 "Web_Server",
	"Web_Browsers":               "Web_Browsers",
	"Major":                      "Major",
	"Minor":                      "Minor",
	"Informational":              "Informational",
	"Critical":                   "Critical",
	"Low":                        "Low",
	"Medium":                     "Medium",
	"High":                       "High",
	"Standard":                   "Standard",
	"Command_and_Control":        "Command_and_Control",
	"Command_And_Control":        "Command_And_Control",
	"Initial_Access":             "Initial_Access",
	"Execution":                  "Execution",
	"CURRENT_EVENTS":             "CURRENT_EVENTS",
	"MALWARE":                    "MALWARE",
	"PHISHING":                   "PHISHING",
	"HUNTING":                    "HUNTING",
	"INFO":                       "INFO",
	"EXPLOIT":                    "EXPLOIT",
	"ADWARE_PUP":                 "ADWARE_PUP",
	"COINMINER":                  "COINMINER",
	"USER_AGENTS":                "USER_AGENTS",
	"Windows":                    "Windows",
	"Windows_XP_Vista_7_8_10_Server_32_64_Bit": "Windows_XP_Vista_7_8_10_Server_32_64_Bit",
	"All": "All",
}

func internMetadataValue(v string) string {
	if s, ok := commonMetadataValues[v]; ok {
		return s
	}
	return strings.Clone(v)
}

func ParseRuleMetadata(r *Rule) {
	if r == nil || len(r.Metadata) == 0 {
		return
	}
	for _, meta := range r.Metadata {
		rem := meta
		for {
			item, next, hasComma := strings.Cut(rem, ",")
			trimmed := trimLineSpace(item)
			sp := strings.IndexByte(trimmed, ' ')
			if sp > 0 && sp < len(trimmed)-1 && strings.IndexByte(trimmed[sp+1:], ' ') < 0 {
				key, val := trimmed[:sp], trimmed[sp+1:]
				switch key {
				case "raw":
					r.Raw = strings.Clone(val)
				case "message":
					r.Message = strings.Clone(val)
				case "message_chinese":
					r.MessageChinese = strings.Clone(val)
				case "action":
					r.Action = internRuleAction(val)
				case "protocol":
					r.Protocol = internRuleProtocol(val)
				case "direction":
					r.Direction = strings.Clone(val)
				case "update_at":
					r.RuleUpdatedAt = strings.Clone(val)
				case "created_at":
					if strings.IndexByte(val, '_') >= 0 {
						r.RuleCreatedAt = strings.ReplaceAll(val, "_", "-")
					} else {
						r.RuleCreatedAt = strings.Clone(val)
					}
				case "deployment":
					r.Deployment = internMetadataValue(val)
				case "signature_severity":
					r.SignatureSeverity = internMetadataValue(val)
				case "attack_target":
					r.AttackTarget = internMetadataValue(val)
				case "former_category":
					r.FormerCategory = internMetadataValue(val)
				case "affected_product":
					r.AffectedProduct = internMetadataValue(val)
				case "tag":
					r.Tag = internMetadataValue(val)
				case "performance_impact":
					r.PerformanceImpact = internMetadataValue(val)
				case "malware_family":
					r.MalwareFamily = internMetadataValue(val)
				case "mitre_technique_id":
					r.MitreTechniqueID = internMetadataValue(val)
				case "mitre_tactic_id":
					r.MitreTacticID = internMetadataValue(val)
				case "mitre_technique_name":
					r.MitreTechniqueName = internMetadataValue(val)
				case "mitre_tactic_name":
					r.MitreTacticName = internMetadataValue(val)
				case "confidence":
					r.Confidence = internMetadataValue(val)
				case "reviewed_at":
					if strings.IndexByte(val, '_') >= 0 {
						r.ReviewedAt = strings.ReplaceAll(val, "_", "-")
					} else {
						r.ReviewedAt = strings.Clone(val)
					}
				case "cve":
					r.CVE = strings.Clone(val)
				}
			}
			if !hasComma {
				break
			}
			rem = next
		}
	}
}
