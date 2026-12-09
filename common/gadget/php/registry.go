package php

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/gadget"
)

// Unified parameter names shared by every PHP chain. Keeping them stable
// lets the CLI map flags one-to-one onto gadget.Request fields.
const (
	paramFunction   = "function"
	paramParameter  = "parameter"
	paramCommand    = "command"
	paramCode       = "code"
	paramRemotePath = "remote-path"
	paramData       = "data"
	paramTimestamp  = "timestamp"
)

var (
	paramsFuncParam = []gadget.ParamSpec{
		{Name: paramFunction, Desc: "PHP callback function name", Kind: gadget.ParamString, Required: true},
		{Name: paramParameter, Desc: "Argument passed to the callback", Kind: gadget.ParamString, Required: true},
	}
	paramsCommand = []gadget.ParamSpec{
		{Name: paramCommand, Desc: "Shell command to execute", Kind: gadget.ParamString, Required: true},
	}
	paramsCode = []gadget.ParamSpec{
		{Name: paramCode, Desc: "Raw PHP code to evaluate", Kind: gadget.ParamString, Required: true},
	}
	paramsRemotePath = []gadget.ParamSpec{
		{Name: paramRemotePath, Desc: "Remote file path", Kind: gadget.ParamString, Required: true},
	}
	paramsFW1 = []gadget.ParamSpec{
		{Name: paramRemotePath, Desc: "Remote file path to write", Kind: gadget.ParamString, Required: true},
		{Name: paramData, Desc: "Bytes to write to the remote file", Kind: gadget.ParamBytes, Required: true},
		{Name: paramTimestamp, Desc: "Unix timestamp for the log record (0 => now)", Kind: gadget.ParamInt64},
	}
)

// chainGenerator renders one chain after Generate has resolved and
// validated its parameters.
type chainGenerator func(req *gadget.Request, when time.Time) ([]byte, error)

type gadgetEntry struct {
	spec gadget.ChainSpec
	gen  chainGenerator
}

func genFuncParam(fn func(function, parameter string) []byte) chainGenerator {
	return func(req *gadget.Request, _ time.Time) ([]byte, error) {
		return fn(req.Func, req.Param), nil
	}
}

func genCommand(fn func(command string) []byte) chainGenerator {
	return func(req *gadget.Request, _ time.Time) ([]byte, error) {
		return fn(req.Cmd), nil
	}
}

func genCode(fn func(code string) []byte) chainGenerator {
	return func(req *gadget.Request, _ time.Time) ([]byte, error) {
		return fn(req.Code), nil
	}
}

func genRemotePath(fn func(remotePath string) []byte) chainGenerator {
	return func(req *gadget.Request, _ time.Time) ([]byte, error) {
		return fn(req.RemotePath), nil
	}
}

func genNoParams(fn func() []byte) chainGenerator {
	return func(_ *gadget.Request, _ time.Time) ([]byte, error) {
		return fn(), nil
	}
}

func genFuncParamTime(fn func(function, parameter string, when time.Time) []byte) chainGenerator {
	return func(req *gadget.Request, when time.Time) ([]byte, error) {
		return fn(req.Func, req.Param, when), nil
	}
}

func genFW1(fn func(remotePath, data string, when time.Time) []byte) chainGenerator {
	return func(req *gadget.Request, when time.Time) ([]byte, error) {
		return fn(req.RemotePath, string(req.Data), when), nil
	}
}

func withTimestamp(params []gadget.ParamSpec) []gadget.ParamSpec {
	out := append([]gadget.ParamSpec(nil), params...)
	return append(out, gadget.ParamSpec{
		Name: paramTimestamp,
		Desc: "Unix timestamp for the generated record (0 => now)",
		Kind: gadget.ParamInt64,
	})
}

func newGadget(name, family, desc string, params []gadget.ParamSpec, gen chainGenerator) *gadgetEntry {
	return &gadgetEntry{
		spec: gadget.ChainSpec{
			Name:    name,
			Aliases: []string{family + "/" + strings.TrimPrefix(name, family)},
			Family:  family,
			Desc:    desc,
			Params:  append([]gadget.ParamSpec(nil), params...),
		},
		gen: gen,
	}
}

// registryAll returns the authoritative list of every chain exposed by
// the PHP provider. Registration order follows the upstream phpggc
// family layout (Laravel, Symfony, Monolog, WordPress, Magento2,
// Doctrine, Guzzle).
func registryAll() []*gadgetEntry {
	return []*gadgetEntry{
		// Laravel: 22 chains.
		newGadget("LaravelRCE1", "Laravel", "Laravel 5.4.27 PendingBroadcast -> Faker\\Generator (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE1)),
		newGadget("LaravelRCE2", "Laravel", "Laravel 5.4.0-8.6.9 PendingBroadcast -> Events\\Dispatcher (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE2)),
		newGadget("LaravelRCE3", "Laravel", "Laravel 5.5.0-5.8.35 PendingBroadcast -> Notifications\\ChannelManager (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE3)),
		newGadget("LaravelRCE4", "Laravel", "Laravel 5.4.0-8.6.9 PendingBroadcast -> Validation\\Validator extensions (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE4)),
		newGadget("LaravelRCE5", "Laravel", "Laravel 5.8.30 PendingBroadcast -> Mockery EvalLoader PHPCode (__destruct)", paramsCode, genCode(LaravelRCE5)),
		newGadget("LaravelRCE6", "Laravel", "Laravel 5.5-5.8.35 MessageBag -> PendingBroadcast PHPCode (__destruct)", paramsCode, genCode(LaravelRCE6)),
		newGadget("LaravelRCE7", "Laravel", "Laravel <=8.16.1 PendingBroadcast -> Bus\\Dispatcher queueResolver (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE7)),
		newGadget("LaravelRCE8", "Laravel", "Laravel 7.0.0-8.6.9 FileCookieJar -> RequiredIf -> LazyOption (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE8)),
		newGadget("LaravelRCE9", "Laravel", "Laravel 5.4.0-9.1.8 PendingBroadcast -> Bus\\Dispatcher BroadcastEvent (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE9)),
		newGadget("LaravelRCE10", "Laravel", "Laravel 5.6.0-9.1.8 RequiredIf -> Auth\\RequestGuard (__toString)", paramsFuncParam, genFuncParam(LaravelRCE10)),
		newGadget("LaravelRCE11", "Laravel", "Laravel 5.4.0-9.1.8 SMimePart -> PendingBroadcast with reference binding (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE11)),
		newGadget("LaravelRCE12", "Laravel", "Laravel 5.8.35/7.0.0/9.3.10 RollbarHandler -> LazyOption (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE12)),
		newGadget("LaravelRCE13", "Laravel", "Laravel 5.3.0-9.5.1 DatabaseManager extensions (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE13)),
		newGadget("LaravelRCE14", "Laravel", "Laravel 5.3.0-9.5.1 Faker\\ValidGenerator (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE14)),
		newGadget("LaravelRCE15", "Laravel", "Laravel 5.5.0-9.5.1 QueueManager connectors -> RequestGuard (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE15)),
		newGadget("LaravelRCE16", "Laravel", "Laravel 5.6.0-9.5.1 RotatingFileHandler -> RequiredIf -> RequestGuard (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE16)),
		newGadget("LaravelRCE17", "Laravel", "Laravel 10.31.0 PendingSingletonResourceRegistration -> DatabaseManager (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE17)),
		newGadget("LaravelRCE18", "Laravel", "Laravel 10.31.0 FileCookieJar -> PHPUnit MockTrait PHPCode (__destruct)", paramsCode, genCode(LaravelRCE18)),
		newGadget("LaravelRCE19", "Laravel", "Laravel 10.34 Sleep -> Prompts\\Terminal command injection (__destruct)", paramsCommand, genCommand(LaravelRCE19)),
		newGadget("LaravelRCE20", "Laravel", "Laravel 5.6-10.x PendingResourceRegistration -> RequiredIf -> RequestGuard (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE20)),
		newGadget("LaravelRCE21", "Laravel", "Laravel 5.1 Swift DiskKeyCache -> Faker\\ValidGenerator (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE21)),
		newGadget("LaravelRCE22", "Laravel", "Laravel 10.0.0-11.34.2 PendingBroadcast -> CommonMark Environment (__destruct)", paramsFuncParam, genFuncParam(LaravelRCE22)),

		// Symfony: 16 chains.
		newGadget("SymfonyRCE1", "Symfony", "Symfony 3.1.0-3.4.34 ApcuAdapter proc_open (__destruct)", paramsCommand, genCommand(SymfonyRCE1)),
		newGadget("SymfonyRCE2", "Symfony", "Symfony 2.3.42-2.6 ProcessPipes -> PhpEngine PHPCode (__destruct)", paramsCode, genCode(SymfonyRCE2)),
		newGadget("SymfonyRCE3", "Symfony", "Symfony 2.6-2.8.32 WindowsPipes -> PhpEngine PHPCode (__destruct)", paramsCode, genCode(SymfonyRCE3)),
		newGadget("SymfonyRCE4", "Symfony", "Symfony 3.4/4.2/4.3 TagAwareAdapter -> ProxyAdapter (__destruct)", paramsFuncParam, genFuncParam(SymfonyRCE4)),
		newGadget("SymfonyRCE5", "Symfony", "Symfony 5.2 DumpDataCollector -> NullAdapter (__destruct)", paramsFuncParam, genFuncParam(SymfonyRCE5)),
		newGadget("SymfonyRCE6", "Symfony", "Symfony 3.4/4.0-4.1.13 ImportConfigurator -> PhpArrayAdapter proc_open (__destruct)", paramsCommand, genCommand(SymfonyRCE6)),
		newGadget("SymfonyRCE7", "Symfony", "Symfony 3.2-4.3 TagAwareAdapter getTagsByKey (__destruct)", paramsFuncParam, genFuncParam(SymfonyRCE7)),
		newGadget("SymfonyRCE8", "Symfony", "Symfony 3.4-5.2.1 AliasConfigurator -> Router CustomFilterIterator (__destruct)", paramsFuncParam, genFuncParam(SymfonyRCE8)),
		newGadget("SymfonyRCE9", "Symfony", "Symfony 2.6-4.4.18 WindowsPipes -> SortableIterator -> ArrayObject (__destruct)", paramsFuncParam, genFuncParam(SymfonyRCE9)),
		newGadget("SymfonyRCE10", "Symfony", "Symfony 2.0.4-5.4.24 BrowserKit Response -> SortableIterator (__toString)", paramsFuncParam, genFuncParam(SymfonyRCE10)),
		newGadget("SymfonyRCE11", "Symfony", "Symfony 2.0.4-5.4.24 AnonymousToken -> ConstraintViolationList -> SortableIterator (__destruct)", paramsFuncParam, genFuncParam(SymfonyRCE11)),
		newGadget("SymfonyRCE12", "Symfony", "Symfony 1.3-1.5 DiskKeyCache -> sfOutputEscaperArrayDecorator (__destruct)", paramsFuncParam, genFuncParam(SymfonyRCE12)),
		newGadget("SymfonyRCE13", "Symfony", "Symfony 1.2 sfDoctrinePager -> sfOutputEscaperArrayDecorator (Serializable)", paramsFuncParam, genFuncParam(SymfonyRCE13)),
		newGadget("SymfonyRCE14", "Symfony", "Symfony 1.2 PropelDateTime -> sfOutputEscaperObjectDecorator (__wakeup)", withTimestamp(paramsFuncParam), genFuncParamTime(SymfonyRCE14)),
		newGadget("SymfonyRCE15", "Symfony", "Symfony 1.0-1.1.9 MySQLiTableInfo -> sfOutputEscaperArrayDecorator (__wakeup)", paramsFuncParam, genFuncParam(SymfonyRCE15)),
		newGadget("SymfonyRCE16", "Symfony", "Symfony 1.1-1.5.18 sfNamespacedParameterHolder -> sfOutputEscaperArrayDecorator (Serializable)", paramsFuncParam, genFuncParam(SymfonyRCE16)),

		// Monolog: 9 RCE chains + FW1 file write.
		newGadget("MonologRCE1", "Monolog", "Monolog 1.4.1-2.7.0 SyslogUdpHandler -> BufferHandler protected socket (__destruct)", paramsFuncParam, genFuncParam(MonologRCE1)),
		newGadget("MonologRCE2", "Monolog", "Monolog 1.4.1-2.7.0 SyslogUdpHandler -> BufferHandler public socket (__destruct)", paramsFuncParam, genFuncParam(MonologRCE2)),
		newGadget("MonologRCE3", "Monolog", "Monolog 1.1.0-1.10.0 BufferHandler -> NativeMailerHandler (__destruct)", paramsFuncParam, genFuncParam(MonologRCE3)),
		newGadget("MonologRCE4", "Monolog", "Monolog <=2.4.4 NativeMailerHandler exim4 command injection (__destruct)", paramsCommand, genCommand(MonologRCE4)),
		newGadget("MonologRCE5", "Monolog", "Monolog 1.25-2.7.0 FingersCrossedHandler -> GroupHandler (__destruct)", paramsFuncParam, genFuncParam(MonologRCE5)),
		newGadget("MonologRCE6", "Monolog", "Monolog 1.10.0-2.7.0 FingersCrossedHandler -> BufferHandler (__destruct)", paramsFuncParam, genFuncParam(MonologRCE6)),
		newGadget("MonologRCE7", "Monolog", "Monolog 1.10.0-2.7.0 self-referencing FingersCrossedHandler (__destruct)", paramsFuncParam, genFuncParam(MonologRCE7)),
		newGadget("MonologRCE8", "Monolog", "Monolog 3.0.0-3.1.0 GroupHandler -> BufferHandler -> LogRecord enum (__destruct)", paramsFuncParam, genFuncParam(MonologRCE8)),
		newGadget("MonologRCE9", "Monolog", "Monolog 3.0.0-3.1.0 FingersCrossedHandler -> LogRecord enum (__destruct)", paramsFuncParam, genFuncParam(MonologRCE9)),
		newGadget("MonologFW1", "Monolog", "Monolog 3.0.0-3.1.0 GroupHandler -> DeduplicationHandler file write (__destruct)", paramsFW1, genFW1(MonologFW1)),

		// WordPress: 2 chains.
		newGadget("WordPressRCE1", "WordPress", "WordPress <=6.3.1 WP_Theme -> WP_Block_List -> WpOrg\\Requests (__toString)", paramsFuncParam, genFuncParam(WordPressRCE1)),
		newGadget("WordPressRCE2", "WordPress", "WordPress 6.4.0-6.4.1 WP_HTML_Token on_destroy callback (__destruct)", paramsFuncParam, genFuncParam(WordPressRCE2)),

		// Magento2: 2 chains.
		newGadget("Magento2FD1", "Magento2", "Magento2 all versions RemoteStorage Image file delete (__destruct)", paramsRemotePath, genRemotePath(Magento2FD1)),
		newGadget("Magento2FD2", "Magento2", "Magento2 all versions RemoteStorage TmpFileCopier file delete (__destruct)", paramsRemotePath, genRemotePath(Magento2FD2)),

		// Doctrine: 2 chains.
		newGadget("DoctrineRCE1", "Doctrine", "Doctrine 1.5.1-2.7.2 CacheAdapter + MockFileSessionStorage PHPCode (__destruct)", paramsCode, genCode(DoctrineRCE1)),
		newGadget("DoctrineRCE2", "Doctrine", "Doctrine 1.11.0-2.3.2 CacheAdapter -> RedisProxy -> SchemaAssetsFilterManager (__destruct)", paramsFuncParam, genFuncParam(DoctrineRCE2)),

		// Guzzle: 2 chains.
		newGadget("GuzzleRCE1", "Guzzle", "Guzzle 6.0.0-6.3.2 FnStream -> HandlerStack resolve (__destruct)", paramsFuncParam, genFuncParam(GuzzleRCE1)),
		newGadget("GuzzleINFO1", "Guzzle", "Guzzle 6.0.0-6.3.2 FnStream phpinfo (__destruct)", nil, genNoParams(GuzzleINFO1)),
	}
}

type provider struct {
	specs  []gadget.ChainSpec
	byName map[string]*gadgetEntry
}

var _ gadget.Provider = (*provider)(nil)

// NewProvider builds the PHP gadget provider. Every canonical name and
// alias is indexed through gadget.NormalizeName so lookups tolerate
// case, '/', '_', '-' and '.' variations.
func NewProvider() gadget.Provider {
	return newProvider()
}

func newProvider() *provider {
	entries := registryAll()
	p := &provider{
		specs:  make([]gadget.ChainSpec, 0, len(entries)),
		byName: make(map[string]*gadgetEntry, len(entries)*2),
	}
	for _, e := range entries {
		p.specs = append(p.specs, e.spec)
		p.byName[gadget.NormalizeName(e.spec.Name)] = e
		for _, alias := range e.spec.Aliases {
			p.byName[gadget.NormalizeName(alias)] = e
		}
	}
	return p
}

func (p *provider) Lang() string { return "php" }

func (p *provider) Aliases() []string { return []string{"phpggc"} }

func cloneChainSpec(spec gadget.ChainSpec) gadget.ChainSpec {
	spec.Aliases = append([]string(nil), spec.Aliases...)
	spec.Params = append([]gadget.ParamSpec(nil), spec.Params...)
	spec.Formatters = append([]string(nil), spec.Formatters...)
	return spec
}

func (p *provider) List() []gadget.ChainSpec {
	out := make([]gadget.ChainSpec, len(p.specs))
	for i, spec := range p.specs {
		out[i] = cloneChainSpec(spec)
	}
	return out
}

func (p *provider) Get(name string) (gadget.ChainSpec, bool) {
	e, ok := p.byName[gadget.NormalizeName(name)]
	if !ok {
		return gadget.ChainSpec{}, false
	}
	return cloneChainSpec(e.spec), true
}

// Generate resolves name (canonical or alias), fills any omitted named
// fields from req.Args in Param declaration order, validates required
// parameters and renders the chain.
func (p *provider) Generate(name string, req *gadget.Request) ([]byte, error) {
	e, ok := p.byName[gadget.NormalizeName(name)]
	if !ok {
		return nil, fmt.Errorf("php: unknown gadget chain %q (provider exposes %d chains; use List() to inspect names)", name, len(p.specs))
	}
	if req == nil {
		req = &gadget.Request{}
	}
	filled := *req
	filled.Args = append([]string(nil), req.Args...)

	if err := fillFromArgs(&filled, e.spec.Params); err != nil {
		return nil, fmt.Errorf("php: chain %s: %w", e.spec.Name, err)
	}
	if missing := missingRequired(&filled, e.spec.Params); len(missing) > 0 {
		return nil, fmt.Errorf(
			"php: chain %s is missing required parameter(s): %s; expected parameters: %s",
			e.spec.Name, strings.Join(missing, ", "), expectedParams(e.spec.Params),
		)
	}

	when := time.Now()
	if filled.Timestamp != 0 {
		when = time.Unix(filled.Timestamp, 0)
	}
	return e.gen(&filled, when)
}

// fillFromArgs maps positional arguments onto the chain's declared
// parameters in order. A positional value is only consumed when the
// corresponding named field was left empty, so callers can mix flags
// with a trailing positional fallback (e.g. --function system id).
func fillFromArgs(req *gadget.Request, params []gadget.ParamSpec) error {
	argIdx := 0
	for _, ps := range params {
		if reqParamPresent(req, ps.Name) {
			continue
		}
		if argIdx >= len(req.Args) {
			continue
		}
		if err := assignParam(req, ps.Name, req.Args[argIdx]); err != nil {
			return err
		}
		argIdx++
	}
	return nil
}

func reqParamPresent(req *gadget.Request, name string) bool {
	switch name {
	case paramFunction:
		return strings.TrimSpace(req.Func) != ""
	case paramParameter:
		return strings.TrimSpace(req.Param) != ""
	case paramCommand:
		return strings.TrimSpace(req.Cmd) != ""
	case paramCode:
		return strings.TrimSpace(req.Code) != ""
	case paramRemotePath:
		return strings.TrimSpace(req.RemotePath) != ""
	case paramData:
		return len(req.Data) > 0
	case paramTimestamp:
		return req.Timestamp != 0
	default:
		return false
	}
}

func assignParam(req *gadget.Request, name, value string) error {
	switch name {
	case paramFunction:
		req.Func = value
	case paramParameter:
		req.Param = value
	case paramCommand:
		req.Cmd = value
	case paramCode:
		req.Code = value
	case paramRemotePath:
		req.RemotePath = value
	case paramData:
		req.Data = []byte(value)
	case paramTimestamp:
		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return fmt.Errorf("parameter %q expects a Unix timestamp (int64): %w", name, err)
		}
		req.Timestamp = n
	default:
		return fmt.Errorf("unsupported parameter %q", name)
	}
	return nil
}

func missingRequired(req *gadget.Request, params []gadget.ParamSpec) []string {
	var missing []string
	for _, ps := range params {
		if ps.Required && !reqParamPresent(req, ps.Name) {
			missing = append(missing, ps.Name)
		}
	}
	return missing
}

func expectedParams(params []gadget.ParamSpec) string {
	if len(params) == 0 {
		return "(none)"
	}
	parts := make([]string, 0, len(params))
	for _, ps := range params {
		part := ps.Name + " (" + string(ps.Kind)
		if ps.Required {
			part += ", required"
		} else {
			part += ", optional"
		}
		part += ")"
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}
