package knowledgegraph

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/ai/rag/vectorstore"
	"github.com/yaklang/yaklang/common/utils"
)

func TestEntityCreation(t *testing.T) {
	// 测试实体创建
	entity := NewEntity("test_001", "测试实体", EntityTypeTechnology, "这是一个测试实体")

	if entity.ID != "test_001" {
		t.Errorf("Expected ID 'test_001', got '%s'", entity.ID)
	}

	if entity.Name != "测试实体" {
		t.Errorf("Expected name '测试实体', got '%s'", entity.Name)
	}

	if entity.Type != EntityTypeTechnology {
		t.Errorf("Expected type '%s', got '%s'", EntityTypeTechnology, entity.Type)
	}

	// 测试添加别名和标签
	entity.AddAlias("Test Entity")
	entity.AddTag("测试")
	entity.SetProperty("version", "1.0")

	if len(entity.Aliases) != 1 || entity.Aliases[0] != "Test Entity" {
		t.Errorf("Expected alias 'Test Entity', got %v", entity.Aliases)
	}

	if len(entity.Tags) != 1 || entity.Tags[0] != "测试" {
		t.Errorf("Expected tag '测试', got %v", entity.Tags)
	}

	if version, ok := entity.Properties["version"]; !ok || version != "1.0" {
		t.Errorf("Expected property version '1.0', got %v", version)
	}
}

func TestEntityToRAGDocument(t *testing.T) {
	entity := NewEntity("doc_test", "文档测试实体", EntityTypeConcept, "用于测试文档转换的实体")
	entity.AddAlias("Doc Test")
	entity.AddTag("文档")
	entity.SetProperty("test_prop", "test_value")

	doc := entity.ToRAGDocument()

	if doc.ID != entity.ID {
		t.Errorf("Expected document ID '%s', got '%s'", entity.ID, doc.ID)
	}

	// 验证内容包含关键信息
	content := doc.Content
	if !containsAll(content, []string{"实体名称: 文档测试实体", "实体类型: concept", "描述: 用于测试文档转换的实体"}) {
		t.Errorf("Document content missing expected information: %s", content)
	}

	// 验证元数据
	if entityID, ok := doc.Metadata["entity_id"]; !ok || entityID != entity.ID {
		t.Errorf("Expected metadata entity_id '%s', got %v", entity.ID, entityID)
	}

	if entityType, ok := doc.Metadata["entity_type"]; !ok || entityType != string(entity.Type) {
		t.Errorf("Expected metadata entity_type '%s', got %v", entity.Type, entityType)
	}
}

func TestMockDataCreation(t *testing.T) {
	// 测试mock实体创建
	entities := CreateMockEntities()
	if len(entities) == 0 {
		t.Error("CreateMockEntities returned no entities")
	}

	t.Logf("Created %d mock entities", len(entities))

	// 验证实体类型分布
	typeCount := make(map[EntityType]int)
	for _, entity := range entities {
		typeCount[entity.Type]++

		// 验证基本字段
		if entity.ID == "" || entity.Name == "" || entity.Description == "" {
			t.Errorf("Entity %s has empty required fields", entity.ID)
		}
	}

	t.Logf("Entity type distribution: %v", typeCount)
}

func TestRandomEntityGeneration(t *testing.T) {
	count := 10
	entities := GenerateRandomEntities(count)

	if len(entities) != count {
		t.Errorf("Expected %d random entities, got %d", count, len(entities))
	}

	// 验证随机实体的基本属性
	for i, entity := range entities {
		expectedID := "random_" + utils.InterfaceToString(i)
		if entity.ID != expectedID {
			t.Errorf("Expected entity ID '%s', got '%s'", expectedID, entity.ID)
		}

		if entity.Properties["test_id"] != i {
			t.Errorf("Expected test_id %d, got %v", i, entity.Properties["test_id"])
		}

		if generated, ok := entity.Properties["generated"].(bool); !ok || !generated {
			t.Errorf("Expected generated property to be true for entity %s", entity.ID)
		}
	}
}

func TestEntityCollection(t *testing.T) {
	// Exercise the real collection and index with the existing local embedding
	// fixture. This serial test must not depend on the public embedding service.
	previousMockMode := vectorstore.IsMockMode
	vectorstore.IsMockMode = true
	t.Cleanup(func() { vectorstore.IsMockMode = previousMockMode })
	db, err := utils.CreateTempTestDatabaseInMemory()
	if err != nil || db == nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	collectionName := "test_entity_collection_" + utils.RandStringBytes(8)

	// 创建实体集合
	entityCollection, err := NewEntityCollection(db, collectionName)
	if err != nil {
		t.Fatalf("create entity collection: %v", err)
	}

	t.Cleanup(func() {
		if err := vectorstore.DeleteCollection(db, collectionName); err != nil {
			t.Errorf("delete test collection: %v", err)
		}
	})

	testEntities := []*Entity{
		NewEntity("test_import_1", "Docker容器技术", EntityTypeTechnology, "开源的容器化平台，用于应用打包和部署"),
		NewEntity("test_import_2", "SQL注入漏洞", EntityTypeVulnerability, "Web应用中常见的安全漏洞类型"),
		NewEntity("test_import_3", "机器学习概念", EntityTypeConcept, "人工智能的重要分支领域"),
	}

	require.NoError(t, entityCollection.AddEntities(testEntities...))
	results, err := entityCollection.SearchEntities("容器技术", 5)
	require.NoError(t, err)
	var ids []string
	for _, entity := range results {
		ids = append(ids, entity.ID)
	}
	require.ElementsMatch(t, []string{"test_import_1", "test_import_2", "test_import_3"}, ids)
	tech, err := entityCollection.SearchEntitiesByType(EntityTypeTechnology, "容器", 5)
	require.NoError(t, err)
	require.Len(t, tech, 1)
	require.Equal(t, "test_import_1", tech[0].ID)
	require.Equal(t, EntityTypeTechnology, tech[0].Type)
	entity, err := entityCollection.GetEntity("test_import_1")
	require.NoError(t, err)
	require.Equal(t, "Docker容器技术", entity.Name)
	count, err := entityCollection.CountEntities()
	require.NoError(t, err)
	require.EqualValues(t, len(testEntities), count)
}

// 辅助函数：检查字符串是否包含所有指定的子串
func containsAll(text string, substrings []string) bool {
	for _, substr := range substrings {
		if !strings.Contains(text, substr) {
			return false
		}
	}
	return true
}
