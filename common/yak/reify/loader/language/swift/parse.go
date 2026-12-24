package swift

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

const (
	maxSwiftListEntries   = 500000
	maxSwiftTypes         = 200000
	maxSwiftProtocols     = 50000
	maxSwiftConformances  = 200000
	maxSwiftFieldsPerType = 4096
	maxSwiftStringBytes   = 4096
	maxSwiftContextDepth  = 16
	maxSwiftWarnings      = 64
)

type metadataParser struct {
	a      *core.Artifact
	img    *core.Image
	word   uint64
	order  core.ByteOrder
	report *core.SwiftReport

	sections        map[string][]*core.Section
	lastFileSection *core.Section

	stringCache map[uint64]string
	warnSeen    map[string]bool
	warnOrder   []string
	overflow    bool

	contextCache      map[uint64]contextInfo
	protocolByAddr    map[uint64]string
	typeByAddr        map[uint64]int
	seenTypes         map[uint64]bool
	seenProtocols     map[uint64]bool
	seenConformance   map[string]bool
	conformanceBudget int
	typeProtocols     map[int]map[string]bool
}

type contextInfo struct {
	name      string
	qualified string
	module    string
	kind      uint8
}

func newMetadataParser(a *core.Artifact) *metadataParser {
	word := uint64(a.Target.Bits / 8)
	if word != 4 && word != 8 {
		word = 8
	}
	parser := &metadataParser{
		a:               a,
		img:             a.Image,
		word:            word,
		order:           a.Target.ByteOrder,
		sections:        make(map[string][]*core.Section),
		stringCache:     make(map[uint64]string),
		warnSeen:        make(map[string]bool),
		contextCache:    make(map[uint64]contextInfo),
		protocolByAddr:  make(map[uint64]string),
		typeByAddr:      make(map[uint64]int),
		seenTypes:       make(map[uint64]bool),
		seenProtocols:   make(map[uint64]bool),
		seenConformance: make(map[string]bool),
		typeProtocols:   make(map[int]map[string]bool),
	}
	for index := range a.Image.Sections {
		section := &a.Image.Sections[index]
		parser.sections[sectionBaseName(section.Name)] = append(parser.sections[sectionBaseName(section.Name)], section)
	}
	return parser
}

func sectionBaseName(name string) string {
	if index := strings.LastIndexByte(name, ','); index >= 0 {
		return name[index+1:]
	}
	return name
}

func (p *metadataParser) parse() *core.SwiftReport {
	p.report = &core.SwiftReport{}
	p.parseTypes()
	p.parseProtocols()
	p.parseConformances()
	p.finish()
	return p.report
}

func (p *metadataParser) finish() {
	for index := range p.report.Types {
		if protocols := p.typeProtocols[index]; len(protocols) > 0 {
			names := make([]string, 0, len(protocols))
			for name := range protocols {
				names = append(names, name)
			}
			sort.Strings(names)
			p.report.Types[index].Protocols = names
		}
	}
	sort.SliceStable(p.report.Types, func(i, j int) bool {
		if p.report.Types[i].QualifiedName != p.report.Types[j].QualifiedName {
			return p.report.Types[i].QualifiedName < p.report.Types[j].QualifiedName
		}
		return p.report.Types[i].Address < p.report.Types[j].Address
	})
	sort.SliceStable(p.report.Protocols, func(i, j int) bool {
		if p.report.Protocols[i].QualifiedName != p.report.Protocols[j].QualifiedName {
			return p.report.Protocols[i].QualifiedName < p.report.Protocols[j].QualifiedName
		}
		return p.report.Protocols[i].Address < p.report.Protocols[j].Address
	})
	sort.SliceStable(p.report.Conformances, func(i, j int) bool {
		if p.report.Conformances[i].Type != p.report.Conformances[j].Type {
			return p.report.Conformances[i].Type < p.report.Conformances[j].Type
		}
		if p.report.Conformances[i].Protocol != p.report.Conformances[j].Protocol {
			return p.report.Conformances[i].Protocol < p.report.Conformances[j].Protocol
		}
		return p.report.Conformances[i].Address < p.report.Conformances[j].Address
	})
	moduleSet := make(map[string]bool)
	for _, item := range p.report.Types {
		if item.Module != "" {
			moduleSet[item.Module] = true
		}
	}
	for _, item := range p.report.Protocols {
		if item.Module != "" {
			moduleSet[item.Module] = true
		}
	}
	if len(moduleSet) > 0 {
		modules := make([]string, 0, len(moduleSet))
		for name := range moduleSet {
			modules = append(modules, name)
		}
		sort.Strings(modules)
		p.report.Modules = modules
	}
	if len(p.warnOrder) > 0 {
		p.report.Warnings = append(p.report.Warnings, p.warnOrder...)
	}
}

func (p *metadataParser) warnf(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if p.warnSeen[message] {
		return
	}
	if len(p.warnOrder) >= maxSwiftWarnings {
		if !p.overflow {
			p.overflow = true
			p.report.Warnings = append(p.report.Warnings, "additional Swift metadata warnings omitted")
		}
		return
	}
	p.warnSeen[message] = true
	p.warnOrder = append(p.warnOrder, message)
}

func (p *metadataParser) fileSectionAt(address uint64) *core.Section {
	if section := p.lastFileSection; section != nil &&
		address >= section.VirtualAddress &&
		address-section.VirtualAddress < section.FileSize {
		return section
	}
	section, ok := p.img.SectionAt(address)
	if !ok {
		return nil
	}
	if section.FileSize > 0 && address >= section.VirtualAddress &&
		address-section.VirtualAddress < section.FileSize {
		p.lastFileSection = section
	}
	return section
}

func (p *metadataParser) readBytes(address uint64, dst []byte) bool {
	if p.a == nil || p.a.Reader == nil || len(dst) == 0 {
		return len(dst) == 0
	}
	section := p.fileSectionAt(address)
	if section == nil {
		return false
	}
	delta := address - section.VirtualAddress
	if delta >= section.FileSize || uint64(len(dst)) > section.FileSize-delta {
		return false
	}
	_, err := p.a.Reader.ReadAt(dst, int64(section.FileOffset+delta))
	return err == nil
}

func (p *metadataParser) readUint32(address uint64) (uint32, bool) {
	var raw [4]byte
	if !p.readBytes(address, raw[:]) {
		return 0, false
	}
	value, err := core.ReadImage(raw[:], p.order, 32)
	return uint32(value), err == nil
}

func (p *metadataParser) readInt32(address uint64) (int32, bool) {
	value, ok := p.readUint32(address)
	return int32(value), ok
}

func (p *metadataParser) readUint16(address uint64) (uint16, bool) {
	var raw [2]byte
	if !p.readBytes(address, raw[:]) {
		return 0, false
	}
	value, err := core.ReadImage(raw[:], p.order, 16)
	return uint16(value), err == nil
}

func (p *metadataParser) readWord(address uint64) (uint64, bool) {
	var raw [8]byte
	if !p.readBytes(address, raw[:p.word]) {
		return 0, false
	}
	value, err := core.ReadImage(raw[:p.word], p.order, uint16(p.word*8))
	return value, err == nil
}

func (p *metadataParser) resolveWord(address uint64) (uint64, string, bool) {
	if p.img != nil {
		if reloc, ok := p.img.RelocationAt(address); ok {
			if reloc.Symbol != "" {
				return 0, reloc.Symbol, true
			}
			if reloc.State == core.RelocStateResolved || reloc.HasValue || reloc.Value != 0 {
				return reloc.Value, "", true
			}
		}
		if value, ok := p.img.PointerFixupAt(address); ok {
			return value, "", true
		}
	}
	value, ok := p.readWord(address)
	return value, "", ok
}

func (p *metadataParser) stringAt(address uint64) string {
	if address == 0 {
		return ""
	}
	if cached, ok := p.stringCache[address]; ok {
		return cached
	}
	section := p.fileSectionAt(address)
	if section == nil {
		p.stringCache[address] = ""
		return ""
	}
	delta := address - section.VirtualAddress
	if delta >= section.FileSize {
		p.stringCache[address] = ""
		return ""
	}
	available := section.FileSize - delta
	if available > maxSwiftStringBytes+1 {
		available = maxSwiftStringBytes + 1
	}
	var stack [256]byte
	limit := available
	if limit > uint64(len(stack)) {
		limit = uint64(len(stack))
	}
	raw := stack[:limit]
	if !p.readBytes(address, raw) {
		p.stringCache[address] = ""
		return ""
	}
	end := bytes.IndexByte(raw, 0)
	if end < 0 && available > limit {
		remaining := available - limit
		if remaining > maxSwiftStringBytes+1-limit {
			remaining = maxSwiftStringBytes + 1 - limit
		}
		extra := make([]byte, remaining)
		if !p.readBytes(address+limit, extra) {
			p.stringCache[address] = ""
			return ""
		}
		next := bytes.IndexByte(extra, 0)
		if next < 0 {
			p.stringCache[address] = ""
			return ""
		}
		value := string(raw) + string(extra[:next])
		p.stringCache[address] = value
		return value
	}
	if end < 0 {
		p.stringCache[address] = ""
		return ""
	}
	value := string(raw[:end])
	p.stringCache[address] = value
	return value
}

func printableSwiftString(value string) bool {
	if value == "" || len(value) > maxSwiftStringBytes {
		return false
	}
	hasHigh := false
	for index := 0; index < len(value); index++ {
		ch := value[index]
		if ch < 0x20 || ch == 0x7f {
			return false
		}
		if ch >= 0x80 {
			hasHigh = true
		}
	}
	return !hasHigh || utf8.ValidString(value)
}

func (p *metadataParser) safeStringAt(address uint64) (string, bool) {
	value := p.stringAt(address)
	if !printableSwiftString(value) {
		return "", false
	}
	return value, true
}

func signedAddress(base uint64, delta int64) uint64 {
	if delta == 0 {
		return base
	}
	result := int64(base) + delta
	if result <= 0 {
		return 0
	}
	return uint64(result)
}

func (p *metadataParser) relativeString(fieldAddr uint64) string {
	rel, ok := p.readInt32(fieldAddr)
	if !ok || rel == 0 {
		return ""
	}
	target := signedAddress(fieldAddr, int64(rel))
	if target == 0 {
		return ""
	}
	value, ok := p.safeStringAt(target)
	if !ok {
		return ""
	}
	return value
}

// resolveContextPointer reads a TargetRelativeContextPointer: low bit 0 is a
// direct relative descriptor, low bit 1 is an indirect pointer cell that can be
// a chained rebase (local descriptor) or an imported symbol bind.
func (p *metadataParser) resolveContextPointer(fieldAddr uint64) (uint64, string, bool) {
	raw, ok := p.readInt32(fieldAddr)
	if !ok || raw == 0 {
		return 0, "", false
	}
	if raw&1 == 0 {
		target := signedAddress(fieldAddr, int64(raw))
		if target == 0 {
			return 0, "", false
		}
		return target, "", true
	}
	cell := signedAddress(fieldAddr, int64(raw&^1))
	if cell == 0 {
		return 0, "", false
	}
	return p.resolveWord(cell)
}

func (p *metadataParser) contextInfoAt(address uint64) contextInfo {
	if cached, ok := p.contextCache[address]; ok {
		return cached
	}
	info := p.readContextInfo(address, 0, make(map[uint64]bool))
	p.contextCache[address] = info
	return info
}

func (p *metadataParser) readContextInfo(address uint64, depth int, seen map[uint64]bool) contextInfo {
	if address == 0 || depth > maxSwiftContextDepth || seen[address] {
		return contextInfo{}
	}
	seen[address] = true
	defer delete(seen, address)
	flags, ok := p.readUint32(address)
	if !ok {
		return contextInfo{}
	}
	kind := uint8(flags & 0x1f)
	info := contextInfo{kind: kind}
	if kind == 0 {
		name := p.relativeString(address + 8)
		if name == "" {
			return contextInfo{}
		}
		info.name, info.qualified, info.module = name, name, name
		return info
	}
	if kind != 3 && kind != 1 && (kind < 16 || kind > 18) {
		return contextInfo{}
	}
	name := ""
	if kind == 1 {
		// ExtensionContextDescriptor stores the mangled extended context at +8.
		raw := p.relativeString(address + 8)
		if decoded, ok := DemangleType(raw); ok {
			name = decoded
		} else {
			name = raw
		}
	} else {
		name = p.relativeString(address + 8)
	}
	if name == "" {
		return contextInfo{}
	}
	parentAddr, parentSym, ok := p.resolveContextPointer(address + 4)
	parentParts := []string{}
	module := ""
	if ok {
		if parentSym != "" {
			// Imported parent context: use the demangled symbol path if it
			// names a nominal type or protocol.
			if result, ok := Demangle(parentSym); ok {
				parentParts = []string{result.Display}
			} else if decoded, ok := DemangleType(parentSym); ok {
				parentParts = []string{decoded}
			}
		} else if parentAddr != 0 {
			parent := p.readContextInfo(parentAddr, depth+1, seen)
			if parent.qualified != "" {
				parentParts = strings.Split(parent.qualified, ".")
				module = parent.module
			}
		}
	}
	parts := append(parentParts, name)
	info.name = name
	info.qualified = strings.Join(parts, ".")
	info.module = module
	return info
}

func (p *metadataParser) parseTypes() {
	for _, base := range []string{"__swift5_types", "__swift5_types2"} {
		for _, section := range p.sections[base] {
			if section == nil || section.FileSize < 4 || section.VirtualAddress == 0 {
				continue
			}
			count := section.FileSize / 4
			if count > maxSwiftListEntries {
				p.warnf("section %s has %d type records; truncated", section.Name, count)
				count = maxSwiftListEntries
			}
			for index := uint64(0); index < count; index++ {
				if len(p.report.Types) >= maxSwiftTypes {
					p.warnf("Swift type limit (%d) reached", maxSwiftTypes)
					return
				}
				fieldAddr := section.VirtualAddress + index*4
				rel, ok := p.readInt32(fieldAddr)
				if !ok {
					break
				}
				if rel == 0 {
					continue
				}
				target := signedAddress(fieldAddr, int64(rel))
				if target == 0 || p.seenTypes[target] {
					continue
				}
				flags, ok := p.readUint32(target)
				if !ok {
					p.warnf("swift type record at 0x%x is unreadable", target)
					continue
				}
				kind := uint8(flags & 0x1f)
				kindName := ""
				switch kind {
				case 16:
					kindName = "class"
				case 17:
					kindName = "struct"
				case 18:
					kindName = "enum"
				default:
					continue
				}
				info := p.contextInfoAt(target)
				if info.name == "" {
					continue
				}
				p.seenTypes[target] = true
				item := core.SwiftType{
					Kind:          kindName,
					Name:          info.name,
					QualifiedName: info.qualified,
					Module:        info.module,
					Address:       target,
				}
				if kind == 16 {
					if raw := p.relativeString(target + 20); raw != "" {
						if decoded, ok := DemangleType(raw); ok {
							item.Superclass = decoded
						} else {
							item.Superclass = raw
						}
					}
				}
				if fieldRel, ok := p.readInt32(target + 16); ok && fieldRel != 0 {
					fieldDescriptor := signedAddress(target+16, int64(fieldRel))
					if fieldDescriptor != 0 {
						item.Fields = p.parseFieldDescriptor(fieldDescriptor)
					}
				}
				p.typeByAddr[target] = len(p.report.Types)
				p.report.Types = append(p.report.Types, item)
			}
		}
	}
}

func (p *metadataParser) parseFieldDescriptor(address uint64) []core.SwiftField {
	kind, ok1 := p.readUint16(address + 8)
	recordSize, ok2 := p.readUint16(address + 10)
	count, ok3 := p.readUint32(address + 12)
	if !ok1 || !ok2 || !ok3 || count == 0 {
		return nil
	}
	if recordSize < 12 {
		p.warnf("field descriptor at 0x%x has record size %d", address, recordSize)
		return nil
	}
	if count > maxSwiftFieldsPerType {
		p.warnf("field descriptor at 0x%x has %d fields; truncated", address, count)
		count = maxSwiftFieldsPerType
	}
	_ = kind
	fields := make([]core.SwiftField, 0, minInt(int(count), 8))
	for index := uint32(0); index < count; index++ {
		record := address + 16 + uint64(index)*uint64(recordSize)
		flags, ok := p.readUint32(record)
		if !ok {
			break
		}
		name := p.relativeString(record + 8)
		if name == "" {
			continue
		}
		rawType := p.relativeString(record + 4)
		typ := rawType
		if decoded, ok := DemangleType(rawType); ok {
			typ = decoded
		}
		fields = append(fields, core.SwiftField{Name: name, Type: typ, Flags: flags})
	}
	return fields
}

func (p *metadataParser) parseProtocols() {
	for _, base := range []string{"__swift5_protos"} {
		for _, section := range p.sections[base] {
			if section == nil || section.FileSize < 4 || section.VirtualAddress == 0 {
				continue
			}
			count := section.FileSize / 4
			if count > maxSwiftListEntries {
				p.warnf("section %s has %d protocol records; truncated", section.Name, count)
				count = maxSwiftListEntries
			}
			for index := uint64(0); index < count; index++ {
				if len(p.report.Protocols) >= maxSwiftProtocols {
					p.warnf("Swift protocol limit (%d) reached", maxSwiftProtocols)
					return
				}
				fieldAddr := section.VirtualAddress + index*4
				rel, ok := p.readInt32(fieldAddr)
				if !ok {
					break
				}
				if rel == 0 {
					continue
				}
				target := signedAddress(fieldAddr, int64(rel))
				if target == 0 || p.seenProtocols[target] {
					continue
				}
				flags, ok := p.readUint32(target)
				if !ok || uint8(flags&0x1f) != 3 {
					continue
				}
				info := p.contextInfoAt(target)
				if info.name == "" {
					continue
				}
				p.seenProtocols[target] = true
				item := core.SwiftProtocol{
					Name:          info.name,
					QualifiedName: info.qualified,
					Module:        info.module,
					Address:       target,
				}
				item.NumRequirementsInSignature, _ = p.readUint32(target + 12)
				item.NumRequirements, _ = p.readUint32(target + 16)
				if raw := p.relativeString(target + 20); raw != "" {
					item.AssociatedTypes = strings.Fields(raw)
				}
				p.protocolByAddr[target] = info.qualified
				p.report.Protocols = append(p.report.Protocols, item)
			}
		}
	}
}

func (p *metadataParser) protocolNameAt(address uint64) string {
	if name, ok := p.protocolByAddr[address]; ok && name != "" {
		return name
	}
	info := p.contextInfoAt(address)
	if info.qualified == "" {
		return ""
	}
	p.protocolByAddr[address] = info.qualified
	return info.qualified
}

func (p *metadataParser) typeNameAt(address uint64) string {
	if index, ok := p.typeByAddr[address]; ok && index < len(p.report.Types) {
		if name := p.report.Types[index].QualifiedName; name != "" {
			return name
		}
	}
	info := p.contextInfoAt(address)
	return info.qualified
}

func (p *metadataParser) parseConformances() {
	for _, section := range p.sections["__swift5_proto"] {
		if section == nil || section.FileSize < 4 || section.VirtualAddress == 0 {
			continue
		}
		count := section.FileSize / 4
		if count > maxSwiftListEntries {
			p.warnf("section %s has %d conformance records; truncated", section.Name, count)
			count = maxSwiftListEntries
		}
		for index := uint64(0); index < count; index++ {
			if len(p.report.Conformances) >= maxSwiftConformances {
				p.warnf("Swift conformance limit (%d) reached", maxSwiftConformances)
				return
			}
			fieldAddr := section.VirtualAddress + index*4
			rel, ok := p.readInt32(fieldAddr)
			if !ok {
				break
			}
			if rel == 0 {
				continue
			}
			record := signedAddress(fieldAddr, int64(rel))
			if record == 0 {
				continue
			}
			flags, ok := p.readUint32(record + 12)
			if !ok {
				continue
			}
			protocolAddr, protocolSym, ok := p.resolveContextPointer(record)
			if !ok {
				continue
			}
			protocolName := ""
			if protocolSym != "" {
				if name, ok := ProtocolSymbolName(protocolSym); ok {
					protocolName = name
				} else if result, ok := Demangle(protocolSym); ok {
					protocolName = strings.TrimPrefix(result.Display, "protocol descriptor for ")
				} else {
					protocolName = protocolSym
				}
			} else if protocolAddr != 0 {
				protocolName = p.protocolNameAt(protocolAddr)
			}
			if protocolName == "" {
				continue
			}
			typeKind := (flags >> 3) & 7
			typeRefRel, ok := p.readInt32(record + 4)
			if !ok || typeRefRel == 0 {
				continue
			}
			typeRefTarget := signedAddress(record+4, int64(typeRefRel))
			if typeRefTarget == 0 {
				continue
			}
			typeName := ""
			typeDescAddr := uint64(0)
			switch typeKind {
			case 0:
				typeDescAddr = typeRefTarget
				typeName = p.typeNameAt(typeRefTarget)
			case 1:
				value, sym, ok := p.resolveWord(typeRefTarget)
				if ok {
					if sym != "" {
						if result, ok := Demangle(sym); ok {
							typeName = result.Display
						} else if decoded, ok := DemangleType(sym); ok {
							typeName = decoded
						} else {
							typeName = sym
						}
					} else if value != 0 {
						typeDescAddr = value
						typeName = p.typeNameAt(value)
					}
				}
			case 2:
				if name, ok := p.safeStringAt(typeRefTarget); ok {
					typeName = name
				}
			case 3:
				value, sym, ok := p.resolveWord(typeRefTarget)
				if ok {
					if sym != "" {
						typeName = sym
					} else if value != 0 {
						typeName = fmt.Sprintf("0x%x", value)
					}
				}
			}
			if typeName == "" {
				continue
			}
			key := typeName + "\x00" + protocolName
			if p.seenConformance[key] {
				continue
			}
			p.seenConformance[key] = true
			p.report.Conformances = append(p.report.Conformances, core.SwiftConformance{
				Type:     typeName,
				Protocol: protocolName,
				Address:  record,
			})
			if typeDescAddr != 0 {
				if idx, ok := p.typeByAddr[typeDescAddr]; ok {
					if p.typeProtocols[idx] == nil {
						p.typeProtocols[idx] = make(map[string]bool)
					}
					p.typeProtocols[idx][protocolName] = true
				}
			}
		}
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
