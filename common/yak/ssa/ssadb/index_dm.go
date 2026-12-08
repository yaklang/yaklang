package ssadb

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/yaklang/gorm"
)

// installDMIRIndexes installs the IR index set on DM: an equivalent index is
// reused (DM rejects a second on the same columns) and duplicates fail first.
func installDMIRIndexes(db *gorm.DB) error {
	type dmIndex struct {
		name, table, columns string
		unique               bool
	}
	specs := []dmIndex{
		{"ux_ir_codes_program_code", TableIrCodes, "program_name,code_id", true},
		{"ux_ir_offsets_program_value_file_range", TableIrOffsets, "program_name,value_id,file_hash,start_offset,end_offset,COALESCE(variable_name,'')", true},
		{"idx_ir_codes_program_opcode", TableIrCodes, "program_name,opcode", false},
		{irTypeUniqueIndex, TableIrTypes, "program_name,type_id", true},
		{"idx_ir_indices_program_value", TableIrIndices, "program_name,value_id", false},
		{"idx_ir_name_pool_program_name_name", TableIrNamePool, "program_name,name", false},
	}
	for _, spec := range irSearchIndexes() {
		specs = append(specs, dmIndex{spec.Name, spec.Table, strings.Join(spec.Columns, ","), false})
	}
	for _, spec := range specs {
		if db.Dialect().HasIndex(spec.table, spec.name) {
			continue
		}
		rows, err := nativeQueryContextDB(db, nil, `SELECT I.INDEX_NAME,I.UNIQUENESS,C.COLUMN_NAME FROM ALL_INDEXES I JOIN ALL_IND_COLUMNS C ON C.INDEX_OWNER=I.OWNER AND C.INDEX_NAME=I.INDEX_NAME WHERE I.OWNER=SYS_CONTEXT('USERENV','CURRENT_SCHEMA') AND I.TABLE_NAME=? ORDER BY I.INDEX_NAME,C.COLUMN_POSITION`, strings.ToUpper(spec.table))
		if err != nil {
			return err
		}
		unique, columns := map[string]bool{}, map[string][]string{}
		for rows.Next() {
			var name, kind string
			var column sql.NullString
			if err = rows.Scan(&name, &kind, &column); err != nil {
				rows.Close()
				return err
			}
			unique[name] = kind == "UNIQUE"
			columns[name] = append(columns[name], strings.ToLower(column.String))
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		matched := []string{}
		reused := false
		for name, parts := range columns {
			if strings.Join(parts, ",") != spec.columns {
				continue
			}
			if !spec.unique || unique[name] {
				reused = true
				break
			}
			matched = append(matched, name)
		}
		if reused {
			continue
		}
		if spec.unique {
			var duplicates int64
			row := nativeQueryRowContext(db, nil, "SELECT COUNT(*) FROM (SELECT "+spec.columns+" FROM "+QuoteIdent(db, spec.table)+" GROUP BY "+spec.columns+" HAVING COUNT(*)>1)")
			if row == nil {
				return sql.ErrConnDone
			}
			if err = row.Scan(&duplicates); err != nil {
				return err
			}
			if duplicates > 0 {
				return fmt.Errorf("DM IR index %s requires explicit duplicate repair", spec.name)
			}
		}
		for _, name := range matched {
			if err = nativeExec(db, "DROP INDEX "+QuoteIdent(db, name)); err != nil {
				return err
			}
		}
		indexName := spec.name
		if len(matched) > 0 {
			indexName = matched[0]
		}
		kind := ""
		if spec.unique {
			kind = "UNIQUE "
		}
		if err = nativeExec(db, "CREATE "+kind+"INDEX "+QuoteIdent(db, indexName)+" ON "+QuoteIdent(db, spec.table)+" ("+spec.columns+")"); err != nil {
			return err
		}
	}
	return nil
}
