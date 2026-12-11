package project

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader"

	"github.com/stretchr/testify/require"
)

// The stored LowIR layer must keep the machine bytes of every instruction, not
// only its address. A reader must be able to rebuild the instruction from the
// database alone.
func TestLowIRStoresInstructionBytes(t *testing.T) {
	project := newTestProject(t)
	fn := pickTestFunction(t, project, "TestLowIRStoresInstructionBytes")
	image, err := os.ReadFile(project.binary.SourcePath)
	require.NoError(t, err)

	lifted, err := project.Lift(context.Background(), FunctionUnitID(fn), LiftLowIR)
	require.NoError(t, err)
	require.NotNil(t, lifted.LowIR)
	withBytes := 0
	for _, instruction := range lifted.LowIR.Instructions {
		if instruction.Size == 0 {
			continue
		}
		withBytes++
		require.NotZero(t, instruction.ID)
		require.Len(t, instruction.Bytes, int(instruction.Size))
		end := instruction.FileOffset + uint64(instruction.Size)
		require.LessOrEqual(t, end, uint64(len(image)))
		require.Equal(t, instruction.Bytes, image[instruction.FileOffset:end])
	}
	require.Greater(t, withBytes, 5)

	// The bytes survive a fresh open: Lift above read the stored payload.
	again, err := project.Lift(context.Background(), FunctionUnitID(fn), LiftLowIR)
	require.NoError(t, err)
	require.Equal(t, lifted.LowIR.Instructions, again.LowIR.Instructions)
}

// A rendered view stores the line map next to its text. An older row without a
// map must report the map as unavailable instead of returning empty lines.
func TestSourceViewStoresSourceMap(t *testing.T) {
	project := newTestProject(t)
	fn := pickTestFunction(t, project, "TestSourceViewStoresSourceMap")
	view, err := project.Source(context.Background(), fmt.Sprintf("0x%x", fn.Address))
	require.NoError(t, err)
	require.NotEmpty(t, view.Text)
	require.NotEmpty(t, view.SourceMap)
	mapped := 0
	for _, line := range view.SourceMap {
		for _, instruction := range line.Instructions {
			require.NotZero(t, instruction.Size)
			require.Len(t, instruction.Bytes, int(instruction.Size))
			mapped++
		}
	}
	require.Greater(t, mapped, 5)

	// A row written without a map is readable as text, but not as a mapping.
	tx, err := project.write.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	require.NoError(t, writeDerivedView(context.Background(), tx, project.binary.ID, fn.ID,
		project.options.analyzerVersion, project.options.loaderVersion, "source", "legacy", "text only", nil, nil, 1))
	require.NoError(t, tx.Commit())
	_, err = readSourceMap(context.Background(), project.read, fn.ID,
		project.options.analyzerVersion, project.options.loaderVersion, "source", "legacy")
	require.True(t, errors.Is(err, ErrSourceMapUnavailable), "old view must report an unavailable map, got %v", err)
}

// The strongest check on stored bytes: take 100 random LowIR instructions,
// decode the stored bytes again, and require the same machine instruction text
// the assembly layer stored for that address.
func TestStoredBytesDecodeToOriginalInstructionText(t *testing.T) {
	project := newTestProject(t)
	fn := pickTestFunction(t, project, "TestStoredBytesDecodeToOriginalInstructionText")
	low, err := project.Lift(context.Background(), FunctionUnitID(fn), LiftLowIR)
	require.NoError(t, err)
	require.NotNil(t, low.LowIR)
	asm, err := readASM(context.Background(), project.read, fn, project.options.analyzerVersion, project.options.loaderVersion)
	require.NoError(t, err)

	textAt := make(map[uint64]string, len(asm.Instructions))
	for _, line := range asm.Instructions {
		textAt[line.Address] = line.Text
	}
	seen := make(map[uint64]bool)
	var candidates []LowIRInstruction
	for _, instruction := range low.LowIR.Instructions {
		if !instruction.HasBytes() || seen[instruction.Address] {
			continue
		}
		if _, ok := textAt[instruction.Address]; !ok {
			continue
		}
		seen[instruction.Address] = true
		candidates = append(candidates, instruction)
	}
	require.GreaterOrEqual(t, len(candidates), 100)

	artifact, err := loader.Default.OpenFile(context.Background(), project.binary.SourcePath)
	require.NoError(t, err)
	defer artifact.Close()
	parser, ok := artifact.Parser.(core.Disassembler)
	require.True(t, ok, "the fixture architecture has no disassembler")

	random := rand.New(rand.NewSource(20261210))
	count := 0
	for _, index := range random.Perm(len(candidates))[:100] {
		instruction := candidates[index]
		reader, err := core.NewByteReader("instruction", bytes.NewReader(instruction.Bytes), int64(len(instruction.Bytes)))
		require.NoError(t, err)
		decoded, err := parser.Disassemble(context.Background(), core.ParseRequest{
			Target:  artifact.Target,
			Address: instruction.Address,
			Reader:  reader,
		})
		require.NoError(t, err)
		lines := core.SplitTextLines(decoded.Text)
		require.NotEmpty(t, lines)
		require.Equal(t, textAt[instruction.Address], lines[0],
			"instruction at 0x%x does not re-decode to its stored text", instruction.Address)
		count++
	}
	require.Equal(t, 100, count)
}

// Twenty rendered lines must map back into the function they came from. The
// intervals come from the stored source map, not from a fresh render.
func TestStoredSourceMapLinesStayInsideFunction(t *testing.T) {
	project := newTestProject(t)
	fn := pickTestFunction(t, project, "TestStoredSourceMapLinesStayInsideFunction")
	view, err := project.Source(context.Background(), fmt.Sprintf("0x%x", fn.Address))
	require.NoError(t, err)
	require.NotEmpty(t, view.SourceMap)

	var mapped []int
	for index, line := range view.SourceMap {
		if len(line.Instructions) > 0 {
			mapped = append(mapped, index)
		}
	}
	require.GreaterOrEqual(t, len(mapped), 20)

	random := rand.New(rand.NewSource(20261210))
	for _, index := range random.Perm(len(mapped))[:20] {
		line := view.SourceMap[mapped[index]]
		require.NotEmpty(t, line.Text)
		for _, instruction := range line.Instructions {
			require.NotZero(t, instruction.Size)
			require.Len(t, instruction.Bytes, int(instruction.Size))
			require.GreaterOrEqual(t, instruction.Address, fn.Address)
			require.LessOrEqual(t, instruction.Address+uint64(instruction.Size), fn.Address+fn.Size,
				"line %d maps to 0x%x outside %s", line.Line, instruction.Address, fn.Name)
		}
	}
}
