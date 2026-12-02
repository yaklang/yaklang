package yakit

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

func newSnippetTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.AutoMigrate(&schema.Snippets{}).Error)
	return db
}

// Create test custom code signing data
func createTestSnippets() *schema.Snippets {
	return &schema.Snippets{
		SnippetName:  uuid.NewString(),
		SnippetBody:  uuid.NewString(),
		SnippetDesc:  uuid.NewString(),
		SnippetState: "none",
		SnippetLevel: "none",
	}
}

func TestCreateSnippets(t *testing.T) {
	db := newSnippetTestDB(t)

	t.Run("Successfully create custom code signing", func(t *testing.T) {
		customCode := createTestSnippets()

		err := CreateSnippet(db, customCode)
		require.NoError(t, err)
		assert.NotZero(t, customCode.ID)
		assert.NotZero(t, customCode.CreatedAt)
		assert.NotZero(t, customCode.UpdatedAt)
	})

	t.Run("Creating custom code signing with duplicate name should fail", func(t *testing.T) {
		customCode1 := createTestSnippets()
		customCode2 := &schema.Snippets{
			SnippetName:  customCode1.SnippetName,
			SnippetBody:  uuid.NewString(),
			SnippetDesc:  "",
			SnippetState: "none",
		}

		// Create the first one first
		err := CreateSnippet(db, customCode1)
		require.NoError(t, err)

		// Try to create the second one with the same name
		err = CreateSnippet(db, customCode2)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "already exists")
	})

	t.Run("Creating custom code signing with empty name should fail", func(t *testing.T) {
		customCode := &schema.Snippets{
			SnippetName:  "",
			SnippetBody:  uuid.NewString(),
			SnippetDesc:  "",
			SnippetState: "none",
		}

		err := CreateSnippet(db, customCode)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cannot be empty")
	})
}

func TestGetSnippetsByName(t *testing.T) {
	db := newSnippetTestDB(t)

	t.Run("Successfully get custom code signing by name", func(t *testing.T) {
		// Create one first
		customCode := createTestSnippets()

		err := CreateSnippet(db, customCode)
		require.NoError(t, err)

		// Get by name
		retrieved, err := GetSnippetsByName(db, customCode.SnippetName)
		require.NoError(t, err)
		assert.NotNil(t, retrieved)
		assert.Equal(t, customCode.SnippetName, retrieved.SnippetName)
		assert.Equal(t, customCode.SnippetBody, retrieved.SnippetBody)
	})

	t.Run("Getting non-existent name should fail", func(t *testing.T) {
		retrieved, err := GetSnippetsByName(db, uuid.NewString())
		require.Error(t, err)
		assert.Nil(t, retrieved)
		assert.Contains(t, err.Error(), "not found")
	})

	t.Run("Passing empty name should fail", func(t *testing.T) {
		retrieved, err := GetSnippetsByName(db, "")
		require.Error(t, err)
		assert.Nil(t, retrieved)
		assert.Contains(t, err.Error(), "cannot be empty")
	})
}

func TestUpdateSnippets(t *testing.T) {
	db := newSnippetTestDB(t)

	t.Run("Successfully update custom code signing", func(t *testing.T) {
		// Create one first
		customCode := createTestSnippets()
		err := CreateSnippet(db, customCode)
		require.NoError(t, err)

		// Update data
		customCode.SnippetBody = uuid.NewString()
		err = UpdateSnippet(db, customCode.SnippetName, customCode)
		require.NoError(t, err)

		// Verify update
		retrieved, err := GetSnippetsByName(db, customCode.SnippetName)
		require.NoError(t, err)
		assert.Equal(t, customCode.SnippetBody, retrieved.SnippetBody)
	})

	t.Run("Updating non-existent record should fail", func(t *testing.T) {
		customCode := createTestSnippets()
		err := UpdateSnippet(db, customCode.SnippetName, customCode)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "not found")
	})
}

func TestSnippetListingAndPagination(t *testing.T) {
	db := newSnippetTestDB(t)
	all, err := GetAllSnippetss(db)
	require.NoError(t, err)
	require.Empty(t, all)
	names := []string{"first", "second", "third"}
	for _, name := range names {
		require.NoError(t, CreateSnippet(db, &schema.Snippets{SnippetName: name, SnippetBody: name}))
	}
	listNames := func(rows []schema.Snippets) []string {
		var found []string
		for _, row := range rows {
			found = append(found, row.SnippetName)
		}
		return found
	}
	all, err = GetAllSnippetss(db)
	require.NoError(t, err)
	require.ElementsMatch(t, names, listNames(all))
	var paged []string
	for i, wantCount := range []int{2, 1, 0} {
		rows, total, err := GetSnippetssWithPagination(db, i+1, 2)
		require.NoError(t, err)
		require.EqualValues(t, 3, total)
		require.Len(t, rows, wantCount)
		paged = append(paged, listNames(rows)...)
	}
	require.ElementsMatch(t, names, paged)
	defaults, _, err := GetSnippetssWithPagination(db, 0, 0)
	require.NoError(t, err)
	require.ElementsMatch(t, names, listNames(defaults))
	_, _, err = GetSnippetssWithPagination(nil, 1, 2)
	require.Error(t, err)
}
