package ssa

import (
	"crypto/sha256"
	"database/sql/driver"
	"encoding/json"
	"reflect"
	"slices"
	"sync"

	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// Bind column addresses once per scratch row. Plain fields can be encoded
// through pointers, while SQL-valued fields must be converted on each use.
type irFingerprintRow struct {
	snapshot ssadb.IrCode
	columns  []any
	sql      []irFingerprintValuer
}

type irFingerprintValuer struct {
	index int
	value driver.Valuer
}

var irFingerprintRows = sync.Pool{New: func() any {
	r := new(irFingerprintRow)
	row := reflect.ValueOf(&r.snapshot).Elem()
	r.columns = make([]any, 0, row.NumField()-1)
	for i := 0; i < row.NumField(); i++ {
		if row.Type().Field(i).Name == "Model" {
			continue
		}
		ptr := row.Field(i).Addr().Interface()
		if v, ok := ptr.(driver.Valuer); ok {
			r.sql = append(r.sql, irFingerprintValuer{index: len(r.columns), value: v})
		}
		r.columns = append(r.columns, ptr)
	}
	return r
}}

// Fingerprint the complete IR payload, including in-place relation edits.
// Database identity and timestamps are assigned by GORM, not the compiler.
func irCodePersistenceFingerprint(ir *ssadb.IrCode) ([sha256.Size]byte, error) {
	r := irFingerprintRows.Get().(*irFingerprintRow)
	defer func() {
		// Do not keep strings or relation slices alive between calls.
		r.snapshot = ssadb.IrCode{}
		for _, col := range r.sql {
			r.columns[col.index] = nil
		}
		irFingerprintRows.Put(r)
	}()
	r.snapshot = *ir
	r.snapshot.Model = ssadb.Model{}
	// BeforeSave normalizes strings in place, including slice elements.
	r.snapshot.Variable = slices.Clone(ir.Variable)
	if err := r.snapshot.BeforeSave(nil); err != nil {
		return [sha256.Size]byte{}, err
	}
	// Int64Map contains private fields. Hash the SQL representation so
	// relation IDs and SQL-equivalent nil/empty slices retain their meaning.
	for _, col := range r.sql {
		value, err := col.value.Value()
		if err != nil {
			return [sha256.Size]byte{}, err
		}
		r.columns[col.index] = value
	}
	encoded, err := json.Marshal(r.columns)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	return sha256.Sum256(encoded), nil
}
