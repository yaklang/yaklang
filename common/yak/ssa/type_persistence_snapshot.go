package ssa

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// irTypeJSONBufPool is process-wide on purpose. writeTo copies the JSON out
// with Buffer.String before Put, so concurrent programs never share a buffer
// that is still being written. A pool per program would only add memory.
var irTypeJSONBufPool = sync.Pool{New: func() any { return new(bytes.Buffer) }}

const (
	typePersistenceGeneric = iota
	typePersistenceNamed
	typePersistenceBasic
	typePersistenceBlueprint
	typePersistenceAlias
	typePersistenceChannel
)

// These are exactly the fields persisted by type2IrType. Capture them while
// the compiler owns the type graph; encoding workers never call Type methods.
type typePersistenceSnapshot struct {
	id              int64
	kind, extraKind int
	floatCast       bool
	blueprintKind   string
	aliasPackage    string
	underlyingName  string
	shape           int
	text, name      string
	fullNames       []string
	parents, ifaces []int64
	container       int64
	byteLayout      *TypeByteLayout
}

// typePersistIdentity is the map-cache key for one type. Fields are the
// persisted inputs that can change without a full snapshot: name-pool
// identity, full-name generation, and blueprint links. Types whose String()
// walks a structural graph stay uncached and take the snapshot path.
type typePersistIdentity struct {
	namesGen, relationGen uint64
	container             int64
	// relationIDs covers the ids of the parent/interface blueprints. They are
	// part of the persisted body, so a blueprint that only receives its id
	// after the child row was written must invalidate this key too.
	relationIDs     uint64
	kind, extraKind int
	floatCast       bool
	name, extra     string
}

// blueprintRelationIDs mixes the ids of the blueprints a class points at. The
// order participates so a reordering is not mistaken for no change.
func blueprintRelationIDs(t *Blueprint) uint64 {
	const (
		offset64 uint64 = 14695981039346656037
		prime64  uint64 = 1099511628211
	)
	h := offset64
	for _, p := range t.ParentBlueprints {
		if p == nil {
			continue
		}
		h = (h ^ uint64(p.GetId())) * prime64
	}
	h = (h ^ 0x9e3779b97f4a7c15) * prime64
	for _, p := range t.InterfaceBlueprints {
		if p == nil {
			continue
		}
		h = (h ^ uint64(p.GetId())) * prime64
	}
	return h
}

func typePersistIdentityOf(typ Type) (typePersistIdentity, bool) {
	if utils.IsNil(typ) {
		return typePersistIdentity{}, false
	}
	switch t := typ.(type) {
	case *BasicType:
		name := ""
		if t.description != nil {
			name = t.description.name
		}
		return typePersistIdentity{
			namesGen: t.fullTypeName.generation(), kind: int(t.GetTypeKind()), extraKind: int(t.Kind), name: name, floatCast: t.floatCast,
		}, true
	case *ObjectType:
		if t.Name == "" || t.Combination || t.IsUnion || t.Len > 0 || len(t.Keys) > 0 || t.byteLayout != nil {
			return typePersistIdentity{}, false
		}
		return typePersistIdentity{namesGen: t.fullTypeName.generation(), kind: int(t.GetTypeKind()), name: t.Name}, true
	case *FunctionType:
		if t.Name == "" {
			return typePersistIdentity{}, false
		}
		return typePersistIdentity{namesGen: t.fullTypeName.generation(), kind: int(t.GetTypeKind()), name: t.Name}, true
	case *Blueprint:
		container := int64(-1)
		if c := t.Container(); !utils.IsNil(c) {
			container = c.GetId()
		}
		return typePersistIdentity{
			namesGen: t.fullTypeName.generation(), relationGen: t.relationGen.Load(), container: container,
			relationIDs: blueprintRelationIDs(t),
			kind:        int(t.GetTypeKind()), name: t.Name, extra: string(t.Kind),
		}, true
	default:
		return typePersistIdentity{}, false
	}
}

// Type snapshots never descend into recursive field or method graphs.
func (s *typePersistenceSnapshot) captureUnderlying(t Type) {
	s.extraKind = int(AnyTypeKind)
	if obj := UnderlyingObjectType(t); obj != nil {
		s.extraKind, s.underlyingName = int(obj.GetTypeKind()), obj.Name
	} else if base, ok := t.(*BasicType); ok && base != nil {
		s.extraKind, s.underlyingName = int(base.GetTypeKind()), base.GetName()
	}
}

func snapshotTypePersistence(typ Type) typePersistenceSnapshot {
	s := typePersistenceSnapshot{id: typ.GetId(), kind: int(typ.GetTypeKind()), text: typ.String(), fullNames: typ.GetFullTypeNames()}
	switch t := typ.(type) {
	case *FunctionType:
		s.shape, s.name = typePersistenceNamed, t.Name
	case *AliasType:
		s.shape, s.name, s.aliasPackage = typePersistenceAlias, t.Name, t.pkgPath
		s.captureUnderlying(t.GetType())
	case *ChanType:
		s.shape = typePersistenceChannel
		s.captureUnderlying(t.Elem)
	case *ObjectType:
		s.shape, s.name = typePersistenceNamed, t.Name
		if t.IsUnion || t.Len > 0 || len(t.Keys) > 0 || t.byteLayout != nil {
			s.byteLayout = ComputeTypeByteLayout(t)
		}
	case *BasicType:
		s.shape, s.name, s.extraKind = typePersistenceBasic, t.GetName(), int(t.Kind)
		s.floatCast = t.floatCast
	case *Blueprint:
		s.shape, s.name, s.blueprintKind = typePersistenceBlueprint, t.Name, string(t.Kind)
		for _, p := range t.ParentBlueprints {
			s.parents = append(s.parents, p.GetId())
		}
		for _, p := range t.InterfaceBlueprints {
			s.ifaces = append(s.ifaces, p.GetId())
		}
		s.container = -1
		if c := t.Container(); !utils.IsNil(c) {
			s.container = c.GetId()
		}
	}
	return s
}

func (s typePersistenceSnapshot) fingerprint() [sha256.Size]byte {
	h := sha256.New()
	var number [8]byte
	integer := func(v int64) { binary.LittleEndian.PutUint64(number[:], uint64(v)); h.Write(number[:]) }
	str := func(v string) { integer(int64(len(v))); h.Write(utils.UnsafeStringToBytes(v)) }
	integer(int64(s.shape))
	integer(int64(s.kind))
	integer(int64(s.extraKind))
	if s.floatCast {
		integer(-1)
	}
	str(s.text)
	str(s.name)
	str(s.blueprintKind)
	if s.shape == typePersistenceAlias || s.shape == typePersistenceChannel {
		str(s.underlyingName)
		str(s.aliasPackage)
	}
	if s.fullNames == nil {
		integer(-1)
	} else {
		integer(int64(len(s.fullNames)))
	}
	for _, name := range s.fullNames {
		str(name)
	}
	integer(int64(len(s.parents)))
	for _, id := range s.parents {
		integer(id)
	}
	integer(int64(len(s.ifaces)))
	for _, id := range s.ifaces {
		integer(id)
	}
	integer(s.container)
	if s.byteLayout == nil {
		integer(0)
	} else {
		integer(1)
		if s.byteLayout.IsUnion {
			integer(1)
		} else {
			integer(0)
		}
		integer(s.byteLayout.ByteSize)
		integer(s.byteLayout.ElemSize)
		integer(s.byteLayout.ElemCount)
		integer(int64(len(s.byteLayout.Fields)))
		for _, f := range s.byteLayout.Fields {
			str(f.Name)
			integer(f.Offset)
			integer(f.Size)
		}
	}
	var result [sha256.Size]byte
	h.Sum(result[:0])
	return result
}

func (s typePersistenceSnapshot) writeTo(ir *ssadb.IrType) {
	param := map[string]any{"fullTypeName": s.fullNames}
	if s.shape != typePersistenceGeneric {
		param["name"] = s.name
	}
	if s.shape == typePersistenceAlias {
		param["aliasPackage"] = s.aliasPackage
	}
	if s.shape == typePersistenceAlias || s.shape == typePersistenceChannel {
		param["underlying"] = s.extraKind
		param["underlyingName"] = s.underlyingName
	}
	if s.shape == typePersistenceBasic {
		param["kind"] = s.extraKind
		if s.floatCast {
			param["floatCast"] = true
		}
	}
	if s.shape == typePersistenceBlueprint {
		param["kind"] = s.blueprintKind
		param["parentBlueprints"], param["interfaceBlueprints"] = s.parents, s.ifaces
		param["container"] = s.container
	}
	if s.byteLayout != nil && (s.byteLayout.IsUnion || s.byteLayout.ElemCount > 0 || len(s.byteLayout.Fields) > 0 || s.byteLayout.ByteSize > 0) {
		param["byteLayout"] = s.byteLayout
	}
	buf := irTypeJSONBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	if err := json.NewEncoder(buf).Encode(param); err != nil {
		log.Errorf("SaveTypeToDB: %v", err)
	}
	ir.TypeId, ir.Kind, ir.String = uint64(s.id), s.kind, s.text
	ir.ExtraInformation = strings.TrimSuffix(buf.String(), "\n")
	buf.Reset()
	irTypeJSONBufPool.Put(buf)
}

func marshalTypeSnapshots(program string, snapshots []typePersistenceSnapshot, fingerprints [][sha256.Size]byte, concurrency int) []*ssadb.IrType {
	rows := make([]*ssadb.IrType, len(snapshots))
	if len(snapshots) == 0 {
		return rows
	}
	if len(fingerprints) != len(snapshots) {
		fingerprints = make([][sha256.Size]byte, len(snapshots))
		for i := range snapshots {
			fingerprints[i] = snapshots[i].fingerprint()
		}
	}
	// Same persisted payload can belong to different Type IDs. Encode it once
	// and copy the immutable strings. Do not alias the row structs or change IDs.
	first := make(map[[sha256.Size]byte]int, len(snapshots))
	unique := make([]int, 0, len(snapshots))
	for i, fp := range fingerprints {
		if _, ok := first[fp]; ok {
			continue
		}
		first[fp] = i
		unique = append(unique, i)
	}
	if concurrency <= 0 {
		concurrency = ssaconfig.DefaultCPUConcurrency()
	}
	workers := min(concurrency, (len(unique)+63)/64)
	encode := func(i int) {
		rows[i] = ssadb.EmptyIrType(program, uint64(snapshots[i].id))
		snapshots[i].writeTo(rows[i])
	}
	if workers <= 1 {
		for _, i := range unique {
			encode(i)
		}
	} else {
		var next atomic.Int64
		var wg sync.WaitGroup
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				for {
					n := int(next.Add(1) - 1)
					if n >= len(unique) {
						return
					}
					encode(unique[n])
				}
			}()
		}
		wg.Wait()
	}
	for i, fp := range fingerprints {
		src := first[fp]
		if src == i {
			continue
		}
		encoded := rows[src]
		row := ssadb.EmptyIrType(program, uint64(snapshots[i].id))
		row.Kind, row.String, row.ExtraInformation = encoded.Kind, encoded.String, encoded.ExtraInformation
		rows[i] = row
	}
	return rows
}
