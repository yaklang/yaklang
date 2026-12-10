package reify

import (
	"context"
	"math"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

const (
	// packedEntropyThreshold separates code from packed or encrypted bytes.
	// Ordinary .text sits near 6.0-6.5 bits per byte; a compressed stream sits
	// above 7.8.
	packedEntropyThreshold = 7.2
	// packedSampleBytes bounds the entropy read per section.
	packedSampleBytes = 1 << 20
	// packedHeaderBytes bounds the decode probe. A packed header decodes into
	// very few instructions, so 4 KiB is enough to tell.
	packedHeaderBytes = 4096
	// packedMinSectionBytes keeps a small high-entropy stub from flagging the
	// whole image.
	packedMinSectionBytes = 64 << 10
	// packedCoverageFloor is the decoded-byte ratio below which a section is
	// treated as data rather than code.
	packedCoverageFloor = 0.5
)

// SectionPacking is one executable section that looks packed or encrypted.
type SectionPacking struct {
	Name           string  `json:"name"`
	Entropy        float64 `json:"entropy"`
	DecodeCoverage float64 `json:"decode_coverage"`
	Sampled        uint64  `json:"sampled"`
}

// SectionEntropy returns the Shannon entropy of up to limit section bytes.
// A section with no file-backed bytes has entropy zero.
func SectionEntropy(artifact *core.Artifact, section core.Section, limit uint64) float64 {
	if artifact == nil || artifact.Reader == nil || section.FileSize == 0 {
		return 0
	}
	size := section.FileSize
	if limit > 0 && size > limit {
		size = limit
	}
	data, err := artifact.Reader.Bytes(section.FileOffset, size)
	if err != nil || len(data) == 0 {
		return 0
	}
	return shannonEntropy(data)
}

// shannonEntropy is the per-byte entropy in bits, 0 to 8.
func shannonEntropy(data []byte) float64 {
	if len(data) == 0 {
		return 0
	}
	var counts [256]uint64
	for _, value := range data {
		counts[value]++
	}
	total := float64(len(data))
	entropy := 0.0
	for _, count := range counts {
		if count == 0 {
			continue
		}
		probability := float64(count) / total
		entropy -= probability * math.Log2(probability)
	}
	return entropy
}

// PackedSections reports executable sections whose bytes are both high-entropy
// and mostly undecodable. Entropy alone would also flag a compressed blob a
// linker placed in an executable section; the decode probe keeps it out.
func PackedSections(ctx context.Context, artifact *core.Artifact) []SectionPacking {
	if artifact == nil || artifact.Image == nil {
		return nil
	}
	result := make([]SectionPacking, 0)
	// SectionInfos reports the loader's executable flag; it walks the image in
	// order, so the same index names the raw section for the entropy read.
	infos := artifact.SectionInfos()
	for index := range infos {
		info := infos[index]
		if !info.Executable || info.FileSize < packedMinSectionBytes || index >= len(artifact.Image.Sections) {
			continue
		}
		section := artifact.Image.Sections[index]
		entropy := SectionEntropy(artifact, section, packedSampleBytes)
		if entropy < packedEntropyThreshold {
			continue
		}
		coverage, sampled := headerDecodeCoverage(ctx, artifact, section)
		if coverage >= packedCoverageFloor {
			continue
		}
		result = append(result, SectionPacking{Name: section.Name, Entropy: entropy, DecodeCoverage: coverage, Sampled: sampled})
	}
	return result
}

// headerDecodeCoverage decodes the first packedHeaderBytes of a section and
// returns the decoded-byte ratio. A parser without a disassembler reports full
// coverage, so entropy alone decides then.
func headerDecodeCoverage(ctx context.Context, artifact *core.Artifact, section core.Section) (float64, uint64) {
	disassembler, ok := artifact.Parser.(core.Disassembler)
	if !ok {
		return 1, 0
	}
	size := section.FileSize
	if size > packedHeaderBytes {
		size = packedHeaderBytes
	}
	if size == 0 {
		return 1, 0
	}
	reader, err := artifact.RegionReader(core.Region{
		Address: section.VirtualAddress, Offset: section.FileOffset, Size: size,
	})
	if err != nil {
		return 1, 0
	}
	decoded, err := disassembler.Disassemble(ctx, core.ParseRequest{
		Target: artifact.Target, Address: section.VirtualAddress, Reader: reader,
	})
	if err != nil || decoded == nil || decoded.Instructions == 0 {
		return 0, size
	}
	var decodedBytes uint64
	for _, line := range decoded.Lines {
		decodedBytes += uint64(line.Size)
	}
	if decodedBytes == 0 {
		// The parser counted instructions but kept no byte sizes. Do not
		// accuse a readable section on missing detail.
		return 1, size
	}
	return float64(decodedBytes) / float64(size), size
}
