package ssadb

import (
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/yaklang/gorm"
)

// Package-wide rule: there is exactly one text-sanitizing policy for every
// value this store persists. A caller must not sanitize a string before it
// hands a row to GORM; sanitizePersistedStrings is the single entry point, and
// every write path reaches it through a BeforeSave hook (or calls it directly
// where the native insert paths bypass GORM).

// sanitizePersistedString removes bytes that a database would reject from one
// string. PostgreSQL refuses them at the wire-protocol level, MySQL and SQLite
// store them, and the unified policy keeps the same text on every backend. Two
// classes of bytes are stripped:
//
//  1. NUL bytes (\x00) — PG aborts with
//     `pq: invalid byte sequence for encoding "UTF8": 0x00`.
//  2. Invalid UTF-8 byte sequences — PG aborts with the same error family,
//     e.g. `pq: invalid byte sequence for encoding "UTF8": 0xa0` or
//     `... 0xe8 0x07 0x10`. A lone continuation byte (0xa0) or a 3-byte
//     leader (0xe8) followed by non-continuation bytes (0x07 0x10) are not
//     valid UTF-8 and PG rejects the whole batch.
//
// Both failures abort the entire dbcache save batch, which on a large project
// compile leaves hundreds of thousands of resident IR items unpersisted and
// fails the scan at the compile phase with `resident items were not persisted
// on close`.
//
// SSA string constants derived from source code (e.g. binary resource files
// parsed as constants, non-UTF-8 source files) can carry these bytes; stripping
// them is lossless from the perspective of vulnerability detection — invalid
// bytes are never part of valid source identifiers, type names, or instruction
// strings, and valid multi-byte UTF-8 content (CJK, emoji) is preserved by
// strings.ToValidUTF8.
//
// Invalid bytes are dropped (replaced with the empty string, not U+FFFD) for
// every model, audit rows included. Dropping keeps the stored text identical to
// the policy the IR tables already use, so a constant and the audit TmpValue
// rendered from it persist as the same string, and no identifier gains a
// character it never contained.
func sanitizePersistedString(s string) string {
	if !strings.ContainsRune(s, 0) && utf8.ValidString(s) {
		return s
	}
	// strings.ToValidUTF8 replaces each invalid byte sequence with the given
	// replacement; "" drops the invalid bytes entirely. It does NOT remove
	// NUL bytes (NUL is a valid 1-byte UTF-8 rune), so strip NUL explicitly.
	cleaned := strings.ToValidUTF8(s, "")
	if strings.IndexByte(cleaned, 0) >= 0 {
		cleaned = strings.ReplaceAll(cleaned, "\x00", "")
	}
	return cleaned
}

// sanitizeIfNeeded returns s unchanged when it holds no rejected byte, so a
// clean string — the common case — is not copied.
func sanitizeIfNeeded(s string) string {
	if needsSanitize(s) {
		return sanitizePersistedString(s)
	}
	return s
}

// needsSanitize reports whether a string contains bytes the store must strip
// (NUL or invalid UTF-8). Used as a fast path so clean strings — the common
// case — are not copied.
func needsSanitize(s string) bool {
	// IndexByte is a single assembly scan and finds the NUL most rows never
	// have; ContainsRune would walk runes and decode UTF-8 on the same bytes.
	return strings.IndexByte(s, 0) >= 0 || !utf8.ValidString(s)
}

// sanitizePersistedStrings strips rejected bytes from every string field (and
// every element of []string fields) on a struct. This automatically covers
// newly added string fields without manual maintenance, and it is the single
// entry point for audit rows as well: AuditNode, AuditEdge, AuditResult and
// IrIndex install BeforeSave hooks that call it, so callers never sanitize
// before a write.
//
// It handles:
//   - Top-level string fields
//   - string fields inside embedded structs (e.g. gorm.Model is NOT embedded
//     in IrNamePool, but IrCode embeds gorm.Model — gorm.Model has no string
//     fields, so it is a no-op there)
//   - Custom types whose underlying type is []string (e.g. StringSlice)
//
// It is called from BeforeSave GORM hooks on each SSA DB model, and directly by
// the native insert paths that bypass GORM.
func sanitizePersistedStrings(v any) {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Ptr {
		return
	}
	rv = rv.Elem()
	if rv.Kind() != reflect.Struct {
		return
	}
	sanitizePersistedFields(rv)
}

// sanitizePersistedFields walks the struct's fields recursively.
func sanitizePersistedFields(rv reflect.Value) {
	t := rv.Type()
	for i := 0; i < rv.NumField(); i++ {
		field := rv.Field(i)
		if !field.CanSet() {
			continue
		}
		switch field.Kind() {
		case reflect.String:
			s := field.String()
			if needsSanitize(s) {
				field.SetString(sanitizePersistedString(s))
			}
		case reflect.Slice:
			// Handle []string (including StringSlice which is []string)
			if field.Type().Elem().Kind() == reflect.String {
				sanitizePersistedSlice(field)
			}
		case reflect.Struct:
			// Recurse into embedded/anonymous structs only (avoid touching
			// non-embedded value structs that we don't own).
			if t.Field(i).Anonymous {
				sanitizePersistedFields(field)
			}
		case reflect.Ptr:
			if !field.IsNil() && field.Elem().Kind() == reflect.Struct {
				sanitizePersistedFields(field.Elem())
			}
		}
	}
}

// sanitizePersistedSlice strips PG-rejected bytes from every element of a
// []string slice (including the StringSlice custom type).
func sanitizePersistedSlice(field reflect.Value) {
	if field.Type().Elem().Kind() != reflect.String {
		return
	}
	n := field.Len()
	for i := 0; i < n; i++ {
		elem := field.Index(i)
		s := elem.String()
		if needsSanitize(s) {
			elem.SetString(sanitizePersistedString(s))
		}
	}
}

// BeforeSave hooks for SSA DB models.
//
// These hooks fire on every GORM write path: tx.Save, db.Save, db.Create,
// and db.Where().Assign().FirstOrCreate() (used by UpsertIrCode). They run
// before the row is sent to PostgreSQL, stripping bytes that PG would
// reject at the protocol level.

// sanitizeIrCodeRow is the hand-written fast path for the instruction persist
// loop. The reflective walker costs about 480 ns per row and the compile calls
// it for every instruction, where it measured at 7-18% of the native upsert
// path. TestSanitizeFastPathCoversEveryStringField pins the field list to the
// model, so a new string field cannot silently skip sanitation.
func sanitizeIrCodeRow(item *IrCode) {
	if item == nil {
		return
	}
	item.ProgramName = sanitizeIfNeeded(item.ProgramName)
	item.Version = sanitizeIfNeeded(item.Version)
	item.SourceCodeHash = sanitizeIfNeeded(item.SourceCodeHash)
	item.OpcodeName = sanitizeIfNeeded(item.OpcodeName)
	item.OpcodeOperator = sanitizeIfNeeded(item.OpcodeOperator)
	item.Name = sanitizeIfNeeded(item.Name)
	item.VerboseName = sanitizeIfNeeded(item.VerboseName)
	item.ShortVerboseName = sanitizeIfNeeded(item.ShortVerboseName)
	item.String = sanitizeIfNeeded(item.String)
	item.ReadableName = sanitizeIfNeeded(item.ReadableName)
	item.ReadableNameShort = sanitizeIfNeeded(item.ReadableNameShort)
	item.ProgramCompileHash = sanitizeIfNeeded(item.ProgramCompileHash)
	item.ExtraInformation = sanitizeIfNeeded(item.ExtraInformation)
	item.ConstType = sanitizeIfNeeded(item.ConstType)
	for i := range item.Variable {
		item.Variable[i] = sanitizeIfNeeded(item.Variable[i])
	}
}

func (r *IrCode) BeforeSave(tx *gorm.DB) error {
	sanitizeIrCodeRow(r)
	return nil
}

func (t *IrType) BeforeSave(tx *gorm.DB) error {
	sanitizePersistedStrings(t)
	return nil
}

func (i *IrNamePool) BeforeSave(tx *gorm.DB) error {
	sanitizePersistedStrings(i)
	return nil
}

func (c *IrConst) BeforeSave(tx *gorm.DB) error {
	sanitizePersistedStrings(c)
	return nil
}

func (r *IrOffset) BeforeSave(tx *gorm.DB) error {
	sanitizePersistedStrings(r)
	return nil
}

// Audit rows carry source-derived text too: TmpValue and VerboseName hold
// rendered values, and rule text can contain invalid bytes. They are written
// through GORM, so the hook is the only place that covers every caller.
// sanitizeAuditNodeRow is the hand-written fast path for the audit node write
// path; the embedded status struct holds most of its text.
func sanitizeAuditNodeRow(n *AuditNode) {
	if n == nil {
		return
	}
	n.TaskId = sanitizeIfNeeded(n.TaskId)
	n.ResultVariable = sanitizeIfNeeded(n.ResultVariable)
	n.RiskHash = sanitizeIfNeeded(n.RiskHash)
	n.RiskFeatureHash = sanitizeIfNeeded(n.RiskFeatureHash)
	n.RuleName = sanitizeIfNeeded(n.RuleName)
	n.RuleTitle = sanitizeIfNeeded(n.RuleTitle)
	n.ProgramName = sanitizeIfNeeded(n.ProgramName)
	n.NodeID = sanitizeIfNeeded(n.NodeID)
	n.TmpValue = sanitizeIfNeeded(n.TmpValue)
	n.TmpValueFileHash = sanitizeIfNeeded(n.TmpValueFileHash)
	n.VerboseName = sanitizeIfNeeded(n.VerboseName)
}

func (n *AuditNode) BeforeSave(tx *gorm.DB) error {
	sanitizeAuditNodeRow(n)
	return nil
}

func (e *AuditEdge) BeforeSave(tx *gorm.DB) error {
	sanitizePersistedStrings(e)
	return nil
}

func (r *AuditResult) BeforeSave(tx *gorm.DB) error {
	sanitizePersistedStrings(r)
	return nil
}

// IrIndex.ScopeName is a rendered variable/class name. Identifiers normally
// cannot carry NUL or invalid UTF-8, but a legacy or synthesized row can.
func (i *IrIndex) BeforeSave(tx *gorm.DB) error {
	sanitizePersistedStrings(i)
	return nil
}
