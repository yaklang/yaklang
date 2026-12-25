package bizhelper

import (
	"fmt"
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

func TestExactQueryStringArrayInChunked(t *testing.T) {
	db, err := gorm.Open("sqlite3", ":memory:")
	assert.NoError(t, err)
	defer db.Close()

	db.AutoMigrate(&TestModelString{})
	db.Create(&TestModelString{ID: 1, Name: "first"})
	db.Create(&TestModelString{ID: 2, Name: "second"})
	db.Create(&TestModelString{ID: 3, Name: "third"})

	values := make([]string, 1205)
	for i := range values {
		values[i] = fmt.Sprintf("missing-%d", i)
	}
	// 分别落在第一批、第二批和第三批，验证分批 IN 的边界。
	values[0], values[600], values[1200] = "first", "second", "third"

	var results []TestModelString
	ExactQueryStringArrayIn(db, "name", values).Order("id asc").Find(&results)
	assert.Len(t, results, 3)
	assert.Equal(t, "first", results[0].Name)
	assert.Equal(t, "third", results[2].Name)
}
