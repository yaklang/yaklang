package entityrepos

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	_ "github.com/yaklang/gorm/dialects/sqlite"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

func setupTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.AutoMigrate(&schema.EntityRepository{}, &schema.ERModelEntity{}, &schema.ERModelRelationship{}, &schema.VectorStoreCollection{}, &schema.VectorStoreDocument{}).Error)

	return db
}

func createMockData(t *testing.T, db *gorm.DB) *EntityRepository {
	t.Helper()
	return createTestGraph(t, db, "abcdef", [][2]string{
		{"a", "b"}, {"b", "c"}, {"c", "d"}, {"a", "e"}, {"e", "c"}, {"b", "f"}, {"f", "d"},
	})
}

func createTestGraph(t *testing.T, db *gorm.DB, vertices string, edges [][2]string) *EntityRepository {
	t.Helper()
	repo := &EntityRepository{db: db, info: &schema.EntityRepository{Uuid: uuid.NewString()}}
	for _, vertex := range vertices {
		id := string(vertex)
		require.NoError(t, db.Create(&schema.ERModelEntity{
			RepositoryUUID: repo.info.Uuid, EntityName: "Entity " + strings.ToUpper(id),
			Uuid: "entity-" + id, EntityType: "test",
		}).Error)
	}
	for _, edge := range edges {
		require.NoError(t, db.Create(&schema.ERModelRelationship{
			RepositoryUUID: repo.info.Uuid, SourceEntityIndex: "entity-" + edge[0], TargetEntityIndex: "entity-" + edge[1],
			RelationshipType: "relates_to", Uuid: "rel-" + edge[0] + "-" + edge[1],
		}).Error)
	}
	return repo
}

func TestYieldKHop_PathOptions(t *testing.T) {
	repo := createMockData(t, setupTestDB(t))
	collect := func(opts ...KHopQueryOption) []string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var paths []string
		for path := range repo.YieldKHop(ctx, opts...) {
			ids := path.GetRelatedEntityUUIDs()
			require.Len(t, ids, path.K+1)
			paths = append(paths, strings.Join(ids, "/"))
		}
		require.NoError(t, ctx.Err())
		return paths
	}
	twoHop := []string{
		"entity-a/entity-b/entity-c", "entity-a/entity-b/entity-f", "entity-a/entity-e/entity-c",
		"entity-b/entity-c/entity-d", "entity-b/entity-f/entity-d", "entity-e/entity-c/entity-d",
	}
	threeHop := []string{"entity-a/entity-b/entity-c/entity-d", "entity-a/entity-b/entity-f/entity-d", "entity-a/entity-e/entity-c/entity-d"}
	all := append(threeHop, twoHop...)
	require.ElementsMatch(t, all, collect())
	require.ElementsMatch(t, all, collect(WithKHopK(0)))
	require.ElementsMatch(t, all, collect(WithKHopK(-1)))
	require.ElementsMatch(t, all, collect(WithKHopKMin(1)))
	require.ElementsMatch(t, twoHop, collect(WithKHopK(2)))
	require.ElementsMatch(t, threeHop, collect(WithKHopK(3)))
	require.ElementsMatch(t, all, collect(WithKHopKMin(3)))
	require.Empty(t, collect(WithKHopK(100)))
	require.Empty(t, collect(WithKHopKMin(5)))
}

func TestYieldKHop_PathStructure(t *testing.T) {
	db := setupTestDB(t)
	repo := createMockData(t, db)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 获取一个2-hop路径
	var twoHopPath *KHopPath
	for path := range repo.YieldKHop(ctx, WithKHopK(2)) {
		require.Equal(t, 2, path.K)
		twoHopPath = path
	}

	require.NotNil(t, twoHopPath, "应该找到2-hop路径")

	// 验证路径结构
	current := twoHopPath.Hops
	entityCount := 0
	relationshipCount := 0
	var lastNode *HopBlock

	for current != nil {
		if current.Src != nil {
			entityCount++
		}
		if current.Relationship != nil {
			relationshipCount++
		}
		// 如果是终结节点且Dst不为nil，计算Dst
		if current.IsEnd && current.Dst != nil && current.Next == nil {
			entityCount++
		}
		lastNode = current
		current = current.Next
	}

	assert.Equal(t, 3, entityCount, "2-hop路径应该有3个实体")
	assert.Equal(t, 2, relationshipCount, "2-hop路径应该有2个关系")
	assert.NotNil(t, lastNode, "应该有最后一个节点")
	assert.True(t, lastNode.IsEnd, "路径末尾应该标记为结束")
}

func TestYieldKHop_EmptyRepository(t *testing.T) {
	db := setupTestDB(t)

	// 创建空的实体库
	repo := &EntityRepository{
		db: db,
		info: &schema.EntityRepository{
			Uuid: uuid.NewString(),
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 测试空库
	results := make([]*KHopPath, 0)
	for path := range repo.YieldKHop(ctx) {
		results = append(results, path)
	}

	assert.Equal(t, 0, len(results), "空库应该返回空结果")
}

func TestYieldKHop_Cancellation(t *testing.T) {
	repo := createMockData(t, setupTestDB(t))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	starts := make(chan string)
	defer close(starts)
	paths := repo.YieldKHopEx(ctx, starts, WithKHopK(2))
	deadline := time.After(5 * time.Second)
	select {
	case starts <- "entity-a":
	case <-deadline:
		t.Fatal("traversal did not accept the starting vertex")
	}
	select {
	case path := <-paths:
		require.NotNil(t, path)
	case <-deadline:
		t.Fatal("no path arrived before cancellation")
	}
	// Accepting the same start again means DFS has finished the first vertex.
	// The input stays open, so only cancellation can close the stream.
	select {
	case starts <- "entity-a":
	case <-deadline:
		t.Fatal("traversal did not return to its input")
	}
	cancel()
	for {
		select {
		case _, ok := <-paths:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("path stream did not close after cancellation")
		}
	}
}

func TestYieldKHop_SingleEntity(t *testing.T) {
	db := setupTestDB(t)

	// 创建只有一个实体的实体库
	repo := &EntityRepository{
		db: db,
		info: &schema.EntityRepository{
			Uuid: uuid.NewString(),
		},
	}

	// 只创建一个实体
	entity := &schema.ERModelEntity{
		RepositoryUUID: repo.info.Uuid,
		EntityName:     "Single Entity",
		Uuid:           "single-entity",
		EntityType:     "test",
	}
	result := db.Create(entity)
	require.NoError(t, result.Error)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	results := make([]*KHopPath, 0)
	for path := range repo.YieldKHop(ctx) {
		results = append(results, path)
	}

	assert.Equal(t, 0, len(results), "只有一个实体的图应该没有路径")
}

func TestYieldKHop_OnlyEntitiesNoRelationships(t *testing.T) {
	db := setupTestDB(t)

	// 创建只有实体的实体库（没有关系）
	repo := &EntityRepository{
		db: db,
		info: &schema.EntityRepository{
			Uuid: uuid.NewString(),
		},
	}

	// 创建多个实体但没有关系
	entities := []*schema.ERModelEntity{
		{
			RepositoryUUID: repo.info.Uuid,
			EntityName:     "Entity 1",
			Uuid:           "entity-1",
			EntityType:     "test",
		},
		{
			RepositoryUUID: repo.info.Uuid,
			EntityName:     "Entity 2",
			Uuid:           "entity-2",
			EntityType:     "test",
		},
		{
			RepositoryUUID: repo.info.Uuid,
			EntityName:     "Entity 3",
			Uuid:           "entity-3",
			EntityType:     "test",
		},
	}

	for _, entity := range entities {
		result := db.Create(entity)
		require.NoError(t, result.Error)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	results := make([]*KHopPath, 0)
	for path := range repo.YieldKHop(ctx) {
		results = append(results, path)
	}

	assert.Equal(t, 0, len(results), "没有关系的图应该没有路径")
}

func TestYieldKHop_SingleRelationship(t *testing.T) {
	db := setupTestDB(t)

	repo := &EntityRepository{
		db: db,
		info: &schema.EntityRepository{
			Uuid: uuid.NewString(),
		},
	}

	// 创建两个实体和一个关系
	entities := []*schema.ERModelEntity{
		{
			RepositoryUUID: repo.info.Uuid,
			EntityName:     "Entity A",
			Uuid:           "entity-a",
			EntityType:     "test",
		},
		{
			RepositoryUUID: repo.info.Uuid,
			EntityName:     "Entity B",
			Uuid:           "entity-b",
			EntityType:     "test",
		},
	}

	for _, entity := range entities {
		result := db.Create(entity)
		require.NoError(t, result.Error)
	}

	relationship := &schema.ERModelRelationship{
		RepositoryUUID:    repo.info.Uuid,
		SourceEntityIndex: "entity-a",
		TargetEntityIndex: "entity-b",
		RelationshipType:  "relates_to",
		Uuid:              "rel-a-b",
	}
	result := db.Create(relationship)
	require.NoError(t, result.Error)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	results := make([]*KHopPath, 0)
	for path := range repo.YieldKHop(ctx) {
		results = append(results, path)
	}

	// 单个关系构成1-hop路径，不应该被返回（因为KMin=2）
	assert.Equal(t, 0, len(results), "单个关系应该不产生路径（因为KMin=2）")
}

func TestYieldKHop_CircularGraph(t *testing.T) {
	repo := createTestGraph(t, setupTestDB(t), "abc", [][2]string{{"a", "b"}, {"b", "c"}, {"c", "a"}})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var paths []string
	for path := range repo.YieldKHop(ctx) {
		ids := path.GetRelatedEntityUUIDs()
		require.Equal(t, 2, path.K)
		paths = append(paths, strings.Join(ids, "/"))
	}
	require.NoError(t, ctx.Err())
	require.ElementsMatch(t, []string{"entity-a/entity-b/entity-c", "entity-b/entity-c/entity-a", "entity-c/entity-a/entity-b"}, paths)
}

func TestYieldKHop_SelfLoop(t *testing.T) {
	db := setupTestDB(t)

	repo := &EntityRepository{
		db: db,
		info: &schema.EntityRepository{
			Uuid: uuid.NewString(),
		},
	}

	// 创建自环结构
	entity := &schema.ERModelEntity{
		RepositoryUUID: repo.info.Uuid,
		EntityName:     "Self Loop Entity",
		Uuid:           "self-entity",
		EntityType:     "test",
	}
	result := db.Create(entity)
	require.NoError(t, result.Error)

	// 创建自环关系
	relationship := &schema.ERModelRelationship{
		RepositoryUUID:    repo.info.Uuid,
		SourceEntityIndex: "self-entity",
		TargetEntityIndex: "self-entity",
		RelationshipType:  "self_relates",
		Uuid:              "self-rel",
	}
	result = db.Create(relationship)
	require.NoError(t, result.Error)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	results := make([]*KHopPath, 0)
	for path := range repo.YieldKHop(ctx) {
		results = append(results, path)
	}

	// 自环不应该产生有效的多跳路径
	assert.Equal(t, 0, len(results), "自环不应该产生有效路径")
}

func TestYieldKHop_ResultConsistency(t *testing.T) {
	db := setupTestDB(t)
	repo := createMockData(t, db)

	ctx := context.Background()

	// 多次运行测试结果一致性
	var firstResults []*KHopPath
	for path := range repo.YieldKHop(ctx, WithKHopK(2)) {
		firstResults = append(firstResults, path)
	}

	// 第二次运行
	var secondResults []*KHopPath
	for path := range repo.YieldKHop(ctx, WithKHopK(2)) {
		secondResults = append(secondResults, path)
	}

	// 验证结果数量一致
	assert.Equal(t, len(firstResults), len(secondResults), "多次运行应该返回相同数量的结果")

	// 验证结果内容一致（通过路径字符串比较）
	firstPaths := make(map[string]bool)
	for _, path := range firstResults {
		firstPaths[path.String()] = true
	}

	secondPaths := make(map[string]bool)
	for _, path := range secondResults {
		secondPaths[path.String()] = true
	}

	assert.Equal(t, firstPaths, secondPaths, "多次运行应该返回相同的路径集合")
}

func TestYieldKHop_ExpiredDeadline(t *testing.T) {
	repo := &EntityRepository{}
	starts := make(chan string)
	defer close(starts)
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	select {
	case path, ok := <-repo.YieldKHopEx(ctx, starts):
		require.False(t, ok, "expired traversal returned a path: %v", path)
	case <-time.After(5 * time.Second):
		t.Fatal("expired traversal did not close")
	}
}

func TestYieldKHop_CompleteGraph(t *testing.T) {
	db := setupTestDB(t)

	repo := &EntityRepository{
		db: db,
		info: &schema.EntityRepository{
			Uuid: uuid.NewString(),
		},
	}

	// 创建完全图：每个实体都与其他所有实体相连
	entityCount := 5
	entities := make([]*schema.ERModelEntity, 0, entityCount)

	// 创建实体
	for i := 0; i < entityCount; i++ {
		entity := &schema.ERModelEntity{
			RepositoryUUID: repo.info.Uuid,
			EntityName:     fmt.Sprintf("Node %d", i),
			Uuid:           fmt.Sprintf("node-%d", i),
			EntityType:     "test",
		}
		entities = append(entities, entity)
		result := db.Create(entity)
		require.NoError(t, result.Error)
	}
	_ = entities // 使用 entities 避免未使用变量警告

	// 创建完全图的关系（每个节点与其他所有节点相连）
	relationships := make([]*schema.ERModelRelationship, 0)
	relCount := 0
	for i := 0; i < entityCount; i++ {
		for j := 0; j < entityCount; j++ {
			if i != j { // 不创建自环
				rel := &schema.ERModelRelationship{
					RepositoryUUID:    repo.info.Uuid,
					SourceEntityIndex: fmt.Sprintf("node-%d", i),
					TargetEntityIndex: fmt.Sprintf("node-%d", j),
					RelationshipType:  "connects_to",
					Uuid:              fmt.Sprintf("rel-%d-%d", i, j),
				}
				relationships = append(relationships, rel)
				relCount++
			}
		}
	}
	_ = relCount // 使用 relCount 避免未使用变量警告

	// 插入关系
	for _, rel := range relationships {
		result := db.Create(rel)
		require.NoError(t, result.Error)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	results := make([]*KHopPath, 0)
	for path := range repo.YieldKHop(ctx) {
		results = append(results, path)
	}

	t.Logf("Complete graph: %d nodes, %d relationships, found %d paths",
		entityCount, relCount, len(results))

	assert.Greater(t, len(results), 0, "完全图应该有大量路径")

	// 验证路径的多样性
	pathLengths := make(map[int]int)
	for _, path := range results {
		pathLengths[path.K]++
	}
	t.Logf("Path length distribution: %v", pathLengths)
}

func TestYieldKHop_SparseGraph(t *testing.T) {
	repo := createTestGraph(t, setupTestDB(t), "abcdefghij", [][2]string{{"a", "b"}, {"b", "c"}, {"f", "g"}})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var paths []string
	for path := range repo.YieldKHop(ctx) {
		paths = append(paths, strings.Join(path.GetRelatedEntityUUIDs(), "/"))
	}
	require.NoError(t, ctx.Err())
	require.Equal(t, []string{"entity-a/entity-b/entity-c"}, paths)
}

// 并发测试

func TestYieldKHop_ConcurrentAccess(t *testing.T) {
	repo := createMockData(t, setupTestDB(t))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	const readers = 3
	results := make(chan []string, readers)
	start := make(chan struct{})
	for i := 0; i < readers; i++ {
		go func() {
			<-start
			var paths []string
			for path := range repo.YieldKHop(ctx, WithKHopK(2)) {
				paths = append(paths, strings.Join(path.GetRelatedEntityUUIDs(), "/"))
			}
			results <- paths
		}()
	}
	close(start)
	first := <-results
	require.NotEmpty(t, first)
	for i := 1; i < readers; i++ {
		require.ElementsMatch(t, first, <-results)
	}
	require.NoError(t, ctx.Err())
}

func TestYieldKHop_PathQualityValidation(t *testing.T) {
	db := setupTestDB(t)
	repo := createMockData(t, db)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	results := make([]*KHopPath, 0)
	for path := range repo.YieldKHop(ctx) {
		results = append(results, path)
	}

	// 验证路径质量
	for _, path := range results {
		// 验证K值合理性
		assert.GreaterOrEqual(t, path.K, 2, "路径跳数应该>=2")

		// 验证路径结构完整性
		assert.NotNil(t, path.Hops, "路径的Hops不应该为nil")

		// 验证实体数量正确
		entityUUIDs := path.GetRelatedEntityUUIDs()
		expectedEntities := path.K + 1
		assert.Equal(t, expectedEntities, len(entityUUIDs),
			"K=%d的路径应该有%d个实体，实际有%d个", path.K, expectedEntities, len(entityUUIDs))

		// 验证实体UUID唯一性（同一个实体不应该在路径中出现多次）
		uuidSet := make(map[string]bool)
		for _, uuid := range entityUUIDs {
			assert.False(t, uuidSet[uuid], "路径中不应该有重复的实体UUID: %s", uuid)
			uuidSet[uuid] = true
		}

		// 验证路径字符串不为空
		pathStr := path.String()
		assert.NotEmpty(t, pathStr, "路径字符串不应该为空")
		assert.Contains(t, pathStr, "--[", "路径字符串应该包含关系信息")
	}
}

func TestYieldKHop_KHopLimit(t *testing.T) {
	db := setupTestDB(t)
	repo := createMockData(t, db)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	limit := 1
	results := make([]*KHopPath, 0)
	for path := range repo.YieldKHop(ctx, WithKHopLimit(limit)) {
		results = append(results, path)
	}

	t.Logf("KHopLimit test: collected %d paths (limit=%d)", len(results), limit)
	require.Len(t, results, limit)
}
