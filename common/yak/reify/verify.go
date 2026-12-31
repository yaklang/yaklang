package reify

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
)

// VerifyCheck is one independent consistency check.
type VerifyCheck struct {
	Name     string `json:"name"`
	OK       bool   `json:"ok"`
	Status   string `json:"status"`
	Required bool   `json:"required"`
	Detail   string `json:"detail,omitempty"`
}

// Verification samples one address through independent paths and compares the
// answers. A mismatch is a real contract failure, not a warning.
type Verification struct {
	Address uint64        `json:"address"`
	OK      bool          `json:"ok"`
	Status  string        `json:"status"`
	Checks  []VerifyCheck `json:"checks"`
}

// VerifyAddress checks one address through independent artifact paths.
func VerifyAddress(ctx context.Context, artifact *core.Artifact, address uint64) (*Verification, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
		return nil, fmt.Errorf("verify: artifact has no image or reader")
	}
	result := &Verification{Address: address}
	failedRequired := false
	degraded := false
	check := func(name string, required bool, status, detail string) {
		result.Checks = append(result.Checks, VerifyCheck{
			Name: name, OK: status == "ok", Status: status, Required: required, Detail: detail,
		})
		switch status {
		case "ok":
		case "skipped":
			degraded = true
		default:
			if required {
				failedRequired = true
			} else {
				degraded = true
			}
		}
	}
	checkStatus := func(ok bool) string {
		if ok {
			return "ok"
		}
		return "failed"
	}
	section, mapped := artifact.Image.SectionAt(address)
	sectionText := ""
	if mapped {
		sectionText = section.Name
	}
	check("address_mapped", true, checkStatus(mapped), "section="+sectionText)

	virtual := ExtractFromArtifact(artifact, ExtractRequest{
		Address: address, Kind: ExtractKindBytes, Size: 8,
	})
	fileOffset := ExtractFromArtifact(artifact, ExtractRequest{
		Address: virtual.FileOffset, FileOffset: true, Kind: ExtractKindBytes, Size: 8,
	})
	check("virtual_file_bytes_equal", true, checkStatus(bytes.Equal(virtual.RawBytes, fileOffset.RawBytes)),
		fmt.Sprintf("virtual=%x file=%x", virtual.RawBytes, fileOffset.RawBytes))

	boundaries, _, discoverErr := asm2lowir.DiscoverContext(ctx, artifact, asm2lowir.WithAll())
	owner := ""
	lookupAddr := address
	if discoverErr == nil {
		findOwner := func(addr uint64) string {
			for _, boundary := range boundaries {
				if boundary.Address <= addr && addr < boundary.Address+boundary.Size {
					if boundary.Name != "" {
						return boundary.Name
					}
					return fmt.Sprintf("sub_0x%x", boundary.Address)
				}
			}
			return ""
		}
		owner = findOwner(address)
		if owner == "" && artifact.Target.Architecture == "ppc64" && sectionText == ".opd" {
			var descTarget uint64
			if artifact.Hints != nil && len(artifact.Hints.OpdDescriptors) > 0 {
				descTarget = artifact.Hints.OpdDescriptors[address]
			}
			if descTarget == 0 && artifact.Image != nil {
				for _, r := range artifact.Image.Relocations {
					if r.Address == address && r.Value != 0 {
						descTarget = r.Value
						break
					}
				}
			}
			if descTarget == 0 && len(virtual.RawBytes) == 8 {
				if artifact.Target.ByteOrder == "little" {
					descTarget = binary.LittleEndian.Uint64(virtual.RawBytes)
				} else {
					descTarget = binary.BigEndian.Uint64(virtual.RawBytes)
				}
			}
			if descTarget != 0 {
				if found := findOwner(descTarget); found != "" {
					owner = found
					lookupAddr = descTarget
				}
			}
		}
	}
	check("function_boundary", true, checkStatus(owner != ""), "function="+owner)

	lineFound := false
	lineDetail := ""
	if debugPath := discoverDebugFile(artifact); debugPath != "" {
		if file, line, function, ok := externalLine(debugPath, address); ok {
			lineFound = true
			lineDetail = fmt.Sprintf("file=%s line=%d function=%s", file, line, function)
		}
	}
	if !lineFound {
		line := Addr2LineFromArtifact(artifact, address)
		if !line.Found && lookupAddr != address {
			line = Addr2LineFromArtifact(artifact, lookupAddr)
		}
		lineFound = line.Found
		lineDetail = fmt.Sprintf("file=%s line=%d", line.File, line.Line)
	}
	if !lineFound {
		if artifact.DWARF == nil {
			check("line_table", false, "skipped", "no DWARF line info on this input or its debug file")
		} else {
			check("line_table", false, "failed", fmt.Sprintf("no line entry for 0x%x", address))
		}
	} else {
		check("line_table", false, "ok", lineDetail)
	}

	result.OK = !failedRequired
	switch {
	case !result.OK:
		result.Status = "failed"
	case degraded:
		result.Status = "degraded"
	default:
		result.Status = "ok"
	}
	return result, nil
}
