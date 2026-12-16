package ssa

import (
	"crypto/sha256"
	"database/sql/driver"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// Original per-field SQL encoding, kept as an independent compatibility oracle.
func legacyIRFingerprint(ir *ssadb.IrCode) ([sha256.Size]byte, error) {
	snapshot := *ir
	snapshot.Model = ssadb.Model{}
	// Match the actual write hook before JSON's invalid-UTF-8 replacement.
	// Copy the string slice so normalization cannot mutate the source record.
	snapshot.Variable = slices.Clone(ir.Variable)
	if err := snapshot.BeforeSave(nil); err != nil {
		return [sha256.Size]byte{}, err
	}
	// Int64Map contains private key/value fields, so ordinary JSON loses the
	// relation IDs. Use every column's SQL value, also equating nil/empty
	// slices whose driver.Valuer stores the same empty string.
	row := reflect.ValueOf(&snapshot).Elem()
	columns := make([]any, 0, row.NumField()-1)
	for i := 0; i < row.NumField(); i++ {
		field := row.Type().Field(i)
		if field.Name == "Model" {
			continue
		}
		value := row.Field(i).Interface()
		if valuer, ok := value.(driver.Valuer); ok {
			var err error
			value, err = valuer.Value()
			if err != nil {
				return [sha256.Size]byte{}, err
			}
		}
		columns = append(columns, value)
	}
	encoded, err := json.Marshal(columns)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	return sha256.Sum256(encoded), nil
}

func TestIRFingerprintMatchesLegacyColumns(t *testing.T) {
	check := func(row *ssadb.IrCode) [sha256.Size]byte {
		t.Helper()
		want, err := legacyIRFingerprint(row)
		require.NoError(t, err)
		got, err := irCodePersistenceFingerprint(row)
		require.NoError(t, err)
		require.Equal(t, want, got)
		return got
	}
	empty := check(&ssadb.IrCode{})
	var all ssadb.IrCode
	fields := reflect.ValueOf(&all).Elem()
	for i := 0; i < fields.NumField(); i++ {
		name := fields.Type().Field(i).Name
		if name == "Model" {
			all.ID = 42
			continue
		}
		// Exercise each column independently so a new field cannot silently
		// disappear or move in the persisted byte sequence.
		var one ssadb.IrCode
		field := reflect.ValueOf(&one).Elem().Field(i)
		switch p := field.Addr().Interface().(type) {
		case *int64:
			*p = -1<<52 + int64(i)
		case *bool:
			*p = true
		case *string:
			*p = name + "\x00\xff\n\"<>&中\u2028"
		case *ssadb.Int64Slice:
			*p = ssadb.Int64Slice{-5, 0, 42, 42}
		case *ssadb.Int64Map:
			p.Append(123, 456)
			p.Append(123, -1)
		case *ssadb.StringSlice:
			*p = ssadb.StringSlice{"a,b", "non\x00ascii\xff", "<>&"}
		default:
			t.Fatalf("add a fingerprint fixture for %s (%T)", name, p)
		}
		require.NotEqual(t, empty, check(&one), name)
		fields.Field(i).Set(field)
	}
	check(&all)
	require.Equal(t, empty, check(&ssadb.IrCode{Model: all.Model}))
}

func BenchmarkIRCodePersistenceFingerprint(b *testing.B) {
	row := &ssadb.IrCode{
		ProgramName: "simple", CodeID: 101, Opcode: int64(SSAOpcodeCall), OpcodeName: "Call",
		Name: "callback", SourceCodeStartOffset: 3918, SourceCodeEndOffset: 3962,
		CurrentFunction: 110, CurrentBlock: 111, Users: ssadb.Int64Slice{105, 107, 139},
		Variable: ssadb.StringSlice{"callback"}, ExtraInformation: `{"call_args":[11,14],"call_method":102}`,
	}
	row.ObjectMemberPairs.Append(300, 404)
	for _, bench := range []struct {
		name string
		hash func(*ssadb.IrCode) ([sha256.Size]byte, error)
	}{{"legacy", legacyIRFingerprint}, {"current", irCodePersistenceFingerprint}} {
		b.Run(bench.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := bench.hash(row); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
