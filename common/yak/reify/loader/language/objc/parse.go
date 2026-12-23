package objc

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

const (
	maxObjCListCount   = 1 << 20
	maxObjCMethodCount = 1 << 20
	maxObjCStringBytes = 1 << 10
	maxObjCWarnings    = 64
	maxObjCStubBytes   = 16 << 20
)

type metadataParser struct {
	a      *core.Artifact
	img    *core.Image
	word   uint64
	bits   uint16
	order  core.ByteOrder
	report *core.ObjectiveCReport

	sections map[string][]*core.Section

	warningSeen    map[string]bool
	warningOrder   []string
	overflowWarned bool

	lastFileSection   *core.Section
	stringCache       map[uint64]string
	classNameCache    map[uint64]string
	protocolNameCache map[uint64]string
	methodCache       map[uint64][]core.ObjectiveCMethod
	propertyCache     map[uint64][]core.ObjectiveCProperty
	ivarCache         map[uint64][]core.ObjectiveCIvar
	protocolCache     map[uint64]*core.ObjectiveCProtocol
	seenClasses       map[uint64]bool
	seenProtocols     map[uint64]bool
	selectorMap       map[string]core.ObjectiveCSelector
	classRefSet       map[string]bool
	methodBudget      int
}

func newMetadataParser(a *core.Artifact) *metadataParser {
	word := uint64(a.Target.Bits / 8)
	if word != 4 && word != 8 {
		word = 8
	}
	parser := &metadataParser{
		a:                 a,
		img:               a.Image,
		word:              word,
		bits:              uint16(word * 8),
		order:             a.Target.ByteOrder,
		sections:          make(map[string][]*core.Section),
		warningSeen:       make(map[string]bool),
		stringCache:       make(map[uint64]string),
		classNameCache:    make(map[uint64]string),
		protocolNameCache: make(map[uint64]string),
		methodCache:       make(map[uint64][]core.ObjectiveCMethod),
		propertyCache:     make(map[uint64][]core.ObjectiveCProperty),
		ivarCache:         make(map[uint64][]core.ObjectiveCIvar),
		protocolCache:     make(map[uint64]*core.ObjectiveCProtocol),
		seenClasses:       make(map[uint64]bool),
		seenProtocols:     make(map[uint64]bool),
		selectorMap:       make(map[string]core.ObjectiveCSelector),
		classRefSet:       make(map[string]bool),
	}
	for index := range a.Image.Sections {
		section := &a.Image.Sections[index]
		base := sectionBaseName(section.Name)
		parser.sections[base] = append(parser.sections[base], section)
	}
	return parser
}

func (p *metadataParser) parse() *core.ObjectiveCReport {
	p.report = &core.ObjectiveCReport{}
	p.parseImageInfo()
	p.parseClassLists()
	p.parseCategoryLists()
	p.parseProtocolLists()
	p.parseClassRefs()
	p.parseSelectorRefs()
	p.parseMsgSendStubs()
	p.finish()
	return p.report
}

func (p *metadataParser) finish() {
	sort.SliceStable(p.report.Classes, func(i, j int) bool {
		if p.report.Classes[i].Name != p.report.Classes[j].Name {
			return p.report.Classes[i].Name < p.report.Classes[j].Name
		}
		return p.report.Classes[i].Address < p.report.Classes[j].Address
	})
	sort.SliceStable(p.report.Categories, func(i, j int) bool {
		if p.report.Categories[i].Class != p.report.Categories[j].Class {
			return p.report.Categories[i].Class < p.report.Categories[j].Class
		}
		if p.report.Categories[i].Name != p.report.Categories[j].Name {
			return p.report.Categories[i].Name < p.report.Categories[j].Name
		}
		return p.report.Categories[i].Address < p.report.Categories[j].Address
	})
	sort.SliceStable(p.report.Protocols, func(i, j int) bool {
		if p.report.Protocols[i].Name != p.report.Protocols[j].Name {
			return p.report.Protocols[i].Name < p.report.Protocols[j].Name
		}
		return p.report.Protocols[i].Address < p.report.Protocols[j].Address
	})
	selectors := make([]core.ObjectiveCSelector, 0, len(p.selectorMap))
	for _, selector := range p.selectorMap {
		selectors = append(selectors, selector)
	}
	sort.Slice(selectors, func(i, j int) bool { return selectors[i].Name < selectors[j].Name })
	p.report.Selectors = selectors
	sort.SliceStable(p.report.MsgSendStubs, func(i, j int) bool {
		return p.report.MsgSendStubs[i].Address < p.report.MsgSendStubs[j].Address
	})
	if len(p.classRefSet) > 0 {
		refs := make([]string, 0, len(p.classRefSet))
		for name := range p.classRefSet {
			refs = append(refs, name)
		}
		sort.Strings(refs)
		p.report.ClassRefs = refs
	}
	if len(p.warningOrder) > 0 {
		p.report.Warnings = append(p.report.Warnings, p.warningOrder...)
	}
}

func (p *metadataParser) warnf(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if p.warningSeen[message] {
		return
	}
	if len(p.warningOrder) >= maxObjCWarnings {
		if !p.overflowWarned {
			p.overflowWarned = true
			p.report.Warnings = append(p.report.Warnings, "additional Objective-C metadata warnings omitted")
		}
		return
	}
	p.warningSeen[message] = true
	p.warningOrder = append(p.warningOrder, message)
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

func (p *metadataParser) readWordRaw(address uint64) (uint64, bool) {
	var raw [8]byte
	if !p.readBytes(address, raw[:p.word]) {
		return 0, false
	}
	value, err := core.ReadImage(raw[:p.word], p.order, p.bits)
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
	value, ok := p.readWordRaw(address)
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
	if available > maxObjCStringBytes+1 {
		available = maxObjCStringBytes + 1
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
		if remaining > maxObjCStringBytes+1-limit {
			remaining = maxObjCStringBytes + 1 - limit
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

func printableObjCString(value string) bool {
	if value == "" || len(value) > maxObjCStringBytes {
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
	if !printableObjCString(value) {
		return "", false
	}
	return value, true
}

func (p *metadataParser) readPointerString(fieldAddr uint64) string {
	value, symbol, ok := p.resolveWord(fieldAddr)
	if !ok || symbol != "" || value == 0 {
		return ""
	}
	if text, ok := p.safeStringAt(value); ok {
		return text
	}
	return ""
}

func (p *metadataParser) pointerAddress(fieldAddr uint64) uint64 {
	value, symbol, ok := p.resolveWord(fieldAddr)
	if !ok || symbol != "" {
		return 0
	}
	return value
}

func (p *metadataParser) derefString(slotAddr uint64) (string, uint64) {
	value, symbol, ok := p.resolveWord(slotAddr)
	if !ok || symbol != "" || value == 0 {
		return "", 0
	}
	text, ok := p.safeStringAt(value)
	if !ok {
		return "", 0
	}
	return text, value
}

func isSelrefSection(name string) bool {
	return sectionBaseName(name) == "__objc_selrefs"
}

func (p *metadataParser) sectionIs(address uint64, base string) bool {
	section := p.fileSectionAt(address)
	return section != nil && sectionBaseName(section.Name) == base
}

func (p *metadataParser) selectorTarget(target uint64) (string, uint64, uint64) {
	if target == 0 {
		return "", 0, 0
	}
	if p.sectionIs(target, "__objc_selrefs") {
		if text, value := p.derefString(target); text != "" {
			return text, value, target
		}
	}
	if text, ok := p.safeStringAt(target); ok {
		return text, target, 0
	}
	if text, value := p.derefString(target); text != "" {
		return text, value, target
	}
	return "", 0, 0
}

func (p *metadataParser) stringTarget(target uint64) string {
	if target == 0 {
		return ""
	}
	if text, ok := p.safeStringAt(target); ok {
		return text
	}
	if text, _ := p.derefString(target); text != "" {
		return text
	}
	return ""
}

func (p *metadataParser) pointerString(fieldAddr uint64) string {
	value, symbol, ok := p.resolveWord(fieldAddr)
	if !ok || symbol != "" || value == 0 {
		return ""
	}
	if text, ok := p.safeStringAt(value); ok {
		return text
	}
	if text, _ := p.derefString(value); text != "" {
		return text
	}
	return ""
}

func signedAddress(base uint64, delta int64) uint64 {
	if delta == 0 {
		return base
	}
	result := int64(base) + delta
	if result < 0 {
		return 0
	}
	return uint64(result)
}

func (p *metadataParser) relativeSelector(fieldAddr uint64) (string, uint64, uint64) {
	offset, ok := p.readUint32(fieldAddr)
	if !ok || offset == 0 {
		return "", 0, 0
	}
	target := signedAddress(fieldAddr, int64(int32(offset)))
	return p.selectorTarget(target)
}

func (p *metadataParser) relativeString(fieldAddr uint64) string {
	offset, ok := p.readUint32(fieldAddr)
	if !ok || offset == 0 {
		return ""
	}
	return p.stringTarget(signedAddress(fieldAddr, int64(int32(offset))))
}

func (p *metadataParser) relativeAddress(fieldAddr uint64) uint64 {
	offset, ok := p.readUint32(fieldAddr)
	if !ok || offset == 0 {
		return 0
	}
	target := signedAddress(fieldAddr, int64(int32(offset)))
	if target == fieldAddr {
		return 0
	}
	return target
}

func (p *metadataParser) addSelector(name string, address, refAddress uint64) {
	if name == "" {
		return
	}
	current, exists := p.selectorMap[name]
	if !exists {
		current.Name = name
	}
	if current.Address == 0 && address != 0 {
		current.Address = address
	}
	if current.RefAddress == 0 && refAddress != 0 {
		current.RefAddress = refAddress
	}
	p.selectorMap[name] = current
}

func (p *metadataParser) sectionPointers(base string, visit func(value uint64, symbol string, slot uint64)) {
	for _, section := range p.sections[base] {
		if section == nil || section.FileSize < p.word || section.VirtualAddress == 0 {
			continue
		}
		count := section.FileSize / p.word
		if count > maxObjCListCount {
			p.warnf("section %s has %d pointer entries; truncated to %d", section.Name, count, maxObjCListCount)
			count = maxObjCListCount
		}
		for index := uint64(0); index < count; index++ {
			slot := section.VirtualAddress + index*p.word
			value, symbol, ok := p.resolveWord(slot)
			if !ok {
				break
			}
			visit(value, symbol, slot)
		}
	}
}

func (p *metadataParser) parseImageInfo() {
	for _, section := range p.sections["__objc_imageinfo"] {
		if section == nil || section.FileSize < 8 {
			continue
		}
		version, ok1 := p.readUint32(section.VirtualAddress)
		flags, ok2 := p.readUint32(section.VirtualAddress + 4)
		if ok1 && ok2 {
			p.report.ImageInfo = &core.ObjectiveCImageInfo{Version: version, Flags: flags}
			return
		}
	}
}

func (p *metadataParser) parseClassLists() {
	for _, base := range []string{"__objc_classlist", "__objc_nlclslist"} {
		p.sectionPointers(base, func(value uint64, symbol string, _ uint64) {
			if symbol != "" || value == 0 {
				return
			}
			if p.seenClasses[value] {
				return
			}
			p.seenClasses[value] = true
			class := p.parseClassAt(value)
			if class == nil || class.Name == "" {
				return
			}
			p.report.Classes = append(p.report.Classes, *class)
		})
	}
}

type classInfo struct {
	name       string
	superName  string
	superAddr  uint64
	isa        uint64
	isaSymbol  string
	flags      uint32
	instStart  uint32
	instSize   uint32
	methods    []core.ObjectiveCMethod
	protocols  []string
	ivars      []core.ObjectiveCIvar
	properties []core.ObjectiveCProperty
}

func (p *metadataParser) classPointerAt(fieldAddr uint64) (string, uint64) {
	value, symbol, ok := p.resolveWord(fieldAddr)
	if !ok {
		return "", 0
	}
	if symbol != "" {
		return normalizeObjCClassSymbol(symbol), 0
	}
	if value == 0 {
		return "", 0
	}
	return p.classNameAt(value), value
}

func (p *metadataParser) classNameAt(address uint64) string {
	if address == 0 {
		return ""
	}
	if cached, ok := p.classNameCache[address]; ok {
		return cached
	}
	p.classNameCache[address] = ""
	data, symbol, ok := p.resolveWord(address + 4*p.word)
	if !ok || symbol != "" || data == 0 {
		return ""
	}
	ro := p.classROAddress(data)
	if ro == 0 {
		return ""
	}
	name := p.readPointerString(ro + p.roOffset(1))
	p.classNameCache[address] = name
	return name
}

func (p *metadataParser) classROAddress(data uint64) uint64 {
	if p.word == 8 {
		return data &^ uint64(7)
	}
	return data &^ uint64(3)
}

func (p *metadataParser) roOffset(index int) uint64 {
	header := 2
	if p.word == 4 {
		header = 3
	}
	return uint64(header+index) * p.word
}

func (p *metadataParser) readClassStruct(address uint64) *classInfo {
	info := &classInfo{}
	isa, isaSymbol, _ := p.resolveWord(address)
	info.isa, info.isaSymbol = isa, isaSymbol
	super, superSymbol, _ := p.resolveWord(address + p.word)
	if superSymbol != "" {
		info.superName = normalizeObjCClassSymbol(superSymbol)
	} else if super != 0 {
		info.superAddr = super
		info.superName = p.classNameAt(super)
	}
	data, dataSymbol, ok := p.resolveWord(address + 4*p.word)
	if !ok || dataSymbol != "" || data == 0 {
		return info
	}
	ro := p.classROAddress(data)
	if ro == 0 {
		return info
	}
	info.flags, _ = p.readUint32(ro)
	info.instStart, _ = p.readUint32(ro + 4)
	info.instSize, _ = p.readUint32(ro + 8)
	info.name = p.readPointerString(ro + p.roOffset(1))
	if info.name != "" {
		p.classNameCache[address] = info.name
	}
	info.methods = p.methodListPointer(ro + p.roOffset(2))
	info.protocols = p.protocolListPointer(ro + p.roOffset(3))
	info.ivars = p.ivarListPointer(ro + p.roOffset(4))
	info.properties = p.propertyListPointer(ro + p.roOffset(6))
	return info
}

func (p *metadataParser) parseClassAt(address uint64) *core.ObjectiveCClass {
	info := p.readClassStruct(address)
	if info == nil || info.name == "" {
		return nil
	}
	class := &core.ObjectiveCClass{
		Name:              info.name,
		Address:           address,
		Superclass:        info.superName,
		SuperclassAddress: info.superAddr,
		Flags:             info.flags,
		InstanceStart:     info.instStart,
		InstanceSize:      info.instSize,
		Methods:           info.methods,
		Properties:        info.properties,
		Ivars:             info.ivars,
		Protocols:         info.protocols,
	}
	if info.isa != 0 {
		meta := p.readClassStruct(info.isa)
		if meta != nil {
			metaName := meta.name
			if metaName == "" {
				metaName = info.name
			}
			class.Metaclass = &core.ObjectiveCMetaclass{
				Name:          metaName,
				Address:       info.isa,
				Superclass:    meta.superName,
				Flags:         meta.flags,
				InstanceStart: meta.instStart,
				InstanceSize:  meta.instSize,
			}
			class.ClassMethods = meta.methods
			class.ClassProperties = meta.properties
		}
	} else if info.isaSymbol != "" {
		metaName := normalizeObjCClassSymbol(info.isaSymbol)
		if metaName != "" {
			class.Metaclass = &core.ObjectiveCMetaclass{Name: metaName}
		}
	}
	return class
}

func (p *metadataParser) parseCategoryLists() {
	for _, base := range []string{"__objc_catlist", "__objc_catlist2"} {
		p.sectionPointers(base, func(value uint64, symbol string, _ uint64) {
			if symbol != "" || value == 0 {
				return
			}
			category := p.parseCategoryAt(value)
			if category == nil {
				return
			}
			if category.Name == "" && category.Class == "" {
				return
			}
			p.report.Categories = append(p.report.Categories, *category)
		})
	}
}

func (p *metadataParser) parseCategoryAt(address uint64) *core.ObjectiveCCategory {
	name := p.readPointerString(address)
	className, classAddr := p.classPointerAt(address + p.word)
	category := &core.ObjectiveCCategory{
		Name:            name,
		Class:           className,
		Address:         address,
		ClassAddress:    classAddr,
		Methods:         p.methodListPointer(address + 2*p.word),
		ClassMethods:    p.methodListPointer(address + 3*p.word),
		Protocols:       p.protocolListPointer(address + 4*p.word),
		Properties:      p.propertyListPointer(address + 5*p.word),
		ClassProperties: p.propertyListPointer(address + 6*p.word),
	}
	return category
}

func (p *metadataParser) parseProtocolLists() {
	for _, base := range []string{"__objc_protolist"} {
		p.sectionPointers(base, func(value uint64, symbol string, _ uint64) {
			if value != 0 {
				if p.seenProtocols[value] {
					return
				}
				p.seenProtocols[value] = true
				protocol := p.parseProtocolAt(value)
				if protocol == nil || protocol.Name == "" {
					return
				}
				p.report.Protocols = append(p.report.Protocols, *protocol)
				return
			}
			if symbol != "" {
				name := normalizeProtocolSymbol(symbol)
				if name == "" {
					return
				}
				for index := range p.report.Protocols {
					if p.report.Protocols[index].Name == name {
						return
					}
				}
				p.report.Protocols = append(p.report.Protocols, core.ObjectiveCProtocol{Name: name})
			}
		})
	}
}

func (p *metadataParser) protocolListPointer(fieldAddr uint64) []string {
	address, symbol, ok := p.resolveWord(fieldAddr)
	if !ok || symbol != "" || address == 0 {
		return nil
	}
	return p.readProtocolListNames(address)
}

func (p *metadataParser) readProtocolListNames(address uint64) []string {
	if address == 0 {
		return nil
	}
	count, ok := p.readWordRaw(address)
	if !ok || count == 0 {
		return nil
	}
	if count > maxObjCListCount {
		p.warnf("protocol list at 0x%x has %d entries; truncated", address, count)
		count = maxObjCListCount
	}
	result := make([]string, 0, minInt(int(count), 8))
	seen := make(map[string]bool, cap(result))
	for index := uint64(0); index < count; index++ {
		slot := address + p.word + index*p.word
		value, symbol, ok := p.resolveWord(slot)
		if !ok {
			break
		}
		name := ""
		if symbol != "" {
			name = normalizeProtocolSymbol(symbol)
		} else if value != 0 {
			name = p.protocolNameAt(value)
		}
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		result = append(result, name)
	}
	return result
}

func (p *metadataParser) protocolNameAt(address uint64) string {
	if address == 0 {
		return ""
	}
	if cached, ok := p.protocolNameCache[address]; ok {
		return cached
	}
	value, symbol, ok := p.resolveWord(address + p.word)
	if !ok {
		p.protocolNameCache[address] = ""
		return ""
	}
	name := ""
	if symbol != "" {
		name = normalizeProtocolSymbol(symbol)
	} else if value != 0 {
		name, _ = p.safeStringAt(value)
	}
	p.protocolNameCache[address] = name
	return name
}

func (p *metadataParser) parseProtocolAt(address uint64) *core.ObjectiveCProtocol {
	if cached, ok := p.protocolCache[address]; ok {
		return cached
	}
	p.protocolCache[address] = nil
	protocol := &core.ObjectiveCProtocol{Address: address}
	protocol.Name = p.protocolNameAt(address)
	protocol.Protocols = p.protocolListPointer(address + 2*p.word)
	protocol.InstanceMethods = p.methodListPointer(address + 3*p.word)
	protocol.ClassMethods = p.methodListPointer(address + 4*p.word)
	protocol.OptionalInstanceMethods = p.methodListPointer(address + 5*p.word)
	protocol.OptionalClassMethods = p.methodListPointer(address + 6*p.word)
	protocol.Properties = p.propertyListPointer(address + 7*p.word)
	if size, ok := p.readUint32(address + 8*p.word); ok && size >= uint32(12*p.word) {
		protocol.ClassProperties = p.propertyListPointer(address + 11*p.word)
	}
	p.protocolCache[address] = protocol
	return protocol
}

func (p *metadataParser) parseClassRefs() {
	for _, base := range []string{"__objc_classrefs", "__objc_superrefs"} {
		p.sectionPointers(base, func(value uint64, symbol string, _ uint64) {
			name := ""
			if symbol != "" {
				name = normalizeObjCClassSymbol(symbol)
			} else if value != 0 {
				name = p.classNameAt(value)
			}
			if name != "" {
				p.classRefSet[name] = true
			}
		})
	}
}

func (p *metadataParser) parseSelectorRefs() {
	for _, section := range p.sections["__objc_selrefs"] {
		if section == nil || section.FileSize < p.word || section.VirtualAddress == 0 {
			continue
		}
		count := section.FileSize / p.word
		if count > maxObjCListCount {
			p.warnf("section %s has %d selector entries; truncated", section.Name, count)
			count = maxObjCListCount
		}
		for index := uint64(0); index < count; index++ {
			slot := section.VirtualAddress + index*p.word
			value, symbol, ok := p.resolveWord(slot)
			if !ok {
				break
			}
			if symbol != "" || value == 0 {
				continue
			}
			if name, ok := p.safeStringAt(value); ok {
				p.addSelector(name, value, slot)
			}
		}
	}
}

func (p *metadataParser) parseMsgSendStubs() {
	arch := p.a.Target.Architecture
	for _, section := range p.sections["__objc_stubs"] {
		if section == nil || section.FileSize == 0 || section.VirtualAddress == 0 {
			continue
		}
		if section.FileSize > maxObjCStubBytes {
			p.warnf("section %s is too large (%d bytes)", section.Name, section.FileSize)
			continue
		}
		code, err := p.a.Reader.Bytes(section.FileOffset, section.FileSize)
		if err != nil || len(code) == 0 {
			continue
		}
		switch arch {
		case core.ArchARM64:
			p.parseARM64ObjCStubs(section.VirtualAddress, code)
		case core.ArchAMD64:
			p.parseAMD64ObjCStubs(section.VirtualAddress, code)
		}
	}
}

func (p *metadataParser) addMsgSendStub(stubAddr uint64, selector string, addr, refAddr uint64) {
	if selector == "" || stubAddr == 0 {
		return
	}
	p.report.MsgSendStubs = append(p.report.MsgSendStubs, core.ObjectiveCMsgSendStub{
		Address:  stubAddr,
		Selector: selector,
	})
	p.addSelector(selector, addr, refAddr)
}

func (p *metadataParser) parseARM64ObjCStubs(base uint64, code []byte) {
	for offset := uint64(0); offset+8 <= uint64(len(code)); offset += 4 {
		insn0 := binary.LittleEndian.Uint32(code[offset : offset+4])
		if insn0&0x9f000000 != 0x90000000 {
			continue
		}
		if insn0&0x1f != 1 {
			continue
		}
		imm21 := int64(((uint64(insn0>>5) & 0x7ffff) << 2) | uint64((insn0>>29)&3))
		if imm21&(1<<20) != 0 {
			imm21 -= 1 << 21
		}
		page := ((base + offset) &^ 0xfff) + uint64(imm21<<12)
		insn1 := binary.LittleEndian.Uint32(code[offset+4 : offset+8])
		if insn1&0xffc00000 != 0xf9400000 {
			continue
		}
		if (insn1>>5)&0x1f != 1 || insn1&0x1f != 1 {
			continue
		}
		target := page + uint64((insn1>>10)&0xfff)*8
		selector, addr, refAddr := p.selectorTarget(target)
		if selector == "" {
			continue
		}
		p.addMsgSendStub(base+offset, selector, addr, refAddr)
	}
}

func (p *metadataParser) parseAMD64ObjCStubs(base uint64, code []byte) {
	for offset := uint64(0); offset+7 <= uint64(len(code)); offset++ {
		if code[offset] != 0x48 || code[offset+2] != 0x35 {
			continue
		}
		if code[offset+1] != 0x8b && code[offset+1] != 0x8d {
			continue
		}
		disp := int64(int32(binary.LittleEndian.Uint32(code[offset+3 : offset+7])))
		next := base + offset + 7
		target := uint64(int64(next) + disp)
		var selector string
		var addr, refAddr uint64
		if code[offset+1] == 0x8b {
			selector, addr, refAddr = p.selectorTarget(target)
		} else {
			if text, ok := p.safeStringAt(target); ok {
				selector, addr = text, target
			}
		}
		if selector == "" {
			continue
		}
		p.addMsgSendStub(base+offset, selector, addr, refAddr)
		offset += 6
	}
}

func (p *metadataParser) methodListPointer(fieldAddr uint64) []core.ObjectiveCMethod {
	address, symbol, ok := p.resolveWord(fieldAddr)
	if !ok || symbol != "" || address == 0 {
		return nil
	}
	return p.readMethodList(address)
}

func (p *metadataParser) readMethodList(address uint64) []core.ObjectiveCMethod {
	if address == 0 {
		return nil
	}
	if cached, ok := p.methodCache[address]; ok {
		return cached
	}
	p.methodCache[address] = nil
	header, ok1 := p.readUint32(address)
	count, ok2 := p.readUint32(address + 4)
	if !ok1 || !ok2 || count == 0 {
		return nil
	}
	entsize := uint64(header & 0xffff)
	relative := header&0x80000000 != 0
	minEntry := uint64(3 * p.word)
	if relative {
		minEntry = 12
	}
	if entsize < minEntry || entsize > 1<<16 {
		p.warnf("method list at 0x%x has invalid entry size %d", address, entsize)
		return nil
	}
	if uint64(count) > maxObjCListCount || uint64(count) > uint64(p.a.Reader.Size())/entsize+1 {
		p.warnf("method list at 0x%x has %d entries; ignored", address, count)
		return nil
	}
	result := make([]core.ObjectiveCMethod, 0, minInt(int(count), 256))
	entries := address + 8
	for index := uint64(0); index < uint64(count); index++ {
		if p.methodBudget >= maxObjCMethodCount {
			p.warnf("Objective-C method budget (%d) reached", maxObjCMethodCount)
			break
		}
		entry := entries + index*entsize
		if entry < entries {
			break
		}
		var method core.ObjectiveCMethod
		if relative {
			name, addr, refAddr := p.relativeSelector(entry)
			if name == "" {
				if !p.readUint32OK(entry) {
					break
				}
				continue
			}
			method.Name = name
			method.Types = p.relativeString(entry + 4)
			method.Address = p.relativeAddress(entry + 8)
			p.addSelector(name, addr, refAddr)
		} else {
			name, addr, refAddr := p.selectorTarget(p.pointerAddress(entry))
			if name == "" {
				if !p.readUint32OK(entry) {
					break
				}
				continue
			}
			method.Name = name
			method.Types = p.pointerString(entry + p.word)
			method.Address = p.pointerAddress(entry + 2*p.word)
			p.addSelector(name, addr, refAddr)
		}
		p.methodBudget++
		result = append(result, method)
	}
	p.methodCache[address] = result
	return result
}

func (p *metadataParser) readUint32OK(address uint64) bool {
	_, ok := p.readUint32(address)
	return ok
}

func (p *metadataParser) propertyListPointer(fieldAddr uint64) []core.ObjectiveCProperty {
	address, symbol, ok := p.resolveWord(fieldAddr)
	if !ok || symbol != "" || address == 0 {
		return nil
	}
	return p.readPropertyList(address)
}

func (p *metadataParser) readPropertyList(address uint64) []core.ObjectiveCProperty {
	if address == 0 {
		return nil
	}
	if cached, ok := p.propertyCache[address]; ok {
		return cached
	}
	p.propertyCache[address] = nil
	header, ok1 := p.readUint32(address)
	count, ok2 := p.readUint32(address + 4)
	if !ok1 || !ok2 || count == 0 {
		return nil
	}
	entsize := uint64(header & 0xffff)
	minEntry := uint64(2 * p.word)
	if entsize < minEntry || entsize > 1<<16 {
		p.warnf("property list at 0x%x has invalid entry size %d", address, entsize)
		return nil
	}
	if uint64(count) > maxObjCListCount || uint64(count) > uint64(p.a.Reader.Size())/entsize+1 {
		p.warnf("property list at 0x%x has %d entries; ignored", address, count)
		return nil
	}
	result := make([]core.ObjectiveCProperty, 0, minInt(int(count), 16))
	entries := address + 8
	for index := uint64(0); index < uint64(count); index++ {
		entry := entries + index*entsize
		if entry < entries {
			break
		}
		name := p.pointerString(entry)
		attrs := p.pointerString(entry + p.word)
		if name == "" {
			if !p.readUint32OK(entry) {
				break
			}
			continue
		}
		result = append(result, core.ObjectiveCProperty{Name: name, Attributes: attrs})
	}
	p.propertyCache[address] = result
	return result
}

func (p *metadataParser) ivarListPointer(fieldAddr uint64) []core.ObjectiveCIvar {
	address, symbol, ok := p.resolveWord(fieldAddr)
	if !ok || symbol != "" || address == 0 {
		return nil
	}
	return p.readIvarList(address)
}

func (p *metadataParser) readIvarList(address uint64) []core.ObjectiveCIvar {
	if address == 0 {
		return nil
	}
	if cached, ok := p.ivarCache[address]; ok {
		return cached
	}
	p.ivarCache[address] = nil
	header, ok1 := p.readUint32(address)
	count, ok2 := p.readUint32(address + 4)
	if !ok1 || !ok2 || count == 0 {
		return nil
	}
	entsize := uint64(header & 0xffff)
	minEntry := 3*p.word + 8
	if entsize < minEntry || entsize > 1<<16 {
		p.warnf("ivar list at 0x%x has invalid entry size %d", address, entsize)
		return nil
	}
	if uint64(count) > maxObjCListCount || uint64(count) > uint64(p.a.Reader.Size())/entsize+1 {
		p.warnf("ivar list at 0x%x has %d entries; ignored", address, count)
		return nil
	}
	result := make([]core.ObjectiveCIvar, 0, minInt(int(count), 16))
	entries := address + 8
	for index := uint64(0); index < uint64(count); index++ {
		entry := entries + index*entsize
		if entry < entries {
			break
		}
		name := p.pointerString(entry + p.word)
		if name == "" {
			if !p.readUint32OK(entry) {
				break
			}
			continue
		}
		offsetPtr, symbol, ok := p.resolveWord(entry)
		var offset uint32
		if ok && symbol == "" && offsetPtr != 0 {
			if value, ok := p.readUint32(offsetPtr); ok {
				offset = value
			} else if offsetPtr <= math.MaxUint32 {
				offset = uint32(offsetPtr)
			}
		}
		typ := p.pointerString(entry + 2*p.word)
		align, _ := p.readUint32(entry + 3*p.word)
		size, _ := p.readUint32(entry + 3*p.word + 4)
		result = append(result, core.ObjectiveCIvar{
			Name:      name,
			Type:      typ,
			Offset:    offset,
			Size:      size,
			Alignment: align,
		})
	}
	p.ivarCache[address] = result
	return result
}

func normalizeObjCClassSymbol(symbol string) string {
	for _, prefix := range []string{
		"__OBJC_CLASS_$_", "_OBJC_CLASS_$_", "OBJC_CLASS_$_",
		"__OBJC_METACLASS_$_", "_OBJC_METACLASS_$_", "OBJC_METACLASS_$_",
	} {
		if strings.HasPrefix(symbol, prefix) {
			return symbol[len(prefix):]
		}
	}
	return symbol
}

func normalizeProtocolSymbol(symbol string) string {
	for _, prefix := range []string{
		"__OBJC_PROTOCOL_$_", "_OBJC_PROTOCOL_$_", "OBJC_PROTOCOL_$_",
	} {
		if strings.HasPrefix(symbol, prefix) {
			return symbol[len(prefix):]
		}
	}
	return symbol
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
