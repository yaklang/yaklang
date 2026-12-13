package ssa

import (
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDeferredQueuePhasesAndCancellation(t *testing.T) {
	prog := newDeferredBuildTestProgram(t, "queue-phases")
	var order, finished []string
	var progress [][2]int
	reg := func(unit, name string, kind DeferredBuildKind) {
		prog.BeginCompileUnit(unit)
		prog.RegisterDeferredBuild(kind, name, func() { order = append(order, name) })
		prog.EndCompileUnit()
	}
	prog.BeginCompileUnit("a")
	prog.RegisterDeferredBuild(DeferredBuildKindFile, "outer", func() {
		order = append(order, "outer")
		prog.RegisterDeferredBuild(DeferredBuildKindFile, "nested", func() { order = append(order, "nested") })
		prog.RegisterDeferredBuild(DeferredBuildKindFile, "outer", func() { t.Fatal("duplicate registration ran") })
	})
	prog.EndCompileUnit()
	reg("b", "helper", DeferredBuildKindHelper)
	reg("b", "third", DeferredBuildKindFile)
	reg("a", "fourth", DeferredBuildKindFile)
	reg("other", "untouched", DeferredBuildKindFile)
	onUnit := func(unit string) bool { finished = append(finished, unit); return true }
	units := []string{"a", "b"}
	require.False(t, prog.RunDeferredBuildsForUnitsOfKind(units, DeferredBuildKindFile, func(n, total int) bool {
		progress = append(progress, [2]int{n, total})
		return false
	}, onUnit))
	require.Equal(t, [][2]int{{1, 4}}, progress)
	require.Empty(t, finished)
	require.Equal(t, []string{"outer"}, order)

	// The retired name is available again and goes behind pending work.
	reg("a", "outer", DeferredBuildKindFile)
	require.True(t, prog.RunDeferredBuildsForUnitsOfKind(units, DeferredBuildKindFile, nil, onUnit))
	require.Equal(t, []string{"b", "a"}, finished)
	require.Equal(t, []string{"outer", "third", "fourth", "nested", "outer"}, order)
	prog.RunDeferredBuilds()
	require.Equal(t, []string{"outer", "third", "fourth", "nested", "outer", "helper", "untouched"}, order)
	require.Equal(t, 7, prog.DeferredBuildCount())
}

func TestDeferredQueueDisjointConcurrentDrains(t *testing.T) {
	prog := newDeferredBuildTestProgram(t, "queue-disjoint")
	units := []string{"a", "b", "c", "d"}
	got := make([][]string, len(units))
	started := make(chan struct{}, len(units))
	resume := make(chan struct{})
	for i, key := range units {
		i, key := i, key
		prog.BeginCompileUnit(key)
		prog.RegisterDeferredBuild(DeferredBuildKindFile, key, func() {
			started <- struct{}{}
			<-resume
			got[i] = append(got[i], key)
			prog.RegisterDeferredBuild(DeferredBuildKindFile, key+"-inner", func() {
				got[i] = append(got[i], key+"-inner")
			})
		})
		prog.EndCompileUnit()
	}
	var wg sync.WaitGroup
	for _, key := range units {
		wg.Add(1)
		go func(key string) {
			defer wg.Done()
			prog.RunDeferredBuildsForUnits([]string{key}, nil)
		}(key)
	}
	timeout := time.After(10 * time.Second)
	for range units {
		select {
		case <-started:
		case <-timeout:
			close(resume)
			t.Fatal("concurrent drains did not reach barrier")
		}
	}
	close(resume)
	wg.Wait()
	prog.RunDeferredBuilds()
	for i, key := range units {
		require.Equal(t, []string{key, key + "-inner"}, got[i])
	}
}

func TestEditorStackNestedPrograms(t *testing.T) {
	p := newDeferredBuildTestProgram(t, "editor-stack")
	a := p.CreateEditor([]byte("a"), "/tmp/project/a")
	b := p.CreateEditor([]byte("b"), "/tmp/project/b")
	p.PushEditor(a)
	p.PushEditor(b)
	lib := p.NewLibrary("child", []string{"child"})
	require.Same(t, b, lib.GetCurrentEditor())
	lib.PopEditor(false)
	lib.PushEditor(a)
	require.Same(t, b, p.GetCurrentEditor())
	require.Same(t, a, lib.GetCurrentEditor())
	p.PopEditor(false)
	require.Same(t, a, p.GetCurrentEditor())
	p.PopEditor(false)
	p.PopEditor(false)
	require.Nil(t, p.GetCurrentEditor())
}

func BenchmarkDeferredUnitQueue(b *testing.B) {
	for _, size := range []int{256, 4096} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			names := make([]string, size)
			for i := range names {
				names[i] = strconv.Itoa(i)
			}
			p := newDeferredBuildTestProgram(b, "bench-queue")
			p.BeginCompileUnit("u")
			defer p.EndCompileUnit()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				ran := 0
				for j, name := range names {
					kind := DeferredBuildKindFile
					if j%2 != 0 {
						kind = DeferredBuildKindFunction
					}
					p.RegisterDeferredBuild(kind, name, func() { ran++ })
				}
				for _, kind := range []DeferredBuildKind{DeferredBuildKindFunction, DeferredBuildKindFile} {
					p.RunDeferredBuildsForUnitsOfKind([]string{"u"}, kind, nil, nil)
				}
				if ran != size {
					b.Fatalf("ran %d / %d", ran, size)
				}
			}
		})
	}
}

func BenchmarkEditorStack(b *testing.B) {
	p := newDeferredBuildTestProgram(b, "bench-editors")
	editor := p.CreateEditor([]byte("code"), "/tmp/project/bench")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p.PushEditor(editor)
		if p.GetCurrentEditor() != editor {
			b.Fatal("wrong current editor")
		}
		p.PopEditor(false)
	}
}

func TestDeferredQueueCallbackRegistration(t *testing.T) {
	p := newDeferredBuildTestProgram(t, "progress-registration")
	ran := 0
	p.RegisterDeferredBuild(DeferredBuildKindFile, "file", func() { ran++ })
	require.True(t, p.RunDeferredBuildsWithCallback(func(index, total int) bool {
		if index == 1 {
			p.RegisterDeferredBuild(DeferredBuildKindHelper, "helper", func() { ran++ })
		}
		return true
	}))
	require.Equal(t, 2, ran)
}

func TestDeferredQueueFullDrainReservesCompletedIDs(t *testing.T) {
	p := newDeferredBuildTestProgram(t, "full-drain-dedup")
	ran := 0
	work := func() { ran++ }
	p.RegisterDeferredBuild(DeferredBuildKindFile, "first", work)
	p.RegisterDeferredBuild(DeferredBuildKindFile, "second", func() {
		p.RegisterDeferredBuild(DeferredBuildKindFile, "first", work)
	})
	p.RunDeferredBuilds()
	require.Nil(t, p.deferredBuilds)
	require.Equal(t, 2, p.DeferredBuildCount())
	p.RunDeferredBuilds()
	require.Equal(t, 1, ran)
	p.RegisterDeferredBuild(DeferredBuildKindFile, "first", work)
	p.RunDeferredBuilds()
	require.Equal(t, 2, ran)
}
