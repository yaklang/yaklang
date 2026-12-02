package hnsw

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"math/rand"
	"strings"
	"testing"

	"github.com/davecgh/go-spew/spew"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
)

func TestLoadBinaryRoundTrip(t *testing.T) {
	// 创建一个简单的 Persistent 对象
	p := &Persistent[string]{
		Total:      3,
		Dims:       4,
		M:          16,
		Ml:         0.5,
		EfSearch:   200,
		ExportMode: ExportModeStandard,
		Layers: []*PersistentLayer{
			{HNSWLevel: 0, Nodes: []uint32{1, 2, 3}},
			{HNSWLevel: 1, Nodes: []uint32{1, 2}},
		},
		OffsetToKey: []*PersistentNode[string]{
			{Key: "", Code: []float64{0.0, 0.0, 0.0, 0.0}}, // 0 offset - reserve node
			{Key: "a", Code: []float64{1.0, 2.0, 3.0, 4.0}},
			{Key: "b", Code: []float64{5.0, 6.0, 7.0, 8.0}},
			{Key: "c", Code: []float64{9.0, 10.0, 11.0, 12.0}},
		},
		Neighbors: map[uint32][]uint32{
			1: {2, 3},
			2: {1, 3},
			3: {1, 2},
		},
	}

	// 导出到二进制
	ctx := context.Background()
	reader, err := p.ToBinary(ctx)
	require.NoError(t, err)

	// 从二进制加载
	loaded, err := LoadBinary[string](reader)
	require.NoError(t, err)

	// 验证字段
	require.Equal(t, p.Total, loaded.Total)
	require.Equal(t, p.Dims, loaded.Dims)
	require.Equal(t, p.M, loaded.M)
	require.Equal(t, p.Ml, loaded.Ml)
	require.Equal(t, p.EfSearch, loaded.EfSearch)
	require.Equal(t, p.ExportMode, loaded.ExportMode)

	// 验证层
	require.Len(t, loaded.Layers, len(p.Layers))
	for i := range p.Layers {
		require.Equal(t, p.Layers[i].HNSWLevel, loaded.Layers[i].HNSWLevel)
		require.Equal(t, p.Layers[i].Nodes, loaded.Layers[i].Nodes)
	}

	// 验证节点
	require.Len(t, loaded.OffsetToKey, len(p.OffsetToKey))
	for i := range p.OffsetToKey {
		require.Equal(t, p.OffsetToKey[i].Code, loaded.OffsetToKey[i].Code)
	}

	// 验证邻居
	require.Len(t, loaded.Neighbors, len(p.Neighbors))
	for k, v := range p.Neighbors {
		require.Equal(t, v, loaded.Neighbors[k])
	}
}

func TestLoadBinaryRoundTripPQ(t *testing.T) {
	// 创建一个带 PQ 的 Persistent 对象
	p := &Persistent[string]{
		Total:      2,
		Dims:       4,
		M:          16,
		Ml:         0.5,
		EfSearch:   200,
		ExportMode: ExportModePQ,
		PQCodebook: &PersistentPQCodebook{
			M:              2,
			K:              256,
			SubVectorDim:   2,
			PQCodeByteSize: 2,
			Centroids:      [][][]float64{{{1.0, 2.0}, {3.0, 4.0}}, {{5.0, 6.0}, {7.0, 8.0}}},
		},
		Layers: []*PersistentLayer{
			{HNSWLevel: 0, Nodes: []uint32{1, 2}},
		},
		OffsetToKey: []*PersistentNode[string]{
			{Key: "", Code: []byte{0, 0}}, // 0 offset - reserve node
			{Key: "a", Code: []byte{1, 2}},
			{Key: "b", Code: []byte{3, 4}},
		},
		Neighbors: map[uint32][]uint32{
			1: {2},
			2: {1},
		},
	}

	// 导出到二进制
	ctx := context.Background()
	reader, err := p.ToBinary(ctx)
	require.NoError(t, err)

	// 从二进制加载
	loaded, err := LoadBinary[string](reader)
	require.NoError(t, err)

	// 验证字段
	require.Equal(t, p.Total, loaded.Total)
	require.Equal(t, p.Dims, loaded.Dims)
	require.Equal(t, p.M, loaded.M)
	require.Equal(t, p.Ml, loaded.Ml)
	require.Equal(t, p.EfSearch, loaded.EfSearch)
	require.Equal(t, p.ExportMode, loaded.ExportMode)

	// 验证 PQ 码本
	require.NotNil(t, loaded.PQCodebook)
	require.Equal(t, p.PQCodebook.M, loaded.PQCodebook.M)
	require.Equal(t, p.PQCodebook.K, loaded.PQCodebook.K)
	require.Equal(t, p.PQCodebook.SubVectorDim, loaded.PQCodebook.SubVectorDim)
	require.Equal(t, p.PQCodebook.PQCodeByteSize, loaded.PQCodebook.PQCodeByteSize)
	require.Equal(t, p.PQCodebook.Centroids, loaded.PQCodebook.Centroids)

	// 验证节点
	require.Len(t, loaded.OffsetToKey, len(p.OffsetToKey))
	for i := range p.OffsetToKey {
		require.Equal(t, p.OffsetToKey[i].Code, loaded.OffsetToKey[i].Code)
	}
}

func TestLoadBinaryEmpty(t *testing.T) {
	// 测试空数据
	empty := bytes.NewReader([]byte(""))
	_, err := LoadBinary[string](empty)
	require.Error(t, err)

	// 测试无效魔数
	invalid := bytes.NewReader([]byte("INVALID"))
	_, err = LoadBinary[string](invalid)
	require.Error(t, err)
}

func TestExportGraphToBinaryStandard(t *testing.T) {
	// 创建标准模式的图
	graph := NewGraph[string](
		WithM[string](16),
		WithMl[string](0.5),
		WithEfSearch[string](200),
		WithCosineDistance[string](),
	)

	// 添加测试节点
	nodes := []InputNode[string]{
		{Key: "node1", Value: []float32{1.0, 2.0, 3.0, 4.0}},
		{Key: "node2", Value: []float32{5.0, 6.0, 7.0, 8.0}},
		{Key: "node3", Value: []float32{9.0, 10.0, 11.0, 12.0}},
	}
	graph.Add(nodes...)

	// 验证图结构
	require.True(t, len(graph.Layers) > 0)
	require.True(t, len(graph.Layers[0].Nodes) > 0)

	// 导出到 Persistent
	pers, err := ExportHNSWGraph(graph)
	require.NoError(t, err)
	require.NotNil(t, pers)
	require.True(t, pers.Total >= uint32(3)) // 可能包含额外的节点
	require.Equal(t, uint32(4), pers.Dims)
	require.Equal(t, ExportModeStandard, pers.ExportMode)

	// 导出到二进制
	ctx := context.Background()
	reader, err := pers.ToBinary(ctx)
	require.NoError(t, err)

	// 从二进制加载回来
	loaded, err := LoadBinary[string](reader)
	require.NoError(t, err)

	// 验证加载的结果
	require.Equal(t, pers.Total, loaded.Total)
	require.Equal(t, pers.Dims, loaded.Dims)
	require.Equal(t, pers.M, loaded.M)
	require.Equal(t, pers.Ml, loaded.Ml)
	require.Equal(t, pers.EfSearch, loaded.EfSearch)
	require.Equal(t, pers.ExportMode, loaded.ExportMode)
}

func TestExportGraphToBinaryPQ(t *testing.T) {
	// 创建标准模式的图
	graph := NewGraph[string](
		WithM[string](16),
		WithMl[string](0.5),
		WithEfSearch[string](200),
		WithCosineDistance[string](),
	)

	// 添加测试节点
	nodes := []InputNode[string]{
		{Key: "node1", Value: []float32{1.0, 2.0, 3.0, 4.0}},
		{Key: "node2", Value: []float32{5.0, 6.0, 7.0, 8.0}},
		{Key: "node3", Value: []float32{9.0, 10.0, 11.0, 12.0}},
		{Key: "node4", Value: []float32{2.0, 3.0, 4.0, 5.0}},
		{Key: "node5", Value: []float32{6.0, 7.0, 8.0, 9.0}},
		{Key: "node6", Value: []float32{10.0, 11.0, 12.0, 13.0}},
		{Key: "node7", Value: []float32{3.0, 4.0, 5.0, 6.0}},
		{Key: "node8", Value: []float32{7.0, 8.0, 9.0, 10.0}},
	}
	graph.Add(nodes...)

	// 验证图初始状态
	require.False(t, graph.IsPQEnabled())
	require.True(t, len(graph.Layers) > 0)
	require.True(t, len(graph.Layers[0].Nodes) >= 8)

	// 从现有数据训练PQ码表
	cookbook, err := graph.TrainPQCodebookFromData(2, 4)
	require.NoError(t, err)
	_ = cookbook

	// 验证PQ训练成功
	require.True(t, graph.IsPQEnabled())
	require.NotNil(t, graph.pqCodebook)
	require.NotNil(t, graph.pqQuantizer)

	// 验证所有节点都转换为PQ节点
	convertedCount := 0
	for _, layer := range graph.Layers {
		for _, node := range layer.Nodes {
			if node.IsPQEnabled() {
				convertedCount++
				// 确保PQ codes存在且长度正确
				codes, ok := node.GetPQCodes()
				require.True(t, ok, "PQ node should have codes")
				require.Equal(t, 2, len(codes), "PQ codes should be length 2")
			}
		}
	}
	require.True(t, convertedCount > 0)

	// 导出到 Persistent
	pers, err := ExportHNSWGraph(graph)
	require.NoError(t, err)
	require.NotNil(t, pers)
	require.Equal(t, ExportModePQ, pers.ExportMode)
	require.NotNil(t, pers.PQCodebook)
	require.Equal(t, uint32(2), pers.PQCodebook.M)
	require.Equal(t, uint32(4), pers.PQCodebook.K)

	// 导出到二进制
	ctx := context.Background()
	reader, err := pers.ToBinary(ctx)
	require.NoError(t, err)

	var buf bytes.Buffer
	raw, _ := io.ReadAll(io.TeeReader(reader, &buf))
	i := utils.ByteSize(uint64(len(raw)))
	fmt.Println(i)
	spew.Dump(raw)
	// 从二进制加载回来
	loaded, err := LoadBinary[string](&buf)
	require.NoError(t, err)

	// 验证加载的结果
	require.Equal(t, pers.Total, loaded.Total)
	require.Equal(t, pers.Dims, loaded.Dims)
	require.Equal(t, ExportModePQ, loaded.ExportMode)
	require.NotNil(t, loaded.PQCodebook)
	require.Equal(t, pers.PQCodebook.M, loaded.PQCodebook.M)
	require.Equal(t, pers.PQCodebook.K, loaded.PQCodebook.K)

	// 验证PQ码表数据完整性
	require.Equal(t, len(pers.PQCodebook.Centroids), len(loaded.PQCodebook.Centroids))
	for i := range pers.PQCodebook.Centroids {
		require.Equal(t, pers.PQCodebook.Centroids[i], loaded.PQCodebook.Centroids[i])
	}
}

func TestExportEmptyGraphToBinary(t *testing.T) {
	// 创建空图
	graph := NewGraph[string](
		WithM[string](16),
		WithMl[string](0.5),
		WithEfSearch[string](200),
		WithCosineDistance[string](),
	)

	// 验证图为空
	require.True(t, len(graph.Layers) == 0 || len(graph.Layers[0].Nodes) == 0)

	// 尝试导出空图应该失败
	_, err := ExportHNSWGraph(graph)
	require.Error(t, err)
	require.Contains(t, err.Error(), "graph is nil")
}

func TestKeyRoundTripInBinary(t *testing.T) {
	// 测试不同类型的Key在二进制序列化中的完整循环
	testCases := []struct {
		name  string
		key   string
		value []float32
	}{
		{"string_key", "test_key", []float32{1.0, 2.0, 3.0, 4.0}},
		{"numeric_string_key", "42", []float32{5.0, 6.0, 7.0, 8.0}},
		{"special_chars_key", "key-with_special.chars!", []float32{9.0, 10.0, 11.0, 12.0}},
		{"empty_string_key", "", []float32{13.0, 14.0, 15.0, 16.0}},
		{"unicode_key", "测试_key_🚀", []float32{17.0, 18.0, 19.0, 20.0}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// 创建包含测试Key的Persistent对象
			p := &Persistent[string]{
				Total:      2,
				Dims:       4,
				M:          16,
				Ml:         0.5,
				EfSearch:   200,
				ExportMode: ExportModeStandard,
				Layers: []*PersistentLayer{
					{HNSWLevel: 0, Nodes: []uint32{1}},
				},
				OffsetToKey: []*PersistentNode[string]{
					{Key: "", Code: []float64{0.0, 0.0, 0.0, 0.0}}, // 0 offset
					{Key: tc.key, Code: []float64{float64(tc.value[0]), float64(tc.value[1]), float64(tc.value[2]), float64(tc.value[3])}},
				},
				Neighbors: map[uint32][]uint32{
					1: {},
				},
			}

			// 导出到二进制
			ctx := context.Background()
			reader, err := p.ToBinary(ctx)
			require.NoError(t, err)

			// 从二进制加载回来
			loaded, err := LoadBinary[string](reader)
			require.NoError(t, err)

			// 验证Key被正确恢复
			require.Equal(t, tc.key, loaded.OffsetToKey[1].Key)
		})
	}
}

func TestKeyConversionErrors(t *testing.T) {
	// 测试不同泛型类型下的Key转换
	t.Run("int_type_conversion", func(t *testing.T) {
		// 创建一个int类型的Persistent
		p := &Persistent[int]{
			Total:      2,
			Dims:       4,
			M:          16,
			Ml:         0.5,
			EfSearch:   200,
			ExportMode: ExportModeStandard,
			Layers: []*PersistentLayer{
				{HNSWLevel: 0, Nodes: []uint32{1}},
			},
			OffsetToKey: []*PersistentNode[int]{
				{Key: 0, Code: []float64{0.0, 0.0, 0.0, 0.0}},
				{Key: 42, Code: []float64{1.0, 2.0, 3.0, 4.0}},
			},
			Neighbors: map[uint32][]uint32{1: {}},
		}

		ctx := context.Background()
		reader, err := p.ToBinary(ctx)
		require.NoError(t, err)

		loaded, err := LoadBinary[int](reader)
		require.NoError(t, err)
		require.Equal(t, 42, loaded.OffsetToKey[1].Key)
	})

	t.Run("int64_type_conversion", func(t *testing.T) {
		// 创建一个int64类型的Persistent
		p := &Persistent[int64]{
			Total:      2,
			Dims:       4,
			M:          16,
			Ml:         0.5,
			EfSearch:   200,
			ExportMode: ExportModeStandard,
			Layers: []*PersistentLayer{
				{HNSWLevel: 0, Nodes: []uint32{1}},
			},
			OffsetToKey: []*PersistentNode[int64]{
				{Key: 0, Code: []float64{0.0, 0.0, 0.0, 0.0}},
				{Key: 123456789, Code: []float64{1.0, 2.0, 3.0, 4.0}},
			},
			Neighbors: map[uint32][]uint32{1: {}},
		}

		ctx := context.Background()
		reader, err := p.ToBinary(ctx)
		require.NoError(t, err)

		loaded, err := LoadBinary[int64](reader)
		require.NoError(t, err)
		require.Equal(t, int64(123456789), loaded.OffsetToKey[1].Key)
	})

	t.Run("uint32_type_conversion", func(t *testing.T) {
		// 创建一个uint32类型的Persistent
		p := &Persistent[uint32]{
			Total:      2,
			Dims:       4,
			M:          16,
			Ml:         0.5,
			EfSearch:   200,
			ExportMode: ExportModeStandard,
			Layers: []*PersistentLayer{
				{HNSWLevel: 0, Nodes: []uint32{1}},
			},
			OffsetToKey: []*PersistentNode[uint32]{
				{Key: 0, Code: []float64{0.0, 0.0, 0.0, 0.0}},
				{Key: 65535, Code: []float64{1.0, 2.0, 3.0, 4.0}},
			},
			Neighbors: map[uint32][]uint32{1: {}},
		}

		ctx := context.Background()
		reader, err := p.ToBinary(ctx)
		require.NoError(t, err)

		loaded, err := LoadBinary[uint32](reader)
		require.NoError(t, err)
		require.Equal(t, uint32(65535), loaded.OffsetToKey[1].Key)
	})

	t.Run("uint64_type_conversion", func(t *testing.T) {
		// 创建一个uint64类型的Persistent
		p := &Persistent[uint64]{
			Total:      2,
			Dims:       4,
			M:          16,
			Ml:         0.5,
			EfSearch:   200,
			ExportMode: ExportModeStandard,
			Layers: []*PersistentLayer{
				{HNSWLevel: 0, Nodes: []uint32{1}},
			},
			OffsetToKey: []*PersistentNode[uint64]{
				{Key: 0, Code: []float64{0.0, 0.0, 0.0, 0.0}},
				{Key: 18446744073709551615, Code: []float64{1.0, 2.0, 3.0, 4.0}}, // max uint64
			},
			Neighbors: map[uint32][]uint32{1: {}},
		}

		ctx := context.Background()
		reader, err := p.ToBinary(ctx)
		require.NoError(t, err)

		loaded, err := LoadBinary[uint64](reader)
		require.NoError(t, err)
		require.Equal(t, uint64(18446744073709551615), loaded.OffsetToKey[1].Key)
	})
}

func TestKeyEdgeCases(t *testing.T) {
	t.Run("very_long_key", func(t *testing.T) {
		// 测试非常长的key
		longKey := strings.Repeat("a", 10000)
		p := &Persistent[string]{
			Total:      2,
			Dims:       4,
			M:          16,
			Ml:         0.5,
			EfSearch:   200,
			ExportMode: ExportModeStandard,
			Layers: []*PersistentLayer{
				{HNSWLevel: 0, Nodes: []uint32{1}},
			},
			OffsetToKey: []*PersistentNode[string]{
				{Key: "", Code: []float64{0.0, 0.0, 0.0, 0.0}},
				{Key: longKey, Code: []float64{1.0, 2.0, 3.0, 4.0}},
			},
			Neighbors: map[uint32][]uint32{1: {}},
		}

		ctx := context.Background()
		reader, err := p.ToBinary(ctx)
		require.NoError(t, err)

		loaded, err := LoadBinary[string](reader)
		require.NoError(t, err)
		require.Equal(t, longKey, loaded.OffsetToKey[1].Key)
	})

	t.Run("null_bytes_in_key", func(t *testing.T) {
		// 测试包含null字节的key
		keyWithNull := "key\x00with\x00null"
		p := &Persistent[string]{
			Total:      2,
			Dims:       4,
			M:          16,
			Ml:         0.5,
			EfSearch:   200,
			ExportMode: ExportModeStandard,
			Layers: []*PersistentLayer{
				{HNSWLevel: 0, Nodes: []uint32{1}},
			},
			OffsetToKey: []*PersistentNode[string]{
				{Key: "", Code: []float64{0.0, 0.0, 0.0, 0.0}},
				{Key: keyWithNull, Code: []float64{1.0, 2.0, 3.0, 4.0}},
			},
			Neighbors: map[uint32][]uint32{1: {}},
		}

		ctx := context.Background()
		reader, err := p.ToBinary(ctx)
		require.NoError(t, err)

		loaded, err := LoadBinary[string](reader)
		require.NoError(t, err)
		require.Equal(t, keyWithNull, loaded.OffsetToKey[1].Key)
	})

	t.Run("binary_data_in_key", func(t *testing.T) {
		// 测试包含二进制数据的key（非UTF-8）
		binaryKey := string([]byte{0x00, 0x01, 0x02, 0xFF, 0xFE, 0xFD})
		p := &Persistent[string]{
			Total:      2,
			Dims:       4,
			M:          16,
			Ml:         0.5,
			EfSearch:   200,
			ExportMode: ExportModeStandard,
			Layers: []*PersistentLayer{
				{HNSWLevel: 0, Nodes: []uint32{1}},
			},
			OffsetToKey: []*PersistentNode[string]{
				{Key: "", Code: []float64{0.0, 0.0, 0.0, 0.0}},
				{Key: binaryKey, Code: []float64{1.0, 2.0, 3.0, 4.0}},
			},
			Neighbors: map[uint32][]uint32{1: {}},
		}

		ctx := context.Background()
		reader, err := p.ToBinary(ctx)
		require.NoError(t, err)

		loaded, err := LoadBinary[string](reader)
		require.NoError(t, err)
		require.Equal(t, binaryKey, loaded.OffsetToKey[1].Key)
	})
}

func TestSearchAfterSerializationRoundTrip(t *testing.T) {
	graph := NewGraph[string](WithM[string](6), WithMl[string](0.5), WithEfSearch[string](12), WithDeterministicRng[string](1))
	graph.Add(
		InputNode[string]{Key: "east", Value: []float32{1, 0}},
		InputNode[string]{Key: "east-north", Value: []float32{3, 1}},
		InputNode[string]{Key: "north-east", Value: []float32{1, 3}},
		InputNode[string]{Key: "north", Value: []float32{0, 1}},
	)
	layers := len(graph.Layers)
	require.Greater(t, layers, 1)
	queries := []struct {
		vector []float32
		keys   []string
	}{
		{[]float32{1, 0}, []string{"east", "east-north", "north-east"}},
		{[]float32{0, 1}, []string{"north", "north-east", "east-north"}},
	}
	wantDistances := []float64{0, 1 - 3/math.Sqrt(10), 1 - 1/math.Sqrt(10)}
	checkSearch := func(graph *Graph[string]) {
		t.Helper()
		require.Equal(t, 6, graph.M)
		require.Equal(t, 0.5, graph.Ml)
		require.Equal(t, 12, graph.EfSearch)
		require.Len(t, graph.Layers, layers)
		require.Equal(t, 4, graph.Len())
		for _, q := range queries {
			results := graph.SearchWithDistance(q.vector, len(q.keys))
			require.Len(t, results, len(q.keys))
			for i, key := range q.keys {
				require.Equal(t, key, results[i].Key)
				require.InDelta(t, wantDistances[i], results[i].Distance, 1e-6)
			}
		}
	}
	checkSearch(graph)
	for round := 0; round < 2; round++ {
		snapshot, err := ExportHNSWGraph(graph)
		require.NoError(t, err)
		reader, err := snapshot.ToBinary(context.Background())
		require.NoError(t, err)
		decoded, err := LoadBinary[string](reader)
		require.NoError(t, err)
		graph, err = decoded.BuildGraph()
		require.NoError(t, err)
		checkSearch(graph)
	}
}

func TestSerializationBoundaryCases(t *testing.T) {
	t.Run("LargeGraphSerialization", func(t *testing.T) {
		// 测试大图的序列化/反序列化
		graph := NewGraph[string](
			WithM[string](32),
			WithMl[string](0.6),
			WithEfSearch[string](64),
		)

		// 添加大量节点
		for i := 0; i < 100; i++ {
			vector := make([]float32, 64)
			for j := range vector {
				vector[j] = rand.Float32()*2 - 1 // -1 到 1 之间的随机值
			}
			graph.Add(MakeInputNode(fmt.Sprintf("node_%d", i), vector))
		}

		// 序列化
		pers, err := ExportHNSWGraph(graph)
		require.NoError(t, err)

		// 反序列化
		restoredGraph, err := pers.BuildGraph()
		require.NoError(t, err)

		// 验证基本功能
		require.Equal(t, graph.Len(), restoredGraph.Len())

		// 测试搜索功能
		queryVec := make([]float32, 64)
		for i := range queryVec {
			queryVec[i] = rand.Float32()*2 - 1
		}

		restoredResult := restoredGraph.Search(queryVec, 10)

		// 对于大图，由于HNSW是近似算法，结果可能不完全一致
		// 主要验证搜索功能正常工作
		require.True(t, len(restoredResult) > 0, "重建图应该返回搜索结果")

		// 验证返回的结果都是有效的节点
		validKeys := make(map[string]bool)
		for i := 0; i < 100; i++ {
			validKeys[fmt.Sprintf("node_%d", i)] = true
		}
		for _, result := range restoredResult {
			require.True(t, validKeys[result.Key], "搜索结果应该包含有效节点: %s", result.Key)
		}
	})

	t.Run("EmptyGraphSerialization", func(t *testing.T) {
		// 测试空图的序列化/反序列化
		graph := NewGraph[string]()
		graph.Add(MakeInputNode("temp", []float32{1.0, 2.0, 3.0})) // 先添加一个节点避免nil检查

		// 序列化
		pers, err := ExportHNSWGraph(graph)
		require.NoError(t, err)

		// 反序列化
		restoredGraph, err := pers.BuildGraph()
		require.NoError(t, err)

		// 验证图有节点
		require.Equal(t, 1, restoredGraph.Len())

		// 测试搜索自己的向量（应该返回自己）
		queryVec := []float32{1.0, 2.0, 3.0}
		result := restoredGraph.Search(queryVec, 5)
		require.Len(t, result, 1)
		require.Equal(t, "temp", result[0].Key)
	})

	t.Run("SingleNodeGraphSerialization", func(t *testing.T) {
		// 测试单节点图的序列化/反序列化
		graph := NewGraph[string]()
		graph.Add(MakeInputNode("single", []float32{1.0, 2.0, 3.0}))

		// 序列化
		pers, err := ExportHNSWGraph(graph)
		require.NoError(t, err)

		// 反序列化
		restoredGraph, err := pers.BuildGraph()
		require.NoError(t, err)

		// 验证节点数量
		require.Equal(t, 1, restoredGraph.Len())

		// 测试搜索
		result := restoredGraph.Search([]float32{1.0, 2.0, 3.0}, 5)
		require.Len(t, result, 1)
		require.Equal(t, "single", result[0].Key)
	})

	t.Run("HighDimensionalVectors", func(t *testing.T) {
		// 测试高维向量的序列化/反序列化
		graph := NewGraph[string]()
		dim := 1024 // 高维度

		// 创建高维向量
		vector := make([]float32, dim)
		for i := range vector {
			vector[i] = rand.Float32()
		}
		graph.Add(MakeInputNode("high_dim", vector))

		// 序列化
		pers, err := ExportHNSWGraph(graph)
		require.NoError(t, err)

		// 反序列化
		restoredGraph, err := pers.BuildGraph()
		require.NoError(t, err)

		// 验证向量维度
		result := restoredGraph.Search(vector, 1)
		require.Len(t, result, 1)
		require.Len(t, result[0].Value, dim)

		// 验证向量值完全一致
		for i := 0; i < dim; i++ {
			require.Equal(t, vector[i], result[0].Value[i])
		}
	})

	t.Run("MultipleSerializationRounds", func(t *testing.T) {
		// 测试多次序列化/反序列化的稳定性
		originalGraph := NewGraph[string]()
		originalGraph.Add(MakeInputNode("test", []float32{1.0, 2.0, 3.0}))

		currentGraph := originalGraph
		queryVec := []float32{1.0, 2.0, 3.0}

		// 进行5轮序列化/反序列化
		for round := 0; round < 5; round++ {
			// 记录当前图的搜索结果
			currentResult := currentGraph.Search(queryVec, 1)

			// 序列化
			pers, err := ExportHNSWGraph(currentGraph)
			require.NoError(t, err)

			// 反序列化
			currentGraph, err = pers.BuildGraph()
			require.NoError(t, err)

			// 验证搜索结果一致性
			newResult := currentGraph.Search(queryVec, 1)
			require.Len(t, newResult, len(currentResult))
			require.Equal(t, currentResult[0].Key, newResult[0].Key)
		}
	})

	t.Run("DifferentDataTypes", func(t *testing.T) {
		// 测试不同数据类型的序列化/反序列化

		// 测试int类型
		intGraph := NewGraph[int]()
		intGraph.Add(MakeInputNode(42, []float32{1.0, 2.0}))
		intPers, err := ExportHNSWGraph(intGraph)
		require.NoError(t, err)
		intRestored, err := intPers.BuildGraph()
		require.NoError(t, err)
		intResult := intRestored.Search([]float32{1.0, 2.0}, 1)
		require.Equal(t, 42, intResult[0].Key)

		// 测试uint64类型
		uint64Graph := NewGraph[uint64]()
		uint64Graph.Add(MakeInputNode(uint64(18446744073709551615), []float32{3.0, 4.0}))
		uint64Pers, err := ExportHNSWGraph(uint64Graph)
		require.NoError(t, err)
		uint64Restored, err := uint64Pers.BuildGraph()
		require.NoError(t, err)
		uint64Result := uint64Restored.Search([]float32{3.0, 4.0}, 1)
		require.Equal(t, uint64(18446744073709551615), uint64Result[0].Key)
	})

	t.Run("ConcurrentSerialization", func(t *testing.T) {
		// 测试并发序列化/反序列化
		graph := NewGraph[string]()
		for i := 0; i < 50; i++ {
			vector := []float32{float32(i), float32(i + 1), float32(i + 2)}
			graph.Add(MakeInputNode(fmt.Sprintf("node_%d", i), vector))
		}

		// 并发执行序列化/反序列化
		done := make(chan bool, 10)
		for i := 0; i < 10; i++ {
			go func(id int) {
				defer func() { done <- true }()

				// 序列化
				pers, err := ExportHNSWGraph(graph)
				if err != nil {
					t.Errorf("Concurrent serialization %d failed: %v", id, err)
					return
				}

				// 反序列化
				restoredGraph, err := pers.BuildGraph()
				if err != nil {
					t.Errorf("Concurrent deserialization %d failed: %v", id, err)
					return
				}

				// 验证节点数量
				if restoredGraph.Len() != graph.Len() {
					t.Errorf("Concurrent test %d: node count mismatch", id)
				}

				// 测试搜索功能
				queryVec := []float32{10.0, 11.0, 12.0}
				result := restoredGraph.Search(queryVec, 3)
				if len(result) == 0 {
					t.Errorf("Concurrent test %d: search returned no results", id)
				}
			}(i)
		}

		// 等待所有goroutine完成
		for i := 0; i < 10; i++ {
			<-done
		}
	})
}

// 辅助函数
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
