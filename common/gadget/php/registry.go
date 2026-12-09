package php

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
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

type chainParamMetadata struct {
	Name     string `json:"name"`
	Desc     string `json:"desc"`
	Kind     string `json:"kind"`
	Required bool   `json:"required"`
	Default  string `json:"default,omitempty"`
}

type chainMetadata struct {
	Name    string               `json:"name"`
	Aliases []string             `json:"aliases"`
	Family  string               `json:"family"`
	Desc    string               `json:"desc"`
	Params  []chainParamMetadata `json:"params"`
}

var (
	chainMetadataOnce  sync.Once
	chainMetadataCache []chainMetadata
)

func loadChainMetadata() []chainMetadata {
	chainMetadataOnce.Do(func() {
		if err := json.Unmarshal([]byte(mustResource("chains.json")), &chainMetadataCache); err != nil {
			panic(fmt.Sprintf("parse php chain metadata failed: %v", err))
		}
		if len(chainMetadataCache) == 0 {
			panic("php chain metadata is empty")
		}
	})
	return chainMetadataCache
}

// chainGenerators maps each public chain name to its renderer. Names,
// aliases and parameter metadata live in static/chains.json; only the
// code pointer stays in Go.
var chainGenerators = map[string]chainGenerator{
	"LaravelRCE1":   genFuncParam(LaravelRCE1),
	"LaravelRCE2":   genFuncParam(LaravelRCE2),
	"LaravelRCE3":   genFuncParam(LaravelRCE3),
	"LaravelRCE4":   genFuncParam(LaravelRCE4),
	"LaravelRCE5":   genCode(LaravelRCE5),
	"LaravelRCE6":   genCode(LaravelRCE6),
	"LaravelRCE7":   genFuncParam(LaravelRCE7),
	"LaravelRCE8":   genFuncParam(LaravelRCE8),
	"LaravelRCE9":   genFuncParam(LaravelRCE9),
	"LaravelRCE10":  genFuncParam(LaravelRCE10),
	"LaravelRCE11":  genFuncParam(LaravelRCE11),
	"LaravelRCE12":  genFuncParam(LaravelRCE12),
	"LaravelRCE13":  genFuncParam(LaravelRCE13),
	"LaravelRCE14":  genFuncParam(LaravelRCE14),
	"LaravelRCE15":  genFuncParam(LaravelRCE15),
	"LaravelRCE16":  genFuncParam(LaravelRCE16),
	"LaravelRCE17":  genFuncParam(LaravelRCE17),
	"LaravelRCE18":  genCode(LaravelRCE18),
	"LaravelRCE19":  genCommand(LaravelRCE19),
	"LaravelRCE20":  genFuncParam(LaravelRCE20),
	"LaravelRCE21":  genFuncParam(LaravelRCE21),
	"LaravelRCE22":  genFuncParam(LaravelRCE22),
	"SymfonyRCE1":   genCommand(SymfonyRCE1),
	"SymfonyRCE2":   genCode(SymfonyRCE2),
	"SymfonyRCE3":   genCode(SymfonyRCE3),
	"SymfonyRCE4":   genFuncParam(SymfonyRCE4),
	"SymfonyRCE5":   genFuncParam(SymfonyRCE5),
	"SymfonyRCE6":   genCommand(SymfonyRCE6),
	"SymfonyRCE7":   genFuncParam(SymfonyRCE7),
	"SymfonyRCE8":   genFuncParam(SymfonyRCE8),
	"SymfonyRCE9":   genFuncParam(SymfonyRCE9),
	"SymfonyRCE10":  genFuncParam(SymfonyRCE10),
	"SymfonyRCE11":  genFuncParam(SymfonyRCE11),
	"SymfonyRCE12":  genFuncParam(SymfonyRCE12),
	"SymfonyRCE13":  genFuncParam(SymfonyRCE13),
	"SymfonyRCE14":  genFuncParamTime(SymfonyRCE14),
	"SymfonyRCE15":  genFuncParam(SymfonyRCE15),
	"SymfonyRCE16":  genFuncParam(SymfonyRCE16),
	"MonologRCE1":   genFuncParam(MonologRCE1),
	"MonologRCE2":   genFuncParam(MonologRCE2),
	"MonologRCE3":   genFuncParam(MonologRCE3),
	"MonologRCE4":   genCommand(MonologRCE4),
	"MonologRCE5":   genFuncParam(MonologRCE5),
	"MonologRCE6":   genFuncParam(MonologRCE6),
	"MonologRCE7":   genFuncParam(MonologRCE7),
	"MonologRCE8":   genFuncParam(MonologRCE8),
	"MonologRCE9":   genFuncParam(MonologRCE9),
	"MonologFW1":    genFW1(MonologFW1),
	"WordPressRCE1": genFuncParam(WordPressRCE1),
	"WordPressRCE2": genFuncParam(WordPressRCE2),
	"Magento2FD1":   genRemotePath(Magento2FD1),
	"Magento2FD2":   genRemotePath(Magento2FD2),
	"DoctrineRCE1":  genCode(DoctrineRCE1),
	"DoctrineRCE2":  genFuncParam(DoctrineRCE2),
	"GuzzleRCE1":    genFuncParam(GuzzleRCE1),
	"GuzzleINFO1":   genNoParams(GuzzleINFO1),
}

// registryAll returns the authoritative list of every chain exposed by
// the PHP provider. Registration order follows static/chains.json, which
// mirrors the upstream phpggc family layout.
func registryAll() []*gadgetEntry {
	metas := loadChainMetadata()
	entries := make([]*gadgetEntry, 0, len(metas))
	for _, meta := range metas {
		gen, ok := chainGenerators[meta.Name]
		if !ok {
			panic(fmt.Sprintf("php chain %q has metadata but no generator", meta.Name))
		}
		params := make([]gadget.ParamSpec, 0, len(meta.Params))
		for _, p := range meta.Params {
			params = append(params, gadget.ParamSpec{
				Name:     p.Name,
				Desc:     p.Desc,
				Kind:     gadget.ParamKind(p.Kind),
				Required: p.Required,
				Default:  p.Default,
			})
		}
		entries = append(entries, &gadgetEntry{
			spec: gadget.ChainSpec{
				Name:    meta.Name,
				Aliases: append([]string(nil), meta.Aliases...),
				Family:  meta.Family,
				Desc:    meta.Desc,
				Params:  params,
			},
			gen: gen,
		})
	}
	return entries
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
