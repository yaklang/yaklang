package reactloops

import (
	"fmt"
	"strings"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

const (
	yakScriptMatchStressPluginCount = 10000
	yakScriptMatchStressInputSize   = 1 << 20
	yakScriptMatchBatchSize         = 500
)

func BenchmarkYakScriptMatchStrategies(b *testing.B) {
	db := createYakScriptMatchStressDatabase(b, yakScriptMatchStressPluginCount)
	targets := []string{"stress-plugin-00000", "stress-plugin-05000", "stress-plugin-09999"}
	input := buildYakScriptStressInput(targets, yakScriptMatchStressInputSize)
	for _, strategy := range []struct {
		name string
		fn   func(*gorm.DB, string) []string
	}{
		{"db_instr_match", matchYakScriptNamesByDatabase},
		{"go_strings_contains", matchYakScriptNamesByStringsContains},
		{"go_index_all_substrings", matchYakScriptNamesByIndexAllSubstrings},
	} {
		b.Run(strategy.name, func(b *testing.B) {
			b.ReportAllocs()
			var matches []string
			for i := 0; i < b.N; i++ {
				matches = strategy.fn(db, input)
			}
			b.StopTimer()
			require.ElementsMatch(b, targets, matches)
		})
	}
}

func matchYakScriptNamesByDatabase(db *gorm.DB, input string) []string {
	normalizedInput := strings.ToLower(strings.TrimSpace(input))
	if normalizedInput == "" {
		return nil
	}

	var matched []*schema.YakScript
	if err := db.Model(&schema.YakScript{}).
		Select("script_name").
		Where("script_name <> ''").
		Where("enable_for_ai = ?", true).
		Where("instr(?, lower(script_name)) > 0", normalizedInput).
		Find(&matched).Error; err != nil {
		return nil
	}

	names := make([]string, 0, len(matched))
	for _, script := range matched {
		if script == nil || script.ScriptName == "" {
			continue
		}
		names = append(names, script.ScriptName)
	}
	return normalizeCapabilityStrings(names)
}

func matchYakScriptNamesByStringsContains(db *gorm.DB, input string) []string {
	normalizedInput := strings.ToLower(strings.TrimSpace(input))
	if normalizedInput == "" {
		return nil
	}

	var allNames []string
	if err := db.Model(&schema.YakScript{}).
		Where("script_name <> ''").
		Where("enable_for_ai = ?", true).
		Pluck("script_name", &allNames).Error; err != nil {
		return nil
	}

	var matched []string
	for _, name := range allNames {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if strings.Contains(normalizedInput, strings.ToLower(name)) {
			matched = append(matched, name)
		}
	}
	return normalizeCapabilityStrings(matched)
}

func matchYakScriptNamesByIndexAllSubstrings(db *gorm.DB, input string) []string {
	normalizedInput := strings.ToLower(strings.TrimSpace(input))
	if normalizedInput == "" {
		return nil
	}

	var allNames []string
	if err := db.Model(&schema.YakScript{}).
		Where("script_name <> ''").
		Where("enable_for_ai = ?", true).
		Pluck("script_name", &allNames).Error; err != nil {
		return nil
	}

	loweredNames := make([]string, 0, len(allNames))
	originalNames := make([]string, 0, len(allNames))
	for _, name := range allNames {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		originalNames = append(originalNames, name)
		loweredNames = append(loweredNames, strings.ToLower(name))
	}

	matches := utils.IndexAllSubstrings(normalizedInput, loweredNames...)
	seen := make(map[int]bool)
	var matched []string
	for _, match := range matches {
		if len(match) != 2 {
			continue
		}
		patternIdx := match[0]
		if patternIdx < 0 || patternIdx >= len(originalNames) || seen[patternIdx] {
			continue
		}
		seen[patternIdx] = true
		matched = append(matched, originalNames[patternIdx])
	}
	return normalizeCapabilityStrings(matched)
}

func createYakScriptMatchStressDatabase(t testing.TB, pluginCount int) *gorm.DB {
	t.Helper()

	db, err := utils.CreateTempTestDatabaseInMemory()
	if err != nil {
		t.Fatalf("create temp profile db failed: %v", err)
	}

	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.AutoMigrate(&schema.YakScript{}).Error)

	types := []string{"yak", "mitm", "port-scan"}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatalf("begin transaction failed: %v", tx.Error)
	}
	defer tx.Rollback()

	flush := func(start, end int) {
		if start >= end {
			return
		}
		now := time.Now()
		var query strings.Builder
		var args []interface{}
		query.WriteString(`INSERT INTO yak_scripts (script_name, type, help, enable_for_ai, ai_desc, ai_keywords, ai_usage, created_at, updated_at) VALUES `)
		for i := start; i < end; i++ {
			if i > start {
				query.WriteString(",")
			}
			query.WriteString("(?, ?, ?, ?, ?, ?, ?, ?, ?)")
			args = append(args,
				fmt.Sprintf("stress-plugin-%05d", i),
				types[i%len(types)],
				fmt.Sprintf("stress test plugin #%d", i),
				true,
				fmt.Sprintf("AI description for stress plugin #%d", i),
				"stress,plugin,match",
				"stress test usage",
				now,
				now,
			)
		}
		if err := tx.Exec(query.String(), args...).Error; err != nil {
			t.Fatalf("seed yak scripts failed: %v", err)
		}
	}

	for start := 0; start < pluginCount; start += yakScriptMatchBatchSize {
		end := start + yakScriptMatchBatchSize
		if end > pluginCount {
			end = pluginCount
		}
		flush(start, end)
	}
	if err := tx.Commit().Error; err != nil {
		t.Fatalf("commit yak script seed transaction failed: %v", err)
	}

	return db
}

func buildYakScriptStressInput(targetNames []string, targetSize int) string {
	if targetSize <= 0 {
		targetSize = yakScriptMatchStressInputSize
	}

	var builder strings.Builder
	noiseChunk := "0123456789abcdefghijklmnopqrstuvwxyz_stress_noise_"
	for builder.Len() < targetSize-len(strings.Join(targetNames, " "))-128 {
		builder.WriteString(noiseChunk)
	}

	builder.WriteString(" begin_target_plugins ")
	for _, name := range targetNames {
		builder.WriteString(name)
		builder.WriteString(" ")
	}
	builder.WriteString(" end_target_plugins ")

	for builder.Len() < targetSize {
		builder.WriteString("x")
	}

	return builder.String()
}
