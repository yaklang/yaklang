// Package dotnet is the .NET language layer. It recognizes managed PE
// artifacts from the CLI metadata mapped by the PE loader and recovers
// assembly, runtime and Type::Method symbol facts without decoding IL.
package dotnet

import (
	"fmt"
	"io"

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

func loadArtifactMetadata(a *core.Artifact) (*dotnetmeta.CachedMetadata, error) {
	if a == nil || a.Image == nil || a.Reader == nil {
		return nil, fmt.Errorf("dotnet: artifact has no readable image")
	}
	metaSection, err := artifactSection(a, ".dotnet.meta")
	if err != nil {
		return nil, err
	}
	cliSection, err := artifactSection(a, ".dotnet.cli")
	if err != nil {
		return nil, err
	}
	if cliSection.FileSize < dotnetmeta.CLIHeaderSize {
		return nil, fmt.Errorf("dotnet: .dotnet.cli is %d bytes, want %d", cliSection.FileSize, dotnetmeta.CLIHeaderSize)
	}
	var cliRaw [dotnetmeta.CLIHeaderSize]byte
	if err := readReaderAt(a.Reader, cliSection.FileOffset, cliRaw[:]); err != nil {
		return nil, fmt.Errorf("dotnet: read .dotnet.cli: %w", err)
	}
	header, err := dotnetmeta.ParseCLIHeader(cliRaw[:])
	if err != nil {
		return nil, fmt.Errorf("dotnet: %w", err)
	}
	if uint64(header.MetadataSize) != metaSection.FileSize {
		return nil, fmt.Errorf("dotnet: metadata size %d does not match .dotnet.meta section %d", header.MetadataSize, metaSection.FileSize)
	}
	key, err := dotnetmeta.MetadataKeyFromReader(a.Reader, metaSection.FileOffset, metaSection.FileSize)
	if err != nil {
		return nil, fmt.Errorf("dotnet: %w", err)
	}
	if entry := dotnetmeta.LookupMetadata(key, metaSection.FileSize); entry != nil {
		return cachedWithHeader(entry, header), nil
	}
	entry, err := dotnetmeta.LoadMetadata(key, metaSection.FileSize, func() (*dotnetmeta.CachedMetadata, error) {
		metaBytes, err := sectionBytes(a, ".dotnet.meta")
		if err != nil {
			return nil, err
		}
		meta, diagnostics, err := dotnetmeta.ParseMetadata(metaBytes)
		if err != nil {
			return nil, fmt.Errorf("dotnet: parse metadata: %w", err)
		}
		imageBase, _ := artifactImageBase(a)
		return &dotnetmeta.CachedMetadata{
			Image: meta, Diagnostics: diagnostics, CLIHeader: header, ImageBase: imageBase,
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return cachedWithHeader(entry, header), nil
}

func cachedWithHeader(entry *dotnetmeta.CachedMetadata, header dotnetmeta.CLIHeader) *dotnetmeta.CachedMetadata {
	if entry.CLIHeader == header {
		return entry
	}
	return &dotnetmeta.CachedMetadata{
		Image: entry.Image, Diagnostics: entry.Diagnostics, CLIHeader: header, ImageBase: entry.ImageBase,
	}
}

func artifactSection(a *core.Artifact, name string) (*core.Section, error) {
	if a == nil || a.Image == nil {
		return nil, fmt.Errorf("dotnet: artifact has no readable image")
	}
	for index := range a.Image.Sections {
		section := &a.Image.Sections[index]
		if section.Name == name && section.FileSize != 0 {
			return section, nil
		}
	}
	return nil, fmt.Errorf("dotnet: section %s is missing", name)
}

func readReaderAt(reader *core.ByteReader, offset uint64, dst []byte) error {
	n, err := reader.ReadAt(dst, int64(offset))
	if n < len(dst) || (err != nil && err != io.EOF) {
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return err
	}
	return nil
}

func artifactImageBase(a *core.Artifact) (uint64, bool) {
	section, err := artifactSection(a, ".dotnet.pe")
	if err == nil {
		readMem := func(address uint64, size int) ([]byte, bool) {
			if address < dotnetmeta.PEBaseAddr {
				return nil, false
			}
			relative := address - dotnetmeta.PEBaseAddr
			if uint64(size) > section.FileSize || relative > section.FileSize-uint64(size) {
				return nil, false
			}
			data := make([]byte, size)
			if err := readReaderAt(a.Reader, section.FileOffset+relative, data); err != nil {
				return nil, false
			}
			return data, true
		}
		if base, err := dotnetmeta.ReadPEImageBase(readMem); err == nil {
			return base, true
		}
	}
	if a != nil && a.Image != nil {
		return a.Image.Base, true
	}
	return 0, false
}

func sectionBytes(a *core.Artifact, name string) ([]byte, error) {
	section, err := artifactSection(a, name)
	if err != nil {
		return nil, err
	}
	if section.FileSize > ^uint64(0)-section.FileOffset {
		return nil, fmt.Errorf("dotnet: section %s range overflows", name)
	}
	if section.FileOffset+section.FileSize > uint64(a.Reader.Size()) {
		return nil, fmt.Errorf("dotnet: section %s exceeds the artifact reader", name)
	}
	return a.Reader.Bytes(section.FileOffset, section.FileSize)
}

func (DotNet) Detect(a *core.Artifact) *core.LanguageReport {
	loaded, err := loadArtifactMetadata(a)
	if err != nil {
		return nil
	}
	meta, header := loaded.Image, loaded.CLIHeader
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
	for _, diagnostic := range loaded.Diagnostics {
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
	meta := loaded.Image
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
		size := uint64(0)
		if existing, ok := a.Image.SymbolAt(address); ok && existing.Address == address && existing.Size != 0 {
			size = existing.Size
		} else {
			size = methodBodySize(a, address)
		}
		result = append(result, symbol.Symbol{
			Name:     meta.MethodSymbolName(method),
			Address:  address,
			Size:     size,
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
	var probe [12]byte
	if err := readReaderAt(a.Reader, section.FileOffset+delta, probe[:length]); err != nil {
		return 0
	}
	header, err := dotnetmeta.ParseBodyHeader(probe[:length])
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
