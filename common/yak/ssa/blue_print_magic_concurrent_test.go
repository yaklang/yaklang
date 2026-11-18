package ssa

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func testBuilderNamed(t *testing.T, name string) *FunctionBuilder {
	t.Helper()
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(name))
	require.NoError(t, err)
	prog := NewProgram(cfg, ProgramCacheMemory, Application, nil, "", 0)
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	require.NotNil(t, builder)
	return builder
}

func TestBlueprintMagicConstructorKeepsCallSiteRange(t *testing.T) {
	builder := testBuilderNamed(t, t.Name())
	defer builder.Finish()

	definitionEditor := memedit.NewMemEditor("external blueprint definition")
	callEditor := memedit.NewMemEditor("new HashMap()")
	blueprint := NewBlueprint("HashMap")
	blueprint.Range = memedit.NewRangeFromOffsets(definitionEditor, 9, 17)
	builder.CurrentRange = memedit.NewRangeFromOffsets(callEditor, 4, 12)

	constructor := blueprint.GetMagicMethod(Constructor, builder)
	require.False(t, utils.IsNil(constructor))
	rng := constructor.GetRange()
	require.NotNil(t, rng)
	require.Same(t, callEditor, rng.GetEditor(), "placeholder location must belong to the caller")
	require.Equal(t, 4, rng.GetStartOffset())

	fallbackBuilder := testBuilderNamed(t, t.Name()+"-fallback")
	defer fallbackBuilder.Finish()
	fallbackBlueprint := NewBlueprint("Fallback")
	fallbackBlueprint.Range = memedit.NewRangeFromOffsets(definitionEditor, 9, 17)
	fallback := fallbackBlueprint.GetMagicMethod(Constructor, fallbackBuilder)
	require.False(t, utils.IsNil(fallback))
	require.NotNil(t, fallback.GetRange())
	require.Same(t, definitionEditor, fallback.GetRange().GetEditor(), "definition range remains a fallback")
	require.Nil(t, fallbackBuilder.CurrentRange, "fallback must not leak into the caller builder")

	virtualBuilder := fallbackBuilder.prog.GetAndCreateFunctionBuilder("", string(VirtualFunctionName))
	require.NotNil(t, virtualBuilder)
	defer virtualBuilder.Finish()
	virtualContainer := virtualBuilder.EmitEmptyContainer()
	virtualBlueprint := NewBlueprint("External")
	virtualBlueprint.Range = memedit.NewRangeFromOffsets(definitionEditor, 9, 17)
	require.NoError(t, virtualBlueprint.InitializeWithContainer(virtualContainer))
	virtualCtor := virtualBlueprint.GetMagicMethod(Constructor, virtualBuilder)
	require.False(t, utils.IsNil(virtualCtor))
	require.Nil(t, virtualCtor.GetRange(), "virtual import range must not replace a missing call-site range")
}

// RegisterMagicMethod used to hold a package-level mutex across storeField.
// Member lowering re-enters GetMagicMethod on the same goroutine, which
// deadlocked ARTEX compiles. This must return.
func TestBlueprintMagicMethodRegisterDoesNotDeadlock(t *testing.T) {
	builder := testBuilderNamed(t, t.Name())
	done := make(chan Value, 1)
	go func() {
		blueprint := builder.CreateBlueprintAndSetConstruct("Reenter")
		done <- blueprint.GetMagicMethod(Constructor, builder)
	}()
	select {
	case got := <-done:
		require.False(t, utils.IsNil(got))
	case <-time.After(5 * time.Second):
		t.Fatal("RegisterMagicMethod deadlocked while materializing a constructor")
	}
}

// Several builders may materialize one shared blueprint's constructor.
// The SafeMap publication must not race and must not stick on a lock.
func TestBlueprintMagicMethodConcurrentMaterialize(t *testing.T) {
	blueprint := NewBlueprint("SharedCtor")
	name := t.Name()
	const n = 8
	var wg sync.WaitGroup
	errCh := make(chan error, n)
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(fmt.Sprintf("%s-%d", name, i)))
			if err != nil {
				errCh <- err
				return
			}
			prog := NewProgram(cfg, ProgramCacheMemory, Application, nil, "", 0)
			builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
			if builder == nil {
				errCh <- fmt.Errorf("nil builder %d", i)
				return
			}
			got := blueprint.GetMagicMethod(Constructor, builder)
			if utils.IsNil(got) {
				errCh <- fmt.Errorf("nil constructor %d", i)
				return
			}
			again := blueprint.GetMagicMethod(Constructor, builder)
			if utils.IsNil(again) || again.GetId() == 0 {
				errCh <- fmt.Errorf("second lookup failed %d", i)
			}
		}(i)
	}
	finished := make(chan struct{})
	go func() {
		wg.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(10 * time.Second):
		t.Fatal("concurrent GetMagicMethod deadlocked")
	}
	close(errCh)
	for err := range errCh {
		require.NoError(t, err)
	}
}
