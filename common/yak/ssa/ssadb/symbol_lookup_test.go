package ssadb

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSQLiteHotLookupIndexPlans(t *testing.T) {
	db := newProductionIRSchema(t)
	for _, mode := range []MatchMode{NameMatch, KeyMatch, NameMatch | KeyMatch} {
		fields := symbolFields(mode)
		scope := db.Where("program_name = ?", "fixture").NewScope(&IrIndex{})
		q, args := symbolLookupSQL(scope.QuotedTableName(), scope.CombinedConditionSql(), scope.SQLVars, fields, []int64{7, 9})
		plan := sqliteQueryPlan(t, db, q, args...)
		require.NotContains(t, plan, "SCAN ")
		require.NotContains(t, plan, "(program_name=?)")
		for _, column := range fields {
			require.Contains(t, plan, "program_name=? AND "+column+"=?")
		}
		require.Equal(t, len(fields), strings.Count(plan, "USING COVERING INDEX"))
	}

	for _, tc := range []struct {
		name, q string
		args    []any
		seeks   []string
	}{
		{"scope", scopeLookupSQL(true), []any{"p", "s"}, []string{"program_name=? AND scope_name=?", "scope_name=? AND variable_id=?"}},
		{"offset by file", "SELECT * FROM " + TableIrOffsets + " WHERE end_offset <= ? AND file_hash = ? AND deleted_at IS NULL", []any{4, "h"}, []string{"file_hash=?"}},
		{"source by hash", "SELECT * FROM ir_sources WHERE source_code_hash = ?", []any{"h"}, []string{"source_code_hash=?"}},
		{"source path", "SELECT * FROM ir_sources WHERE folder_path = ? AND file_name = ?", []any{"/p/", "f"}, []string{"folder_path=? AND file_name=?"}},
		{"const pool", "SELECT c.code_id FROM ir_const_pool_v1 p JOIN ir_codes c ON c.const_id=p.const_id AND c.program_name=p.program_name WHERE p.program_name=? AND p.const_id=? AND c.const_id<>0 AND c.deleted_at IS NULL", []any{"p", 2}, []string{"ux_ir_const_pool_program_const", "idx_ir_codes_program_const", "program_name=? AND const_id=?"}},
		{"name", "SELECT name FROM ir_name_pool_v1 WHERE name_id=?", []any{2}, []string{"INTEGER PRIMARY KEY"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := sqliteQueryPlan(t, db, tc.q, tc.args...)
			require.NotContains(t, plan, "SCAN ")
			require.NotContains(t, plan, "(program_name=?)")
			for _, key := range tc.seeks {
				require.Contains(t, plan, key)
			}
		})
	}
}

func TestSQLiteLegacySymbolLookupBeforeAndAfterIndexRestore(t *testing.T) {
	db := newProductionIRSchema(t)
	ctx := context.Background()
	v, zero := int64(7), int64(0)
	deleted := time.Now()
	require.NoError(t, SaveIrIndexBatch(db, []*IrIndex{
		{ProgramName: "p", ValueID: 1, VariableID: &v, ClassID: &v},
		{ProgramName: "p", ValueID: 1, FieldID: &v},
		{ProgramName: "p", ValueID: 2, ClassID: &v},
		{ProgramName: "p", ValueID: 3, FieldID: &v},
		{ProgramName: "p", ValueID: 4, VariableID: &zero},
		{ProgramName: "p", ValueID: 5, Model: Model{DeletedAt: &deleted}, VariableID: &v},
		{ProgramName: "q", ValueID: 6, VariableID: &v},
	}))
	check := func() {
		names := make([]int64, 257)
		for i := range names {
			names[i] = int64(i + 7)
		}
		names[256] = v
		ids, err := lookupSymbolIDs(ctx, db, "p", NameMatch|KeyMatch, names)
		require.NoError(t, err)
		require.ElementsMatch(t, []int64{1, 2, 3}, ids)
		ids, err = lookupSymbolIDs(ctx, db, "p", NameMatch, []int64{zero, v})
		require.NoError(t, err)
		require.ElementsMatch(t, []int64{1, 2, 4}, ids)
		ids, err = lookupSymbolIDs(ctx, db.Where("value_id = ?", 2), "p", NameMatch, []int64{v})
		require.NoError(t, err)
		require.Equal(t, []int64{2}, ids)
	}
	ddls, err := SuspendSecondaryIndexes(db)
	require.NoError(t, err)
	check()
	require.NoError(t, RestoreSecondaryIndexes(db, ddls))
	check()
}

func TestSQLiteCompactIrCodeRoundTrip(t *testing.T) {
	db := newProductionIRSchema(t)
	items := []*IrCode{
		{CodeID: 1, Opcode: 5, OpcodeName: "ConstInst", ShortVerboseName: "t1", String: "a<&", ExtraInformation: constStringJSON("a<&")},
		{CodeID: 2, Opcode: 5, OpcodeName: "custom", ShortVerboseName: "", String: "1", ExtraInformation: `{"const_value":1}`},
		{CodeID: 3, Opcode: 4, OpcodeName: "Call", ShortVerboseName: "t3", ExtraInformation: callPrefix + "[8,9]" + callMiddle + "4" + callSuffix},
		{CodeID: 4, Opcode: 5, OpcodeName: "", ShortVerboseName: "custom", ExtraInformation: "{}"},
		{CodeID: 5, Opcode: 2, OpcodeName: "BasicBlock", SourceCodeHash: "0123456789abcdef0123456789abcdef",
			ExtraInformation: `{"block_can_be_reached":2,"block_child":null,"block_finish":false,"block_id":5,"block_name":"\u001fA","block_preds":[3],"block_succs":[]}`},
		{CodeID: 6, Opcode: 2, OpcodeName: "BasicBlock", SourceCodeHash: "0123456789ABCDEF0123456789ABCDEF",
			ExtraInformation: `{"block_can_be_reached":0,"block_child":null,"block_finish":true,"block_id":6,"block_parent":0,"block_phis":[],"block_preds":[],"block_succs":[]}`},
	}
	for _, i := range items {
		i.ProgramName = "p"
	}
	require.NoError(t, InsertIrCodes(db, items, 4))
	var op, short, extra string
	require.NoError(t, db.DB().QueryRow("SELECT opcode_name,short_verbose_name,extra_information FROM ir_codes WHERE code_id=1").Scan(&op, &short, &extra))
	require.Empty(t, op)
	require.Empty(t, short)
	require.Empty(t, extra)
	var flags int64
	var hashBytes int
	require.NoError(t, db.DB().QueryRow(`SELECT storage_flags, length(source_code_hash), extra_information FROM ir_codes WHERE code_id=5`).Scan(&flags, &hashBytes, &extra))
	require.Equal(t, derivedBlockJSON|binarySourceHash, flags&(derivedBlockJSON|binarySourceHash))
	require.Equal(t, 16, hashBytes)
	require.Less(t, len(extra), len(items[4].ExtraInformation))
	for _, want := range items {
		var row IrCode
		require.NoError(t, db.Where("code_id=?", want.CodeID).First(&row).Error)
		batch, err := nativeGetIrCodesByIds(db, "p", []int64{want.CodeID})
		require.NoError(t, err)
		require.Len(t, batch, 1)
		for _, r := range []*IrCode{&row, batch[0], nativeGetIrCodeItemById(db, "p", want.CodeID)} {
			require.NotNil(t, r)
			require.Equal(t, want.OpcodeName, r.OpcodeName)
			require.Equal(t, want.ShortVerboseName, r.ShortVerboseName)
			require.Equal(t, want.ExtraInformation, r.ExtraInformation)
			require.Equal(t, want.SourceCodeHash, r.SourceCodeHash)
			require.Zero(t, r.StorageFlags)
		}
	}
	items[0].OpcodeName = ""
	items[0].ShortVerboseName = ""
	items[0].ExtraInformation = ""
	require.NoError(t, SaveIrCodeBatch(db, items[:1]))
	row := nativeGetIrCodeItemById(db, "p", 1)
	require.Empty(t, row.OpcodeName)
	require.Empty(t, row.ShortVerboseName)
	require.Empty(t, row.ExtraInformation)
}
