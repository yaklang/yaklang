package bizhelper

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/yaklang/gorm"
	_ "github.com/yaklang/gorm/dialects/sqlite"
)

type TestModelUInt64 struct {
	ID uint `gorm:"primary_key"`
	A  uint64
	B  uint64
}

func TestExactQueryMultipleUInt64ArrayOr(t *testing.T) {
	db, err := gorm.Open("sqlite3", ":memory:")
	assert.NoError(t, err)
	defer db.Close()

	db.AutoMigrate(&TestModelUInt64{})

	db.Create(&TestModelUInt64{ID: 1, A: 100, B: 200})
	db.Create(&TestModelUInt64{ID: 2, A: 300, B: 400})
	db.Create(&TestModelUInt64{ID: 3, A: 500, B: 600})

	t.Run("Single match A", func(t *testing.T) {
		var results []TestModelUInt64
		ExactQueryMultipleUInt64ArrayOr(db, []string{"A", "B"}, []uint64{100}).Find(&results)
		assert.Equal(t, 1, len(results))
		assert.Equal(t, uint(1), results[0].ID)
	})

	t.Run("Single match B", func(t *testing.T) {
		var results []TestModelUInt64
		ExactQueryMultipleUInt64ArrayOr(db, []string{"A", "B"}, []uint64{400}).Find(&results)
		assert.Equal(t, 1, len(results))
		assert.Equal(t, uint(2), results[0].ID)
	})

	t.Run("Multiple match", func(t *testing.T) {
		var results []TestModelUInt64
		ExactQueryMultipleUInt64ArrayOr(db, []string{"A", "B"}, []uint64{100, 400}).Find(&results)
		assert.Equal(t, 2, len(results))
	})

	t.Run("No match", func(t *testing.T) {
		var results []TestModelUInt64
		ExactQueryMultipleUInt64ArrayOr(db, []string{"A", "B"}, []uint64{999}).Find(&results)
		assert.Equal(t, 0, len(results))
	})
}

type TestModelString struct {
	ID   uint `gorm:"primary_key"`
	Name string
}

func TestExactQueryStringArrayIn(t *testing.T) {
	db, err := gorm.Open("sqlite3", ":memory:")
	assert.NoError(t, err)
	defer db.Close()

	db.AutoMigrate(&TestModelString{})
	db.Create(&TestModelString{ID: 1, Name: "first"})
	db.Create(&TestModelString{ID: 2, Name: "second"})
	db.Create(&TestModelString{ID: 3, Name: "third"})
	db.Create(&TestModelString{ID: 4, Name: "fourth"})

	// 超过 SQLite 默认单语句参数上限 32766，验证不会再展开为等量的绑定变量。
	const valueCount = 40000
	values := make([]string, valueCount)
	for i := range values {
		values[i] = fmt.Sprintf("missing-%d", i)
	}
	values[0], values[15000], values[32766], values[39999] = "fourth", "second", "first", "third"

	queryTemplate, args, err := exactQueryStringArrayInClause(true, "sqlite3", "name", values)
	assert.NoError(t, err)
	assert.Equal(t, 1, len(args))
	assert.Equal(t, 1, strings.Count(queryTemplate, "?"))

	var results []TestModelString
	assert.NoError(t, ExactQueryStringArrayIn(db, "name", values).Order("id asc").Find(&results).Error)
	if assert.Len(t, results, 4) {
		assert.Equal(t, []string{"first", "second", "third", "fourth"}, []string{
			results[0].Name, results[1].Name, results[2].Name, results[3].Name,
		})
	}

	_, _, err = exactQueryStringArrayInClause(false, "mysql", "name", make([]string, 501))
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), "supports at most 500 values")
	}
}
