package service

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

// importBaseName drops the version suffix an ELF symbol carries, so
// memcpy@GLIBC_2.14 joins the PLT stub entry memcpy.
func importBaseName(name string) string {
	if at := strings.IndexByte(name, '@'); at > 0 {
		return name[:at]
	}
	return name
}

// dynamicImportTotal counts the unique imported names without materialising
// the joined PLT/GOT records. detect uses it for stats.imports_total.
func dynamicImportTotal(artifact *core.Artifact) int {
	info := reify.DynamicFromArtifact(artifact)
	seen := make(map[string]struct{}, len(info.Symbols))
	for _, item := range info.Symbols {
		if item.Imported && item.Name != "" {
			seen[item.Name] = struct{}{}
		}
	}
	return len(seen)
}

// Imports lists dynamically imported symbols. The PLT stub and GOT slot come
// from loader hints; --with-plt also scans recovered PLT boundaries.
func nativeImports(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("imports")
	report.Backend = schema.BackendYaklangReify
	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)
	info := reify.DynamicFromArtifact(artifact)
	byName := map[string]schema.ImportRecord{}
	order := make([]string, 0, len(info.Symbols))
	for _, item := range info.Symbols {
		if !item.Imported || item.Name == "" {
			continue
		}
		record, seen := byName[item.Name]
		if !seen {
			order = append(order, item.Name)
			record = schema.ImportRecord{Name: item.Name}
		}
		if record.Library == "" {
			record.Library = item.Library
		}
		if item.Address != 0 && record.Address == 0 {
			record.Address = item.Address
		}
		record.Resolved = record.Address != 0
		byName[item.Name] = record
	}
	records := make([]schema.ImportRecord, 0, len(order))
	for _, name := range order {
		records = append(records, byName[name])
	}
	// The loader already resolves PLT stubs and GOT slots; join them here so a
	// plain imports listing carries the call-site address without a second scan.
	pltByName := map[string]uint64{}
	pltAt := map[uint64]string{}
	slotOf := map[uint64]uint64{}
	if artifact.Hints != nil {
		for _, entry := range artifact.Hints.PLTTargets {
			if entry.Address == 0 || entry.Name == "" {
				continue
			}
			name := importBaseName(entry.Name)
			if _, ok := pltByName[name]; !ok {
				pltByName[name] = entry.Address
				pltAt[entry.Address] = name
			}
		}
		slots := make([]uint64, 0, len(artifact.Hints.GOTRelocs))
		for slot := range artifact.Hints.GOTRelocs {
			slots = append(slots, slot)
		}
		sort.Slice(slots, func(i, j int) bool { return slots[i] < slots[j] })
		for _, slot := range slots {
			target := artifact.Hints.GOTRelocs[slot]
			if _, ok := pltAt[target]; ok {
				if _, seen := slotOf[target]; !seen {
					slotOf[target] = slot
				}
			}
		}
	}
	if o.ImportsWithPLT {
		if boundaries, _, discoverErr := discoverBoundaries(ctx, artifact); discoverErr == nil {
			for _, boundary := range boundaries {
				if boundary.Source != core.BoundaryPLT || boundary.Name == "" {
					continue
				}
				name := importBaseName(strings.TrimSuffix(boundary.Name, "@plt"))
				if _, ok := pltByName[name]; !ok {
					pltByName[name] = boundary.Address
				}
			}
		}
	}
	for index := range records {
		name := importBaseName(records[index].Name)
		if address := pltByName[name]; address != 0 {
			records[index].PLT = address
			records[index].PLTName = name + "@plt"
			records[index].GOT = slotOf[address]
		}
		if records[index].GOT == 0 && records[index].Address != 0 {
			if section, ok := artifact.Image.SectionAt(records[index].Address); ok && strings.Contains(strings.ToLower(section.Name), "got") {
				records[index].GOT = records[index].Address
			}
		}
	}
	// The dynsym carries a version suffix and the symtab does not, so one import
	// can appear twice. Share the resolved PLT and GOT between the twins.
	best := map[string]schema.ImportRecord{}
	for _, record := range records {
		name := importBaseName(record.Name)
		current := best[name]
		if current.PLT == 0 {
			current.PLT, current.PLTName = record.PLT, record.PLTName
		}
		if current.GOT == 0 {
			current.GOT = record.GOT
		}
		best[name] = current
	}
	for index := range records {
		donor := best[importBaseName(records[index].Name)]
		if records[index].PLT == 0 {
			records[index].PLT, records[index].PLTName = donor.PLT, donor.PLTName
		}
		if records[index].GOT == 0 {
			records[index].GOT = donor.GOT
		}
		records[index].Resolved = records[index].Address != 0 || records[index].PLT != 0 || records[index].GOT != 0
	}
	if o.ImportsWithPLT {
		sort.SliceStable(records, func(i, j int) bool {
			return records[i].PLT != 0 && records[j].PLT == 0
		})
	}
	total := len(records)
	offset := o.ListOffset
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	page := records[offset:]
	if o.ListLimit > 0 && len(page) > o.ListLimit {
		page = page[:o.ListLimit]
	}
	report.Imports = page
	report.Stats.ImportsTotal = total
	report.Stats.Total = total
	report.Stats.Returned = len(page)
	report.Stats.Limit = o.ListLimit
	if len(page) < total {
		report.MarkTruncated("imports")
	}
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	return report, nil
}
