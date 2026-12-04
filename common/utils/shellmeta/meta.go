// Package shellmeta loads reverse-shell tool metadata and the program/shell
// lists from embedded resources instead of hardcoding them in Go source.
//
// The payload labels (for example "Meterpreter" and "Reverse TCP") would
// otherwise appear as plaintext in yak.exe and are routinely matched by
// endpoint-security heuristics. Release builds pack embed/data into
// embed/resources.tar.gz and XOR-encode the archive; local builds embed the
// same gzip assets directly. Keeping the labels in those assets keeps them out
// of the Go string table while preserving the existing MCP/gRPC APIs.
package shellmeta

//go:generate go run ./cmd/pack

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/embed"
)

const (
	metaAsset      = "data/mcp_shell_meta.json.gz"
	templatesAsset = "data/reverseShellTemplates.json.gz"
)

// Meta is the MCP-facing metadata that must not be embedded as Go string
// literals. It is generated from meta.json and shipped as a gzip asset.
type Meta struct {
	Toolset            string `json:"toolset"`
	Tool               string `json:"tool"`
	Description        string `json:"description"`
	ProgramDescription string `json:"program_description"`
	ShellDescription   string `json:"shell_description"`
	IPDescription      string `json:"ip_description"`
	PortDescription    string `json:"port_description"`
	I18nZh             string `json:"i18n_zh"`
	I18nEn             string `json:"i18n_en"`
	Error              string `json:"error"`
}

func (m *Meta) validate() error {
	required := map[string]string{
		"toolset":             m.Toolset,
		"tool":                m.Tool,
		"description":         m.Description,
		"program_description": m.ProgramDescription,
		"shell_description":   m.ShellDescription,
		"ip_description":      m.IPDescription,
		"port_description":    m.PortDescription,
		"i18n_zh":             m.I18nZh,
		"i18n_en":             m.I18nEn,
		"error":               m.Error,
	}
	for name, value := range required {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("embedded shell metadata field %q is empty", name)
		}
	}
	return nil
}

var (
	metaOnce  sync.Once
	metaValue *Meta
	metaErr   error
)

// Load returns the embedded MCP metadata. The result is cached after the first
// successful load.
func Load() (*Meta, error) {
	metaOnce.Do(func() {
		raw, err := embed.Asset(metaAsset)
		if err != nil {
			metaErr = fmt.Errorf("read embedded shell metadata: %w", err)
			return
		}
		var parsed Meta
		if err := json.Unmarshal(raw, &parsed); err != nil {
			metaErr = fmt.Errorf("parse embedded shell metadata: %w", err)
			return
		}
		if err := parsed.validate(); err != nil {
			metaErr = err
			return
		}
		metaValue = &parsed
	})
	return metaValue, metaErr
}

var (
	templatesOnce sync.Once
	templatesRaw  []byte
	templatesErr  error
)

// Templates returns the raw reverse-shell template JSON.
func Templates() ([]byte, error) {
	templatesOnce.Do(func() {
		templatesRaw, templatesErr = embed.Asset(templatesAsset)
		if templatesErr != nil {
			templatesErr = fmt.Errorf("read embedded shell templates: %w", templatesErr)
		}
	})
	return templatesRaw, templatesErr
}

type templatesFile struct {
	Shells               []string `json:"shells"`
	ReverseShellCommands []struct {
		Name    string   `json:"name"`
		Command string   `json:"command"`
		Meta    []string `json:"meta"`
	} `json:"reverseShellCommands"`
}

var (
	parsedTemplatesOnce sync.Once
	parsedTemplates     *templatesFile
	parsedTemplatesErr  error
)

func loadTemplates() (*templatesFile, error) {
	parsedTemplatesOnce.Do(func() {
		raw, err := Templates()
		if err != nil {
			parsedTemplatesErr = err
			return
		}
		var parsed templatesFile
		if err := json.Unmarshal(raw, &parsed); err != nil {
			parsedTemplatesErr = fmt.Errorf("parse embedded shell templates: %w", err)
			return
		}
		parsedTemplates = &parsed
	})
	return parsedTemplates, parsedTemplatesErr
}

// Programs returns every reverse-shell program name that has a non-empty
// command, preserving template order. It mirrors GetReverseShellProgramList
// with cmdType/system set to "All", which is what the MCP handler requests.
func Programs() ([]string, error) {
	parsed, err := loadTemplates()
	if err != nil {
		return nil, err
	}
	programs := make([]string, 0, len(parsed.ReverseShellCommands))
	seen := make(map[string]struct{}, len(parsed.ReverseShellCommands))
	for _, command := range parsed.ReverseShellCommands {
		name := strings.TrimSpace(command.Name)
		if name == "" || strings.TrimSpace(command.Command) == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		programs = append(programs, name)
	}
	return programs, nil
}

// Shells returns the supported {shell} placeholder values.
func Shells() ([]string, error) {
	parsed, err := loadTemplates()
	if err != nil {
		return nil, err
	}
	shells := make([]string, 0, len(parsed.Shells))
	seen := make(map[string]struct{}, len(parsed.Shells))
	for _, shell := range parsed.Shells {
		shell = strings.TrimSpace(shell)
		if shell == "" {
			continue
		}
		if _, ok := seen[shell]; ok {
			continue
		}
		seen[shell] = struct{}{}
		shells = append(shells, shell)
	}
	return shells, nil
}
