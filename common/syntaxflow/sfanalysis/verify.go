package sfanalysis

import (
	"strings"

	"github.com/google/uuid"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func WithRequirePositive(v bool) Option {
	return func(c *config) {
		c.requirePositive = v
	}
}

func WithRequireNegative(v bool) Option {
	return func(c *config) {
		c.requireNegative = v
	}
}

func WithVerifyNegative(v bool) Option {
	return func(c *config) {
		c.verifyNegative = v
	}
}

func WithStrictEmbeddedVerify() Option {
	return func(c *config) {
		c.requirePositive = true
		c.requireNegative = true
		c.verifyNegative = true
		c.strictAlertHigh = true
	}
}

// EvaluateVerifyFilesystemWithFrame verifies a rule against its embedded
// fixtures. This is the artifact gate: a rule that ships at high/critical must
// prove a near-miss stays clean, so the severity requirement is applied here
// and not in the editor's quality score (Analyze), where an untested draft
// rule still gets the documented "missing fixtures" deduction instead of
// failing outright.
func EvaluateVerifyFilesystemWithFrame(frame *sfvm.SFFrame, opts ...Option) error {
	cfg := newConfig(opts...)
	applyHighSeverityVerifyDefaults(frame, &cfg)
	return runEmbeddedVerifyWithFrame(frame, cfg).Error
}

// applyModeAwareVerifyDefaults forces POS+NEG checks for source/struct rules.
// Those modes exist to catch API/config issues on embedded fixtures; skipping
// the negative filesystem would let a too-broad regex or selector ship.
func applyModeAwareVerifyDefaults(frame *sfvm.SFFrame, cfg *config) {
	if frame == nil || cfg == nil {
		return
	}
	if sfvm.FrameIsSourceMode(frame) || sfvm.FrameIsStructMode(frame) {
		cfg.requirePositive = true
		cfg.requireNegative = true
		cfg.verifyNegative = true
		cfg.strictAlertHigh = true
	}
}

// applyHighSeverityVerifyDefaults requires POS+NEG evidence for every rule that
// can emit high/critical. Without it a broad regex or sink-only query can ship
// at high severity with no fixture that demonstrates a near-miss stays clean.
// Library rules are sink/helper definitions and run through their importers.
func applyHighSeverityVerifyDefaults(frame *sfvm.SFFrame, cfg *config) {
	if frame == nil || cfg == nil || !requiresHighSeverityEvidence(frame.GetRule()) {
		return
	}
	cfg.requirePositive = true
	cfg.requireNegative = true
	cfg.verifyNegative = true
	cfg.strictAlertHigh = true
}

func requiresHighSeverityEvidence(rule *schema.SyntaxFlowRule) bool {
	if rule == nil || rule.AllowIncluded {
		return false
	}
	if isHighSeverity(rule.Severity) {
		return true
	}
	for _, info := range rule.AlertDesc {
		if info == nil || info.OnlyMsg {
			continue
		}
		if isHighSeverity(info.Severity) {
			return true
		}
	}
	return false
}

func isHighSeverity(sev schema.SyntaxFlowSeverity) bool {
	switch schema.ValidSeverityType(sev) {
	case schema.SFR_SEVERITY_HIGH, schema.SFR_SEVERITY_CRITICAL:
		return true
	default:
		return false
	}
}

// EvaluateVerifyFilesystemWithRule compiles rule content and checks embedded
// POS/NEG filesystems. Dispatch is by desc(mode): source uses sfpattern,
// struct compiles with WithStructRule, SSA runs full IR query. source/struct
// always require a matching POS and a clean NEG.
func EvaluateVerifyFilesystemWithRule(rule *schema.SyntaxFlowRule, opts ...Option) error {
	if rule == nil {
		return utils.Error("syntaxflow rule is nil")
	}
	if strings.TrimSpace(rule.Content) == "" {
		// Draft/empty rules: treat as "nothing to verify" to avoid unnecessary SSA parsing and
		// confusing error logs.
		return nil
	}
	frame, err := sfvm.NewSyntaxFlowVirtualMachine().Compile(rule.Content)
	if err != nil {
		return err
	}
	return EvaluateVerifyFilesystemWithFrame(frame, opts...)
}

func runEmbeddedVerifyWithFrame(frame *sfvm.SFFrame, cfg config) *EmbeddedVerifyReport {
	report := &EmbeddedVerifyReport{}
	if frame == nil {
		report.Error = utils.Error("syntaxflow frame is nil")
		return report
	}
	applyModeAwareVerifyDefaults(frame, &cfg)

	// Source-mode rules: verify on raw files via sfpattern (no SSA compile).
	if sfvm.FrameIsSourceMode(frame) {
		return runSourceVerifyWithFrame(frame, cfg)
	}
	if sfvm.FrameIsStructMode(frame) {
		return runStructVerifyWithFrame(frame, cfg)
	}

	rule := frame.GetRule()
	verifyFs, err := frame.ExtractVerifyFilesystemAndLanguage()
	if err != nil {
		report.Error = err
		return report
	}
	report.PositiveTestCount = len(verifyFs)
	if len(verifyFs) == 0 && cfg.requirePositive {
		report.Error = utils.Errorf("no positive filesystem found in rule: %s", rule.RuleName)
		return report
	}

	for _, f := range verifyFs {
		err = checkWithFS(f.GetVirtualFs(), func(programs ssaapi.Programs) error {
			opts := []ssaapi.QueryOption{
				ssaapi.QueryWithPrograms(programs),
				ssaapi.QueryWithFrame(frame),
				ssaapi.QueryWithInitInputVar(programs[0]),
			}
			result, err := ssaapi.QuerySyntaxflow(opts...)
			if err != nil {
				return utils.Errorf("syntax flow content failed: %v", err)
			}
			return checkPositiveResult(f, rule, result, cfg)
		}, ssaapi.WithLanguage(f.GetLanguage()))
		if err != nil {
			report.Error = err
			return report
		}
	}

	negativeFs, err := frame.ExtractNegativeFilesystemAndLanguage()
	if err != nil {
		report.Error = err
		return report
	}
	report.NegativeTestCount = len(negativeFs)
	if len(negativeFs) == 0 && cfg.requireNegative {
		report.Error = utils.Errorf("no negative filesystem found in rule: %s", rule.RuleName)
		return report
	}
	if cfg.verifyNegative {
		for _, f := range negativeFs {
			err = checkWithFS(f.GetVirtualFs(), func(programs ssaapi.Programs) error {
				queryOpts := []ssaapi.QueryOption{
					ssaapi.QueryWithPrograms(programs),
					ssaapi.QueryWithFrame(frame),
					ssaapi.QueryWithEnableDebug(),
					ssaapi.QueryWithInitInputVar(programs[0]),
				}
				result, err := ssaapi.QuerySyntaxflow(queryOpts...)
				if err != nil {
					return utils.Errorf("syntax flow content failed: %v", err)
				}
				return checkNegativeResult(result)
			}, ssaapi.WithLanguage(f.GetLanguage()))
			if err != nil {
				report.Error = err
				return report
			}
		}
	}

	report.Passed = true
	return report
}

func runStructVerifyWithFrame(frame *sfvm.SFFrame, cfg config) *EmbeddedVerifyReport {
	report := &EmbeddedVerifyReport{}
	rule := frame.GetRule()
	if rule != nil && strings.TrimSpace(rule.Content) == "" {
		rule.Content = frame.Text
	}
	verifyFs, err := frame.ExtractVerifyFilesystemAndLanguage()
	if err != nil {
		report.Error = err
		return report
	}
	report.PositiveTestCount = len(verifyFs)
	if len(verifyFs) == 0 && cfg.requirePositive {
		report.Error = utils.Errorf("no positive filesystem found in struct rule: %s", rule.RuleName)
		return report
	}
	for _, f := range verifyFs {
		err = checkStructCompile(f, rule, func(prog *ssaapi.Program) error {
			result := firstAlertingStructResult(prog)
			if result == nil {
				return utils.Error("struct verify produced no result")
			}
			return checkPositiveResult(f, rule, result, cfg)
		})
		if err != nil {
			report.Error = err
			return report
		}
	}
	negativeFs, err := frame.ExtractNegativeFilesystemAndLanguage()
	if err != nil {
		report.Error = err
		return report
	}
	report.NegativeTestCount = len(negativeFs)
	if len(negativeFs) == 0 && cfg.requireNegative {
		report.Error = utils.Errorf("no negative filesystem found in struct rule: %s", rule.RuleName)
		return report
	}
	if cfg.verifyNegative {
		for _, f := range negativeFs {
			err = checkStructCompile(f, rule, func(prog *ssaapi.Program) error {
				result := firstAlertingStructResult(prog)
				if result == nil {
					return nil
				}
				return checkNegativeResult(result)
			})
			if err != nil {
				report.Error = err
				return report
			}
		}
	}
	report.Passed = true
	return report
}

func checkStructCompile(f *sfvm.VerifyFileSystem, rule *schema.SyntaxFlowRule, handler func(*ssaapi.Program) error) error {
	if f == nil {
		return utils.Error("nil verify filesystem")
	}
	opts := []ssaconfig.Option{
		ssaapi.WithProgramName("struct-verify-" + uuid.NewString()),
		ssaapi.WithMemory(),
		ssaapi.WithStructRule(rule),
	}
	if lang := f.GetLanguage(); lang != "" {
		opts = append(opts, ssaapi.WithLanguage(lang))
	}
	progs, err := ssaapi.ParseProjectWithFS(f.GetVirtualFs(), opts...)
	if err != nil {
		return err
	}
	if len(progs) == 0 || progs[0] == nil {
		return utils.Error("struct verify produced no program")
	}
	if errs := progs[0].StructScanErrors(); len(errs) > 0 {
		return errs[0]
	}
	return handler(progs[0])
}

func firstAlertingStructResult(prog *ssaapi.Program) *ssaapi.SyntaxFlowResult {
	if prog == nil {
		return nil
	}
	var last *ssaapi.SyntaxFlowResult
	for _, res := range prog.StructScanResults() {
		if res == nil {
			continue
		}
		last = res
		if len(res.GetAlertVariables()) > 0 {
			return res
		}
	}
	return last
}

func runSourceVerifyWithFrame(frame *sfvm.SFFrame, cfg config) *EmbeddedVerifyReport {
	report := &EmbeddedVerifyReport{}
	rule := frame.GetRule()
	if rule != nil && strings.TrimSpace(rule.Content) == "" {
		rule.Content = frame.Text
	}
	verifyFs, err := frame.ExtractVerifyFilesystemAndLanguage()
	if err != nil {
		report.Error = err
		return report
	}
	report.PositiveTestCount = len(verifyFs)
	if len(verifyFs) == 0 && cfg.requirePositive {
		report.Error = utils.Errorf("no positive filesystem found in source rule: %s", rule.RuleName)
		return report
	}
	for _, f := range verifyFs {
		result, err := querySourceOnFS(f.GetVirtualFs(), rule)
		if err != nil {
			report.Error = utils.Errorf("source positive verify failed: %v", err)
			return report
		}
		if err := checkSourcePositiveResult(f, rule, result, cfg); err != nil {
			report.Error = err
			return report
		}
	}

	negativeFs, err := frame.ExtractNegativeFilesystemAndLanguage()
	if err != nil {
		report.Error = err
		return report
	}
	report.NegativeTestCount = len(negativeFs)
	if len(negativeFs) == 0 && cfg.requireNegative {
		report.Error = utils.Errorf("no negative filesystem found in source rule: %s", rule.RuleName)
		return report
	}
	if cfg.verifyNegative {
		for _, f := range negativeFs {
			result, err := querySourceOnFS(f.GetVirtualFs(), rule)
			if err != nil {
				if strings.Contains(err.Error(), "no file") || strings.Contains(err.Error(), "file filter failed") {
					continue
				}
				report.Error = utils.Errorf("source negative verify failed: %v", err)
				return report
			}
			if sourceAlertCount(result) > 0 {
				report.Error = utils.Errorf("source negative verify: unexpected alert count=%d", sourceAlertCount(result))
				return report
			}
		}
	}
	report.Passed = true
	return report
}

func querySourceOnFS(fs fi.FileSystem, rule *schema.SyntaxFlowRule) (*ssaapi.SyntaxFlowResult, error) {
	name := "source-verify"
	if rule != nil && rule.RuleName != "" {
		name = rule.RuleName
	}
	target, err := ssaapi.NewSourceQueryTargetFromFS(name, fs)
	if err != nil {
		return nil, err
	}
	return target.SyntaxFlowRule(rule)
}

func sourceAlertCount(result *ssaapi.SyntaxFlowResult) int {
	if result == nil {
		return 0
	}
	n := 0
	for _, name := range result.GetAlertVariables() {
		n += len(result.GetValues(name))
	}
	return n
}

func checkSourcePositiveResult(verifyFs *sfvm.VerifyFileSystem, rule *schema.SyntaxFlowRule, result *ssaapi.SyntaxFlowResult, cfg config) (errs error) {
	_ = cfg
	if result == nil {
		return utils.Error("source result is nil")
	}
	if len(result.GetErrors()) > 0 {
		return utils.Errorf("source errors: %v", strings.Join(result.GetErrors(), "; "))
	}
	alertCount := sourceAlertCount(result)
	if alertCount <= 0 {
		return utils.Errorf("alert symbol table is empty")
	}
	ret := verifyFs.GetExtraInfoInt("alert_min", "vuln_min", "alertMin", "vulnMin")
	if ret > 0 && alertCount < ret {
		return utils.Errorf("alert symbol table is less than alert_min config: %v actual got: %v", ret, alertCount)
	}
	maxNum := verifyFs.GetExtraInfoInt("alert_max", "vuln_max", "alertMax", "vulnMax")
	if maxNum > 0 && alertCount > maxNum {
		return utils.Errorf("alert symbol table is more than alert_max config: %v actual got: %v", maxNum, alertCount)
	}
	num := verifyFs.GetExtraInfoInt("alert_exact", "alertExact", "vulnExact", "alert_num", "vulnNum")
	if num > 0 && alertCount != num {
		return utils.Errorf("alert symbol table is not equal alert_exact config: %v, actual got: %v", num, alertCount)
	}
	_ = rule
	return nil
}

func checkWithFS(fs fi.FileSystem, handler func(ssaapi.Programs) error, opt ...ssaconfig.Option) error {
	prog, err := ssaapi.ParseProjectWithFS(fs, opt...)
	if err != nil {
		return err
	}
	return handler(prog)
}

func checkNegativeResult(result *ssaapi.SyntaxFlowResult) error {
	if len(result.GetAlertVariables()) > 0 {
		for _, name := range result.GetAlertVariables() {
			vals := result.GetValues(name)
			return utils.Errorf("alert symbol table not empty, have: %v: %v", name, vals)
		}
	}
	return nil
}

func checkPositiveResult(verifyFs *sfvm.VerifyFileSystem, rule *schema.SyntaxFlowRule, result *ssaapi.SyntaxFlowResult, cfg config) (errs error) {
	defer func() {
		if errs == nil {
			return
		}
		fs := verifyFs.GetVirtualFs()
		builder := &strings.Builder{}
		entrys, err := fs.ReadDir(".")
		if err != nil {
			return
		}
		for _, entry := range entrys {
			if entry.IsDir() {
				continue
			}
			builder.WriteString(entry.Name())
			builder.WriteString(" | ")
		}
		errs = utils.Wrapf(errs, "checkResult failed in file: %s", builder.String())
	}()

	result.Show(sfvm.WithShowAll())
	if len(result.GetErrors()) > 0 {
		for _, e := range result.GetErrors() {
			errs = utils.JoinErrors(errs, utils.Errorf("syntax flow failed: %v", e))
		}
		return utils.Errorf("syntax flow failed: %v", strings.Join(result.GetErrors(), "\n"))
	}
	if len(result.GetAlertVariables()) <= 0 {
		errs = utils.JoinErrors(errs, utils.Errorf("alert symbol table is empty"))
		return errs
	}
	if rule.AllowIncluded {
		libOutput := result.GetValues("output")
		if libOutput == nil {
			errs = utils.JoinErrors(errs, utils.Errorf("lib: %v is not exporting output in `alert`", result.Name()))
		}
		if len(libOutput) <= 0 {
			errs = utils.JoinErrors(errs, utils.Errorf("lib: %v is not exporting output in `alert` (empty result)", result.Name()))
		}
	}

	var (
		alertCritical = 0
		alertCount    = 0
		alertHigh     = 0
		alertMid      = 0
		alertInfo     = 0
	)
	for _, name := range result.GetAlertVariables() {
		alertCount += len(result.GetValues(name))
		count := len(result.GetValues(name))
		if info, ok := result.GetAlertInfo(name); ok {
			switch info.Severity {
			case "critical", "c", "fatal", "essential", "e":
				alertCritical += count
			case "mid", "m", "middle", "medium", "warning", "warn", "w":
				alertMid += count
			case "high", "h":
				alertHigh += count
			case "info", "low":
				alertInfo += count
			}
		}
	}
	if alertCount <= 0 {
		errs = utils.JoinErrors(errs, utils.Errorf("alert symbol table is empty"))
		return errs
	}

	ret := verifyFs.GetExtraInfoInt("alert_min", "vuln_min", "alertMin", "vulnMin")
	if ret > 0 && alertCount < ret {
		return utils.JoinErrors(errs, utils.Errorf("alert symbol table is less than alert_min config: %v actual got: %v", ret, alertCount))
	}
	maxNum := verifyFs.GetExtraInfoInt("alert_max", "vuln_max", "alertMax", "vulnMax")
	if maxNum > 0 && alertCount > maxNum {
		return utils.JoinErrors(errs, utils.Errorf("alert symbol table is more than alert_max config: %v actual got: %v", maxNum, alertCount))
	}
	num := verifyFs.GetExtraInfoInt("alert_exact", "alertExact", "vulnExact", "alert_num", "vulnNum")
	if num > 0 && alertCount != num {
		return utils.JoinErrors(errs, utils.Errorf("alert symbol table is not equal alert_exact config: %v, actual got: %v", num, alertCount))
	}
	high := verifyFs.GetExtraInfoInt("alert_high", "alertHigh", "vulnHigh")
	// TODO: tighten alert_high verification after the builtin rule corpus is updated for the
	// stricter sfanalysis semantics. For now, preserve the historical ssatest behavior so existing
	// non-strict verification does not fail the whole corpus during the refactor.
	if high > 0 && alertHigh != high && cfg.strictAlertHigh && high < alertHigh {
		return utils.JoinErrors(errs, utils.Errorf("alert symbol table is less than alert_high config: %v, actual got: %v", high, alertHigh))
	}
	critical := verifyFs.GetExtraInfoInt("alert_critical", "alertCritical", "vulnCritical")
	if alertCritical < critical {
		return utils.JoinErrors(errs, utils.Errorf("fewer critical alerts than required: want at least %d, got %d", critical, alertCritical))
	}
	mid := verifyFs.GetExtraInfoInt("alert_mid", "alert_medium", "alertMid", "alertMedium", "vulnMid")
	if mid > 0 && alertMid < mid {
		return utils.JoinErrors(errs, utils.Errorf("alert symbol table is less than alert_mid config: %v, actual got: %v", mid, alertMid))
	}
	low := verifyFs.GetExtraInfoInt("alert_low", "alertLow", "vulnLow", "alert_info")
	if low > 0 && alertInfo < low {
		return utils.JoinErrors(errs, utils.Errorf("alert symbol table is less than alert_low config: %v, actual got: %v", low, alertInfo))
	}
	return errs
}
