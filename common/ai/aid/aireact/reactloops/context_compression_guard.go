package reactloops

import (
	"context"

	"github.com/yaklang/yaklang/common/log"
)

// 本文件负责「上下文压缩的降级闸门」。
//
// 背景：压缩是本循环唯一的上下文瘦身手段，但它本身也是一次模型调用。
// 当任务上下文已被取消（例如任务已经完成、用户停止、父任务结束）时，
// 压缩请求会立刻返回 context.Canceled；而压缩失败又被当成可恢复错误，
// 循环会反复重试，形成一个永远不可能成功的死循环，收尾答复也永远发不出来。
//
// 这里的策略是：一旦确认压缩已不可用（上下文取消，或连续失败达到预算），
// 就在本任务内彻底关闭自动压缩，让循环带着现有结果继续或收尾。

// runtimeContext 返回本循环当前实际使用的上下文：优先任务上下文，其次配置上下文。
func (r *ReActLoop) runtimeContext() context.Context {
	if r == nil {
		return nil
	}
	if task := r.GetCurrentTask(); task != nil {
		if ctx := task.GetContext(); ctx != nil {
			return ctx
		}
	}
	if r.config != nil {
		return r.config.GetContext()
	}
	return nil
}

// runtimeContextErr 返回上下文的取消原因；上下文仍然有效时返回 nil。
func (r *ReActLoop) runtimeContextErr() error {
	if ctx := r.runtimeContext(); ctx != nil {
		return ctx.Err()
	}
	return nil
}

// disableContextCompression 关闭本任务的自动上下文压缩（幂等）。
// 关闭后 prompt 组装不再请求压缩，循环使用普通 prompt 继续推进或收尾。
func (r *ReActLoop) disableContextCompression(reason string) {
	if r == nil {
		return
	}
	r.compressionGuardMu.Lock()
	already := r.contextCompressionDisabled
	r.contextCompressionDisabled = true
	r.compressionGuardMu.Unlock()
	if already {
		return
	}
	log.Warnf("ReActLoop[%s] automatic context compression disabled for this task: %s", r.loopName, reason)
}

// isContextCompressionDisabled 判断本任务是否已关闭自动压缩。
func (r *ReActLoop) isContextCompressionDisabled() bool {
	if r == nil {
		return false
	}
	r.compressionGuardMu.Lock()
	defer r.compressionGuardMu.Unlock()
	return r.contextCompressionDisabled
}
