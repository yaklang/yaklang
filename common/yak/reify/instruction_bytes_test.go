package reify_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// Every file-backed LowIR instruction must carry the bytes it was decoded
// from, its encoded width and the file offset of those bytes. A trace that
// only knows an address is not enough: the original bytes must survive the
// lift and the conversion.
func TestLowIRInstructionsCarryMachineBytes(t *testing.T) {
	bin := buildMultiFunctionTestBinary(t)
	image, err := os.ReadFile(bin)
	require.NoError(t, err)
	result, err := reify.Lift(context.Background(), bin, reify.WithMode(reify.ModeLowIR), reify.WithFunction("combine"))
	require.NoError(t, err)
	defer result.Close()
	require.NotNil(t, result.IR)

	withBytes := 0
	for _, function := range result.IR.Functions {
		var previous uint64
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				require.NotZero(t, instruction.ID, "every decoded instruction needs a stable ID")
				require.Greater(t, uint64(instruction.ID), previous, "IDs must increase in block order")
				previous = uint64(instruction.ID)
				if instruction.Size == 0 {
					// Synthetic control-flow instructions share the address of
					// the decoded instruction that produced them, but they are
					// not machine instructions and have no bytes of their own.
					require.Empty(t, instruction.Bytes)
					continue
				}
				withBytes++
				require.Len(t, instruction.Bytes, int(instruction.Size))
				end := instruction.FileOffset + uint64(instruction.Size)
				require.LessOrEqual(t, end, uint64(len(image)))
				require.Equal(t, instruction.Bytes, image[instruction.FileOffset:end],
					"file offset 0x%x of instruction at 0x%x must point at its bytes", instruction.FileOffset, instruction.Address)
			}
		}
	}
	require.Greater(t, withBytes, 10)
}

// The assembly text is the user-visible view of the same decode. Each line must
// point back at exactly one machine instruction, with its bytes and offset.
func TestDisassemblyLinesMapTextToInstructions(t *testing.T) {
	bin := buildMultiFunctionTestBinary(t)
	image, err := os.ReadFile(bin)
	require.NoError(t, err)
	result, err := reify.Lift(context.Background(), bin, reify.WithMode(reify.ModeASM), reify.WithFunction("combine"))
	require.NoError(t, err)
	defer result.Close()

	textLines := core.SplitTextLines(result.Assembly)
	require.Len(t, result.Lines, result.Instructions)
	require.Len(t, result.Lines, len(textLines))
	previous := uint64(0)
	for index, line := range result.Lines {
		require.Equal(t, textLines[index], line.Text)
		require.NotZero(t, line.Address)
		require.Greater(t, line.Address, previous)
		previous = line.Address
		require.NotZero(t, line.Size)
		require.Len(t, line.Bytes, int(line.Size))
		end := line.FileOffset + uint64(line.Size)
		require.LessOrEqual(t, end, uint64(len(image)))
		require.Equal(t, line.Bytes, image[line.FileOffset:end])
	}
	require.Greater(t, len(result.Lines), 10)
}

// A rendered source line must resolve to the machine bytes of the LowIR
// instructions that produced it, and those bytes must sit inside the rendered
// function.
func TestSourceMapLinesPointAtFunctionBytes(t *testing.T) {
	bin := buildMultiFunctionTestBinary(t)
	image, err := os.ReadFile(bin)
	require.NoError(t, err)
	result, err := reify.Lift(context.Background(), bin, reify.WithMode(reify.ModeSource), reify.WithFunction("combine"))
	require.NoError(t, err)
	defer result.Close()
	require.NotNil(t, result.IR)
	require.Len(t, result.IR.Functions, 1)
	function := result.IR.Functions[0]
	require.NotZero(t, function.Size)

	textLines := core.SplitTextLines(result.Source)
	require.NotEmpty(t, result.SourceMap)
	require.Len(t, result.SourceMap, len(textLines))

	mapped := 0
	for _, line := range result.SourceMap {
		require.Equal(t, line.Line-1 < len(textLines), true)
		require.Equal(t, textLines[line.Line-1], line.Text)
		for _, instruction := range line.Instructions {
			require.NotZero(t, instruction.ID)
			require.NotZero(t, instruction.Size)
			require.Len(t, instruction.Bytes, int(instruction.Size))
			require.GreaterOrEqual(t, instruction.Address, function.Address)
			require.LessOrEqual(t, instruction.Address+uint64(instruction.Size), function.Address+function.Size,
				"line %d points at 0x%x outside %s", line.Line, instruction.Address, function.Name)
			end := instruction.FileOffset + uint64(instruction.Size)
			require.LessOrEqual(t, end, uint64(len(image)))
			require.Equal(t, instruction.Bytes, image[instruction.FileOffset:end])
			mapped++
		}
	}
	require.Greater(t, mapped, 10)
}
