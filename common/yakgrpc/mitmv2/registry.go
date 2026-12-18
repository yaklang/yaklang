package mitmv2

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
)

// Sessions is shared by the external gRPC server and the in-memory gRPC
// server used by MCP. GORM clones share the same underlying project handle.
var Sessions Registry

type Registry struct {
	mu       sync.RWMutex
	entries  map[*Session]*sql.DB
	defaults map[chan struct{}]*sql.DB
}

// Begin reserves the session before loading saved settings. A concurrent
// untargeted update must not silently save settings behind a starting proxy.
func (r *Registry) Begin(parent context.Context, project *sql.DB, info Info) (*Session, func()) {
	ctx, cancel := context.WithCancel(parent)
	info.ExtraPorts = slices.Clone(info.ExtraPorts)
	s := &Session{ctx: ctx, info: info, commands: make(chan command)}
	r.mu.Lock()
	if r.entries == nil {
		r.entries = make(map[*Session]*sql.DB)
	}
	r.entries[s] = project
	// Wait outside the registry lock for calls that already selected saved
	// defaults. A new proxy must load their committed settings at startup.
	var pending []chan struct{}
	for done, db := range r.defaults {
		if db == project {
			pending = append(pending, done)
		}
	}
	r.mu.Unlock()
	for _, done := range pending {
		select {
		case <-done:
		case <-ctx.Done():
		}
	}
	return s, func() {
		cancel()
		r.mu.Lock()
		delete(r.entries, s)
		r.mu.Unlock()
	}
}

// Ready publishes the session only after all listeners have bound.
func (s *Session) Ready() { s.ready.Store(true) }

func (r *Registry) List(project *sql.DB) []Info {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Info, 0)
	for s, db := range r.entries {
		if project == db && s.ready.Load() && s.ctx.Err() == nil {
			info := s.info
			info.ExtraPorts = slices.Clone(info.ExtraPorts)
			out = append(out, info)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// WithTarget reserves the no-session case until the caller finishes using
// saved defaults. No registry lock is held across a command or database I/O.
func (r *Registry) WithTarget(project *sql.DB, id string, call func(*Session) (any, error)) (any, error) {
	r.mu.Lock()
	target, err := r.resolve(project, id)
	if err != nil || target != nil {
		r.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return call(target)
	}
	done := make(chan struct{})
	if r.defaults == nil {
		r.defaults = make(map[chan struct{}]*sql.DB)
	}
	r.defaults[done] = project
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.defaults, done)
		close(done)
		r.mu.Unlock()
	}()
	return call(nil)
}

// Caller holds mu. An explicit ID must never fall back to another proxy
// or to saved defaults.
func (r *Registry) resolve(project *sql.DB, id string) (*Session, error) {
	var match *Session
	var candidates []string
	var starting bool
	for s, db := range r.entries {
		if project != db || s.ctx.Err() != nil || (id != "" && id != s.info.ID) {
			continue
		}
		if !s.ready.Load() {
			starting = true
			continue
		}
		match = s
		candidates = append(candidates, fmt.Sprintf("%s (%s:%d)", s.info.ID, s.info.Host, s.info.Port))
	}
	if len(candidates) > 1 {
		sort.Strings(candidates)
		return nil, fmt.Errorf("multiple MITMV2 sessions, specify sessionId: %s", strings.Join(candidates, ", "))
	}
	if starting {
		return nil, fmt.Errorf("MITMV2 session is starting, retry when ready or specify a running sessionId")
	}
	if match == nil && id != "" {
		return nil, fmt.Errorf("MITMV2 session %q not found in the current project", id)
	}
	return match, nil
}
