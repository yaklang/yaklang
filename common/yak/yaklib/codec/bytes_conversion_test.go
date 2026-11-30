package codec

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestInterfaceToBytesSliceInputs 覆盖 yak VM 会交给 codec 的几种切片形态：
//   - []byte / string（快速路径，行为不变）
//   - []interface{}：append 出来的列表
//   - []int：字面量列表 [0xa9, 0xd2, ...]
//   - []float64：带小数的字面量列表
//
// 修复前 []int / []float64 / []interface{} 里的 int64 会被格式化成十进制文本（"169"），
// 导致 N 字节的二进制被膨胀成 2~4 倍长度的文本。
func TestInterfaceToBytesSliceInputs(t *testing.T) {
	want := []byte{0, 1, 127, 128, 254, 255}

	cases := []struct {
		name string
		in   interface{}
		want []byte
	}{
		{"[]byte", []byte{0, 1, 127, 128, 254, 255}, want},
		{"[]int", []int{0, 1, 127, 128, 254, 255}, want},
		{"[]int8", []int8{0, 1, 5, 100, 127}, []byte{0, 1, 5, 100, 127}},
		{"[]int16", []int16{0, 1, 127, 128, 254, 255}, want},
		{"[]int32", []int32{0, 1, 127, 128, 254, 255}, want},
		{"[]int64", []int64{0, 1, 127, 128, 254, 255}, want},
		{"[]uint", []uint{0, 1, 127, 128, 254, 255}, want},
		{"[]uint16", []uint16{0, 1, 127, 128, 254, 255}, want},
		{"[]uint32", []uint32{0, 1, 127, 128, 254, 255}, want},
		{"[]uint64", []uint64{0, 1, 127, 128, 254, 255}, want},
		{"[]float32", []float32{0, 1, 127, 128, 254, 255}, want},
		{"[]float64", []float64{0, 1, 127, 128, 254, 255}, want},
		{"[6]byte", [6]byte{0, 1, 127, 128, 254, 255}, want},
		{"[4]int", [4]int{1, 2, 3, 255}, []byte{1, 2, 3, 255}},
		{
			"[]interface{} mixed numbers",
			[]interface{}{int(0), int64(1), uint16(127), int32(128), float64(254), uint64(255)},
			want,
		},
		{
			"[]interface{} mixed groups",
			[]interface{}{int64(1), []byte{2, 3}, "ab"},
			[]byte{1, 2, 3, 'a', 'b'},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, interfaceToBytes(c.in), "interfaceToBytes(%T) should yield raw bytes", c.in)
		})
	}
}

// TestInterfaceToBytesKeepsStringAndBytesBehaviour 锁定任务要求的兼容性：
// string 与 []byte 的转换结果（甚至底层数组）不能改变。
func TestInterfaceToBytesKeepsStringAndBytesBehaviour(t *testing.T) {
	require.Equal(t, []byte("hello\x00world"), interfaceToBytes("hello\x00world"))

	raw := []byte{0x00, 0xff, 0x10}
	got := interfaceToBytes(raw)
	require.Equal(t, raw, got)
	require.Equal(t, reflect.ValueOf(raw).Pointer(), reflect.ValueOf(got).Pointer(),
		"[]byte input must be passed through without copy (unchanged behaviour)")
}

// TestInterfaceToBytesSkipsOutOfRangeNumbers 锁定越界/非整数元素的行为：
// 数字列表里一个元素只代表一个字节，无法表示的取值被跳过，
// 既不能截断成别的字节，也不能退化成 "256"/"1.5" 这样的十进制文本。
func TestInterfaceToBytesSkipsOutOfRangeNumbers(t *testing.T) {
	cases := []struct {
		name string
		in   interface{}
		want []byte
	}{
		{"[]int with 256", []int{1, 2, 256}, []byte{1, 2}},
		{"[]int with -1", []int{-1, 2, 3}, []byte{2, 3}},
		{"[]float64 with 1.5", []float64{1.5, 9}, []byte{9}},
		{"[]interface{} with 300", []interface{}{1, 300}, []byte{1}},
		{"[]interface{} with int64 -2", []interface{}{int64(-2), int64(7)}, []byte{7}},
		{"[]interface{} with uint64 1000", []interface{}{uint64(1000), uint64(65)}, []byte{65}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, interfaceToBytes(c.in))
		})
	}

	// 对外接口层面同样只看到被跳过的结果，不会把文本混进字节流
	require.Equal(t, "4142", EncodeToHex([]int{0x41, 256, 0x42}))
	require.Equal(t, "4142", EncodeToHex([]interface{}{int64(0x41), -1, int64(0x42)}))
}

// TestInterfaceToBytesScalarNumbersStayText 固定边界：只有切片/列表才按“一个元素 = 一个字节”
// 解释，单个整数标量仍沿用历史文本形式（65 -> "65"）。
func TestInterfaceToBytesScalarNumbersStayText(t *testing.T) {
	require.Equal(t, []byte("65"), interfaceToBytes(int(0x41)))
	require.Equal(t, []byte("65"), interfaceToBytes(int64(0x41)))
	require.Equal(t, []byte("3635"), []byte(EncodeToHex(0x41)))
}
