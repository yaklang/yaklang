package fingerprint

import (
	"context"
	"errors"
	"regexp"
	"sync"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/fp/fingerprint/rule"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
)

// ErrActiveProbeDisabled lets passive scans skip rules that require another request.
var ErrActiveProbeDisabled = errors.New("active fingerprint probe disabled")

type (
	MatchFun func(data []byte) (bool, error)
	Matcher  struct {
		regexpCache map[string]*regexp.Regexp
		ErrorHandle func(error)
		Route       func(ctx context.Context, webPath string) ([]byte, error)
		// rules       []*rule.FingerPrintRule
	}
)

func NewMatcher() *Matcher {
	matcher := &Matcher{
		ErrorHandle: func(err error) {},
		regexpCache: map[string]*regexp.Regexp{},
	}
	return matcher
}

func (m *Matcher) MatchResource(ctx context.Context, concurrency int, rules []*rule.FingerPrintRule, getter func(path string) (*rule.MatchResource, error)) []*schema.CPE {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(rules) == 0 || ctx.Err() != nil {
		return nil
	}
	executor := rule.NewExecutor(getter)
	if paths := rootRegexpPaths(rules); len(paths) > 0 {
		pages := make(map[string][]byte, len(paths))
		failed := make(map[string]bool, len(paths))
		for _, path := range paths {
			if ctx.Err() != nil {
				return nil
			}
			res, err := executor.Resource(path)
			if err != nil || res == nil {
				failed[path] = true
				continue
			}
			pages[path] = res.Data
		}
		rules = filterRootWebRules(rules, pages, failed)
	}
	var (
		result []*schema.CPE
		mu     sync.Mutex
		next   atomic.Int64
		wg     sync.WaitGroup
	)
	workers := concurrency
	if workers <= 0 || workers > len(rules) {
		workers = len(rules)
	}
	// Keep the rule concurrency limit while reusing goroutines across rules.
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				idx := int(next.Add(1) - 1)
				if idx >= len(rules) || ctx.Err() != nil {
					return
				}
				info, err := executor.Execute(rules[idx])
				if err != nil {
					if !errors.Is(err, ErrActiveProbeDisabled) {
						log.Errorf("execute rule failed: %v", err)
					}
					continue
				}
				if info != nil {
					mu.Lock()
					result = append(result, info)
					mu.Unlock()
				}
			}
		}()
	}
	// Rules already executing can still contribute results during cancellation.
	wg.Wait()
	return result
}

func (m *Matcher) Match(ctx context.Context, data []byte, rules []*rule.FingerPrintRule) []*schema.CPE {
	return m.MatchResource(ctx, 1, rules, func(path string) (*rule.MatchResource, error) {
		if path == "" || path == "/" {
			return rule.NewHttpResource(data), nil
		}
		data, err := m.Route(ctx, path)
		if err != nil {
			return nil, err
		}
		return rule.NewHttpResource(data), nil
	})
}
