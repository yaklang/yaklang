package yakit

import (
	"context"
	"errors"
	"sync"

	"github.com/yaklang/gorm"
)

// The AI runtime and gRPC share the profile connection pool, including when
// GORM clones a handle. Independent profiles may reuse the same workspace IDs.
type aiWorkSpaceKey struct {
	profile gorm.SQLCommon
	id      int64
}

type aiWorkSpaceBindings struct {
	count    int
	idle     chan struct{}
	creating bool
}

var ErrAIWorkSpaceDeleting = errors.New("workspace is being deleted")

var aiWorkSpaceActivity = struct {
	sync.Mutex
	active   map[aiWorkSpaceKey]*aiWorkSpaceBindings
	deleting map[aiWorkSpaceKey]bool
}{
	active:   make(map[aiWorkSpaceKey]*aiWorkSpaceBindings),
	deleting: make(map[aiWorkSpaceKey]bool),
}

// BeginAIWorkSpaceBinding protects an existing workspace while a session
// resolves its directories and publishes its binding. Always defer release.
func BeginAIWorkSpaceBinding(profile *gorm.DB, id int64) (release func(), err error) {
	return beginAIWorkSpaceBinding(profile, id, false)
}

// Enter before the authoritative lookup. Deletion must wait for both the
// project write and publication of its Timeline snapshot.
func beginAIWorkSpaceBinding(profile *gorm.DB, id int64, creating bool) (func(), error) {
	key := aiWorkSpaceKey{profile.CommonDB(), id}
	aiWorkSpaceActivity.Lock()
	defer aiWorkSpaceActivity.Unlock()
	if aiWorkSpaceActivity.deleting[key] {
		return nil, ErrAIWorkSpaceDeleting
	}
	bindings := aiWorkSpaceActivity.active[key]
	if bindings == nil {
		bindings = &aiWorkSpaceBindings{idle: make(chan struct{}), creating: creating}
		aiWorkSpaceActivity.active[key] = bindings
	} else if creating || bindings.creating {
		return nil, errors.New("workspace creation is still in progress")
	}
	bindings.count++
	return func() {
		aiWorkSpaceActivity.Lock()
		defer aiWorkSpaceActivity.Unlock()
		bindings.count--
		if bindings.count == 0 {
			delete(aiWorkSpaceActivity.active, key)
			close(bindings.idle)
		}
	}, nil
}

// Reserve the entire batch atomically. Never hold a mutex while quiescing
// sessions: a running session may itself be trying to move into this batch.
func beginAIWorkSpaceDeletion(ctx context.Context, profile *gorm.DB, ids []int64) (func(), error) {
	keys := make([]aiWorkSpaceKey, len(ids))
	for i, id := range ids {
		keys[i] = aiWorkSpaceKey{profile.CommonDB(), id}
	}
	aiWorkSpaceActivity.Lock()
	var pending []chan struct{}
	for _, key := range keys {
		if aiWorkSpaceActivity.deleting[key] {
			aiWorkSpaceActivity.Unlock()
			return nil, ErrAIWorkSpaceDeleting
		}
		if bindings := aiWorkSpaceActivity.active[key]; bindings != nil {
			pending = append(pending, bindings.idle)
		}
	}
	for _, key := range keys {
		aiWorkSpaceActivity.deleting[key] = true
	}
	aiWorkSpaceActivity.Unlock()

	release := func() {
		aiWorkSpaceActivity.Lock()
		defer aiWorkSpaceActivity.Unlock()
		for _, key := range keys {
			delete(aiWorkSpaceActivity.deleting, key)
		}
	}
	for _, idle := range pending {
		select {
		case <-idle:
		case <-ctx.Done():
			release()
			return nil, ctx.Err()
		}
	}
	return release, nil
}
