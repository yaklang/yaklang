package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
	"github.com/yaklang/yaklang/common/yak/reify"
)

// nativeEntry recovers the entry-to-main chain through the shared reify entry
// resolver.
func nativeEntry(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	report := schema.New("entry")
	report.Backend = schema.BackendYaklangReify
	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)
	fillPacking(ctx, report, artifact)
	chain, err := reify.ResolveEntryInArtifact(ctx, artifact)
	if err != nil {
		return report, mapBackendError(err)
	}
	entry := schema.EntryInfo{}
	if report.Entry != nil {
		entry = *report.Entry
	}
	if chain.Entry != 0 {
		report.EntryPoint = chain.Entry
		entry.Address = chain.Entry
		if entry.FileOffset == 0 && artifact != nil && artifact.Image != nil {
			if section, ok := artifact.Image.SectionAt(chain.Entry); ok {
				entry.Section = section.Name
				if chain.Entry >= section.VirtualAddress {
					entry.FileOffset = section.FileOffset + (chain.Entry - section.VirtualAddress)
				}
			}
		}
	}
	entryReport := &schema.EntryReport{
		Entry:      entry,
		Confidence: chain.Confidence,
		Note:       strings.Join(chain.Evidence, "; "),
	}
	if chain.StartMainCall != nil {
		entryReport.StartMainCall = &schema.StartMainCall{
			Address:        chain.StartMainCall.Address,
			CallTarget:     chain.StartMainCall.CallTarget,
			CallTargetName: chain.StartMainCall.CallTargetName,
			Instruction:    chain.StartMainCall.Instruction,
		}
	}
	if chain.Main != nil && chain.Main.Address != 0 {
		name := chain.Main.Name
		if name == "" {
			name = fmt.Sprintf("sub_0x%x", chain.Main.Address)
		}
		source := string(chain.Main.Source)
		if source == "" {
			source = "entry"
		}
		confidence := string(chain.Main.Confidence)
		if confidence == "" {
			confidence = chain.Confidence
		}
		if confidence == "" {
			confidence = "heuristic"
		}
		entryReport.Main = &schema.MainCandidate{
			Address: chain.Main.Address, Name: name, Source: source,
			Confidence: confidence, Symbol: chain.Main.Symbol || name == "main",
		}
		if entryReport.Confidence == "" {
			entryReport.Confidence = confidence
		}
	}
	if entryReport.Confidence == "" {
		entryReport.Confidence = reify.EntryConfidenceUnknown
	}
	if entryReport.Note == "" {
		if chain.Entry == 0 {
			entryReport.Note = "entry address is not available"
		} else {
			entryReport.Note = "entry resolved via shared reify entry-chain analysis"
		}
	}
	report.EntryReport = entryReport
	return report, nil
}
