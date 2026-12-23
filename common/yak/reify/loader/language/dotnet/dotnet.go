// Package dotnet is the .NET language layer. It recognizes managed PE
// artifacts from the CLI metadata mapped by the PE loader and recovers
// assembly, runtime and Type::Method symbol facts without decoding IL.
package dotnet

import (
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/loader/internal/dotnetmeta"
)

// DotNet implements the language layer for ECMA-335 assemblies.
type DotNet struct{}

func (DotNet) Kind() core.Language { return core.LanguageDotNet }

// SupportsBytecode marks this layer as eligible for KindBytecode artifacts.
func (DotNet) SupportsBytecode() bool { return true }

// Strings registers a basic string model. .NET user strings live in the #US
// metadata heap behind compressed-length UTF-16LE tokens; the generic value
// model does not decode that heap yet, and the report records the limitation.
func (DotNet) Strings() core.Strings {
	return core.Strings{
		Layout:   core.StringLayoutPointerLength,
		Encoding: core.StringEncodingUTF8,
	}
}

type artifactMetadata struct {
	meta        *dotnetmeta.Image
	header      dotnetmeta.CLIHeader
	diagnostics []core.Diagnostic
}

func loadArtifactMetadata(a *core.Artifact) (*artifactMetadata, error) {
	if a == nil || a.Image == nil || a.Reader == nil {
		return nil, fmt.Errorf("dotnet: artifact has no readable image")
	}
	metaBytes, err := sectionBytes(a, ".dotnet.meta")
	if err != nil {
		return nil, err
	}
	cliBytes, err := sectionBytes(a, ".dotnet.cli")
	if err != nil {
		return nil, err
	}
	if len(cliBytes) < dotnetmeta.CLIHeaderSize {
		return nil, fmt.Errorf("dotnet: .dotnet.cli is %d bytes, want %d", len(cliBytes), dotnetmeta.CLIHeaderSize)
	}
	header, err := dotnetmeta.ParseCLIHeader(cliBytes)
	if err != nil {
		return nil, fmt.Errorf("dotnet: %w", err)
	}
	if int(header.MetadataSize) != len(metaBytes) {
		return nil, fmt.Errorf("dotnet: metadata size %d does not match .dotnet.meta section %d", header.MetadataSize, len(metaBytes))
	}
	meta, diagnostics, err := dotnetmeta.ParseMetadata(metaBytes)
	if err != nil {
		return nil, fmt.Errorf("dotnet: parse metadata: %w", err)
	}
	return &artifactMetadata{meta: meta, header: header, diagnostics: diagnostics}, nil
}

func sectionBytes(a *core.Artifact, name string) ([]byte, error) {
	for index := range a.Image.Sections {
		section := &a.Image.Sections[index]
		if section.Name != name || section.FileSize == 0 {
			continue
		}
		if section.FileSize > ^uint64(0)-section.FileOffset {
			return nil, fmt.Errorf("dotnet: section %s range overflows", name)
		}
		if section.FileOffset+section.FileSize > uint64(a.Reader.Size()) {
			return nil, fmt.Errorf("dotnet: section %s exceeds the artifact reader", name)
		}
		return a.Reader.Bytes(section.FileOffset, section.FileSize)
	}
	return nil, fmt.Errorf("dotnet: section %s is missing", name)
}

func (DotNet) Detect(a *core.Artifact) *core.LanguageReport {
	loaded, err := loadArtifactMetadata(a)
	if err != nil {
		return nil
	}
	meta, header := loaded.meta, loaded.header
	runtime := "CLR " + header.RuntimeVersion()
	if meta.MetadataVersion != "" {
		runtime += " / " + meta.MetadataVersion
	}
	report := &core.LanguageReport{
		Language:   core.LanguageDotNet,
		Confidence: core.ConfidenceCertain,
		Runtime:    runtime,
		Evidence: []core.LanguageEvidence{
			{Source: "section", Detail: ".dotnet.meta"},
			{Source: "section", Detail: ".dotnet.cli"},
			{Source: "cli", Detail: fmt.Sprintf("runtime %s, flags 0x%x, entry token 0x%08x", header.RuntimeVersion(), header.Flags, header.EntryPointToken)},
		},
		Notes: []string{
			"CIL lifting does not yet model cross-block evaluation stacks or exception-handler edges",
			"dotnet strings are stored as compressed-length UTF-16LE tokens in the #US heap; the registered string model does not decode #US",
		},
	}
	if meta.MetadataVersion != "" {
		report.Evidence = append(report.Evidence, core.LanguageEvidence{Source: "metadata", Detail: "metadata version " + meta.MetadataVersion})
	}
	if meta.ModuleName != "" {
		report.Evidence = append(report.Evidence, core.LanguageEvidence{Source: "metadata", Detail: "module " + meta.ModuleName})
	}
	if meta.Assembly != nil {
		detail := "assembly " + meta.Assembly.Name
		if meta.Assembly.Version != "" {
			detail += " version " + meta.Assembly.Version
		}
		if meta.Assembly.PublicKeyToken != "" {
			detail += " publicKeyToken=" + meta.Assembly.PublicKeyToken
		}
		report.Evidence = append(report.Evidence, core.LanguageEvidence{Source: "metadata", Detail: detail})
	}
	summary := meta.Summary()
	report.Evidence = append(report.Evidence, core.LanguageEvidence{
		Source: "metadata",
		Detail: fmt.Sprintf("types=%d methods=%d il_methods=%d", summary.Types, summary.Methods, summary.ILMethods),
	})
	if mixedMode(meta) {
		report.Notes = append(report.Notes, "mixed-mode image: native machine-code method bodies are not lifted; only IL methods are recovered")
	}
	for _, diagnostic := range loaded.diagnostics {
		report.Notes = append(report.Notes, fmt.Sprintf("metadata diagnostic %s: %s", diagnostic.Code, diagnostic.Message))
	}
	return report
}

func mixedMode(meta *dotnetmeta.Image) bool {
	for index := range meta.Methods {
		method := &meta.Methods[index]
		if method.RVA != 0 && !method.IsIL() {
			return true
		}
	}
	return false
}

// Recover returns one function symbol per IL method with structured Identity.
func (DotNet) Recover(a *core.Artifact) ([]symbol.Symbol, error) {
	loaded, err := loadArtifactMetadata(a)
	if err != nil {
		return nil, err
	}
	meta := loaded.meta
	result := make([]symbol.Symbol, 0, len(meta.Methods))
	for index := range meta.Methods {
		method := &meta.Methods[index]
		if !method.IsIL() {
			continue
		}
		address, ok := methodAddress(a, method)
		if !ok {
			continue
		}
		result = append(result, symbol.Symbol{
			Name:     meta.MethodSymbolName(method),
			Address:  address,
			Size:     methodBodySize(a, address),
			Kind:     symbol.SymbolFunction,
			Source:   symbol.SourceDotNetMeta,
			Identity: methodIdentity(meta, method),
		})
	}
	return result, nil
}

func methodAddress(a *core.Artifact, method *dotnetmeta.Method) (uint64, bool) {
	if method == nil || method.RVA == 0 || a == nil || a.Image == nil {
		return 0, false
	}
	base := a.Image.Base
	if base > ^uint64(0)-uint64(method.RVA) {
		return 0, false
	}
	return base + uint64(method.RVA), true
}

func methodBodySize(a *core.Artifact, address uint64) uint64 {
	if a == nil || a.Image == nil || a.Reader == nil {
		return 0
	}
	section, ok := a.Image.SectionAt(address)
	if !ok || section == nil || section.FileSize == 0 {
		return 0
	}
	delta := address - section.VirtualAddress
	if delta >= section.FileSize || delta >= section.MemorySize {
		return 0
	}
	length := min(section.FileSize-delta, uint64(12))
	if length == 0 {
		return 0
	}
	data, err := a.Reader.Bytes(section.FileOffset+delta, length)
	if err != nil {
		return 0
	}
	header, err := dotnetmeta.ParseBodyHeader(data)
	if err != nil {
		return 0
	}
	return header.TotalSize()
}

func methodIdentity(meta *dotnetmeta.Image, method *dotnetmeta.Method) *symbol.Identity {
	identity := &symbol.Identity{
		Function: method.Name,
		Generic:  method.GenericArity > 0,
	}
	if method.DeclaringType >= 0 && int(method.DeclaringType) < len(meta.Types) {
		typ := &meta.Types[method.DeclaringType]
		identity.Package = typ.Namespace
		identity.Receiver = typ.FullName
		if identity.Receiver == "" {
			identity.Receiver = typ.Name
		}
	} else if meta.ModuleName != "" {
		identity.Package = meta.ModuleName
	}
	return identity
}

func (DotNet) RecoveryEvidence(count int) core.LanguageEvidence {
	return core.LanguageEvidence{
		Source: symbol.SourceDotNetMeta,
		Detail: fmt.Sprintf("%d IL methods", count),
	}
}
