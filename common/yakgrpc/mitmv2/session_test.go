package mitmv2

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestRegistryTargets(t *testing.T) {
	var registry Registry
	project, other := new(sql.DB), new(sql.DB)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s, closeFirst := registry.Begin(ctx, project, Info{ID: "first", Host: "localhost", Port: 1234, ExtraPorts: []uint32{1235}})
	defer closeFirst()
	require.Empty(t, registry.List(project))
	_, err := registry.resolve(project, "")
	require.ErrorContains(t, err, "starting")
	s.Ready()
	got, err := registry.resolve(project, "")
	require.NoError(t, err)
	require.Same(t, s, got)
	list := registry.List(project)
	require.Len(t, list, 1)
	list[0].ExtraPorts[0] = 1
	require.EqualValues(t, 1235, registry.List(project)[0].ExtraPorts[0])
	_, err = registry.resolve(other, "first")
	require.ErrorContains(t, err, "not found")
	require.Empty(t, registry.List(other))
	second, closeSecond := registry.Begin(context.Background(), project, Info{ID: "second"})
	defer closeSecond()
	second.Ready()
	_, err = registry.resolve(project, "")
	require.ErrorContains(t, err, "first")
	require.ErrorContains(t, err, "second")
	got, err = registry.resolve(project, "second")
	require.NoError(t, err)
	require.Same(t, second, got)
	cancel()
	require.Len(t, registry.List(project), 1)
	closeFirst()
	closeSecond()
	_, err = registry.resolve(project, "first")
	require.ErrorContains(t, err, "not found")
	got, err = registry.resolve(project, "")
	require.NoError(t, err)
	require.Nil(t, got)
	require.Empty(t, registry.entries)
}

func TestSessionSerializesBothSources(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var registry Registry
	s, closeSession := registry.Begin(ctx, new(sql.DB), Info{ID: "test"})
	defer closeSession()
	s.Ready()
	var count uint32
	notifications := make(chan uint32, 64)
	go s.Run(func(req *ypb.MITMV2Request) (*ypb.MITMV2Response, error) {
		count++
		return &ypb.MITMV2Response{FilterData: req.FilterData, JustFilter: true}, nil
	}, func(rsp *ypb.MITMV2Response, err error) {
		rsp.FilterData.IncludeUri[0].Group[0] = "mutated by stream"
		notifications <- count
	})
	request := func(path string) *ypb.MITMV2Request {
		return &ypb.MITMV2Request{UpdateFilter: true, FilterData: &ypb.MITMFilterData{IncludeUri: []*ypb.FilterDataItem{{Group: []string{path}}}}}
	}
	var group sync.WaitGroup
	for i := 0; i < 32; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			if err := s.Submit(request("stream")); err != nil {
				t.Error(err)
				return
			}
			req := request("local")
			rsp, err := s.Execute(ctx, req)
			if err != nil || rsp.FilterData.IncludeUri[0].Group[0] != "local" || req.FilterData.IncludeUri[0].Group[0] != "local" {
				t.Errorf("incorrect command result %v, %v", rsp, err)
			}
		}()
	}
	group.Wait()
	for i := 1; i <= 64; i++ {
		select {
		case n := <-notifications:
			require.EqualValues(t, i, n)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func TestSessionTimeoutAndClose(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var registry Registry
	s, closeSession := registry.Begin(ctx, new(sql.DB), Info{ID: "test"})
	defer closeSession()
	s.Ready()
	entered, resume := make(chan struct{}), make(chan struct{})
	commandErr := errors.New("save failed")
	go s.Run(func(req *ypb.MITMV2Request) (*ypb.MITMV2Response, error) {
		switch req.Port {
		case 1:
			close(entered)
			select {
			case <-resume:
			case <-ctx.Done():
			}
		case 2:
			t.Error("canceled queued command ran")
		case 3:
			return nil, commandErr
		}
		return &ypb.MITMV2Response{JustFilter: true}, nil
	}, func(*ypb.MITMV2Response, error) {})
	first, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() {
		_, err := s.Execute(first, &ypb.MITMV2Request{Port: 1})
		done <- err
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	waiting, timeout := context.WithTimeout(ctx, 30*time.Millisecond)
	defer timeout()
	_, err := s.Execute(waiting, &ypb.MITMV2Request{Port: 2})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	stop()
	require.ErrorIs(t, <-done, context.Canceled)
	close(resume)
	_, err = s.Execute(ctx, &ypb.MITMV2Request{Port: 3})
	require.ErrorIs(t, err, commandErr)
	rsp, err := s.Execute(ctx, &ypb.MITMV2Request{Port: 4})
	require.NoError(t, err)
	require.True(t, rsp.JustFilter)

	blocked, release := registry.Begin(ctx, new(sql.DB), Info{ID: "blocked"})
	defer release()
	received := make(chan struct{})
	go blocked.Run(func(*ypb.MITMV2Request) (*ypb.MITMV2Response, error) {
		close(received)
		<-ctx.Done()
		return nil, ctx.Err()
	}, func(*ypb.MITMV2Response, error) {})
	go func() {
		_, err := blocked.Execute(ctx, &ypb.MITMV2Request{})
		done <- err
	}()
	select {
	case <-received:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	release()
	require.ErrorIs(t, <-done, ErrClosed)
	require.ErrorIs(t, blocked.Submit(&ypb.MITMV2Request{}), ErrClosed)
}

func TestSessionStartupWaitsForSavedDefaults(t *testing.T) {
	var registry Registry
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	project := new(sql.DB)
	writing := make(chan struct{})
	finish := make(chan struct{})
	saved := make(chan error, 1)
	go func() {
		_, err := registry.WithTarget(project, "", func(target *Session) (any, error) {
			if target != nil {
				t.Error("unexpected running session")
			}
			close(writing)
			select {
			case <-finish:
				return nil, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})
		saved <- err
	}()
	select {
	case <-writing:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	ready := make(chan struct{})
	go func() {
		s, release := registry.Begin(ctx, project, Info{ID: "new"})
		defer release()
		s.Ready()
		close(ready)
		<-ctx.Done()
	}()
	// Once startup is reserved, another command cannot fall through to
	// defaults and a different project is still free to start.
	require.Eventually(t, func() bool {
		registry.mu.RLock()
		defer registry.mu.RUnlock()
		return len(registry.entries) == 1
	}, time.Second, time.Millisecond)
	_, err := registry.WithTarget(project, "", func(*Session) (any, error) { return nil, errors.New("unexpected fallback") })
	require.ErrorContains(t, err, "starting")
	other, release := registry.Begin(ctx, new(sql.DB), Info{ID: "other"})
	defer release()
	other.Ready()
	require.Empty(t, registry.List(project))
	close(finish)
	require.NoError(t, <-saved)
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	_, err = registry.WithTarget(project, "", func(target *Session) (any, error) {
		require.Equal(t, "new", target.info.ID)
		return nil, nil
	})
	require.NoError(t, err)
}
