package ssaconfig

import (
	"strings"

	"github.com/pkg/errors"
)

// FrontendKind names the broad class of SSA frontend that produces a program.
//
// Only two kinds exist on purpose. Every source language keeps the historical
// path and is a "source" frontend. Everything that is not source is "binary":
// a native executable lifted through reify, or a Java archive decompiled to
// Java source and then compiled by the Java frontend. The archive case is a
// binary sub-type, not a third top-level kind, so a caller only ever asks for
// "source", "binary", or both.
type FrontendKind string

const (
	// FrontendKindSource is every source language frontend (the default).
	FrontendKindSource FrontendKind = "source"
	// FrontendKindBinary is every non-source input: native executables and
	// Java archives. Sub-types (native / java-archive) stay internal.
	FrontendKindBinary FrontendKind = "binary"
)

// frontendKindOrder is the canonical order: source first, because it is the
// default and the one every historical run used.
var frontendKindOrder = []FrontendKind{
	FrontendKindSource,
	FrontendKindBinary,
}

func (k FrontendKind) String() string {
	return string(k)
}

// IsSource reports whether the kind is the source-language frontend. The empty
// value means source, so an old config that never named a kind keeps working.
func (k FrontendKind) IsSource() bool {
	return k == "" || k == FrontendKindSource
}

// GetAllFrontendKinds returns the supported kinds in canonical order.
func GetAllFrontendKinds() []FrontendKind {
	out := make([]FrontendKind, len(frontendKindOrder))
	copy(out, frontendKindOrder)
	return out
}

// ParseFrontendKind resolves every accepted spelling of a kind. An empty value
// means source: that is the historical behaviour and the compatibility rule.
func ParseFrontendKind(raw string) (FrontendKind, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "source", "language", "lang":
		return FrontendKindSource, nil
	case "binary", "bin":
		return FrontendKindBinary, nil
	}
	return "", errors.Errorf(
		"unsupported frontend kind %q (want %q or %q)",
		raw, FrontendKindSource, FrontendKindBinary,
	)
}

// NormalizeFrontendKind maps the empty value to source and passes a known kind
// through. An unknown kind is returned unchanged so a caller can report it.
func NormalizeFrontendKind(kind FrontendKind) FrontendKind {
	if kind == "" {
		return FrontendKindSource
	}
	return kind
}

// FrontendConfig declares which frontend kinds a compile or scan runs.
type FrontendConfig struct {
	// Kind is the kind of this compile config. Empty means source.
	Kind FrontendKind `json:"kind,omitempty"`
	// Include lists the kinds a scan requests. Empty means [source].
	Include []FrontendKind `json:"include,omitempty"`
}

// GetFrontend returns the frontend section, or nil when the config has none.
func (c *Config) GetFrontend() *FrontendConfig {
	if c == nil {
		return nil
	}
	return c.Frontend
}

// GetFrontendKind returns the kind of this compile config, normalized so that
// an unset value reads as source.
func (c *Config) GetFrontendKind() FrontendKind {
	if c == nil || c.Frontend == nil {
		return FrontendKindSource
	}
	return NormalizeFrontendKind(c.Frontend.Kind)
}

// GetFrontendKinds returns the requested scan kinds. An empty request means
// source only, which is the unchanged default.
func (c *Config) GetFrontendKinds() []FrontendKind {
	if c == nil || c.Frontend == nil || len(c.Frontend.Include) == 0 {
		return []FrontendKind{FrontendKindSource}
	}
	out := make([]FrontendKind, 0, len(c.Frontend.Include))
	for _, kind := range c.Frontend.Include {
		out = append(out, NormalizeFrontendKind(kind))
	}
	return out
}

// SetFrontendKind sets the kind of this compile config.
func (c *Config) SetFrontendKind(kind FrontendKind) {
	if c == nil {
		return
	}
	if c.Frontend == nil {
		c.Frontend = &FrontendConfig{}
	}
	c.Frontend.Kind = NormalizeFrontendKind(kind)
}

// SetFrontendKinds replaces the requested scan kinds. The empty list restores
// the default (source only).
func (c *Config) SetFrontendKinds(kinds ...FrontendKind) {
	if c == nil {
		return
	}
	if c.Frontend == nil {
		c.Frontend = &FrontendConfig{}
	}
	if len(kinds) == 0 {
		c.Frontend.Include = nil
		return
	}
	out := make([]FrontendKind, 0, len(kinds))
	for _, kind := range kinds {
		out = append(out, NormalizeFrontendKind(kind))
	}
	c.Frontend.Include = out
}

// WithFrontendKind sets the kind of this compile config
// (exported as ssa.withFrontendKind).
func WithFrontendKind(kind FrontendKind) Option {
	return func(c *Config) error {
		if c == nil {
			return nil
		}
		normalized, err := ParseFrontendKind(string(kind))
		if err != nil {
			return err
		}
		c.SetFrontendKind(normalized)
		return nil
	}
}

// WithFrontendKinds sets the requested scan kinds
// (exported as ssa.withFrontendKinds). No arguments restores source only.
func WithFrontendKinds(kinds ...FrontendKind) Option {
	return func(c *Config) error {
		if c == nil {
			return nil
		}
		normalized := make([]FrontendKind, 0, len(kinds))
		for _, kind := range kinds {
			parsed, err := ParseFrontendKind(string(kind))
			if err != nil {
				return err
			}
			normalized = append(normalized, parsed)
		}
		c.SetFrontendKinds(normalized...)
		return nil
	}
}

// normalizeFrontendConfig validates every kind a JSON config carries. A JSON
// config must not silently degrade to source when the author misspelled a kind:
// the binary pass would never run and the report would look successful.
func normalizeFrontendConfig(c *Config) error {
	if c == nil || c.Frontend == nil {
		return nil
	}
	if c.Frontend.Kind != "" {
		kind, err := ParseFrontendKind(string(c.Frontend.Kind))
		if err != nil {
			return err
		}
		c.Frontend.Kind = kind
	}
	if len(c.Frontend.Include) == 0 {
		c.Frontend.Include = nil
		return nil
	}
	include := make([]FrontendKind, 0, len(c.Frontend.Include))
	seen := make(map[FrontendKind]struct{}, len(c.Frontend.Include))
	for _, raw := range c.Frontend.Include {
		kind, err := ParseFrontendKind(string(raw))
		if err != nil {
			return err
		}
		if _, ok := seen[kind]; ok {
			continue
		}
		seen[kind] = struct{}{}
		include = append(include, kind)
	}
	c.Frontend.Include = include
	return nil
}
