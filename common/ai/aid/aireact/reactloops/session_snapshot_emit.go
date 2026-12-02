package reactloops

import (
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
)

func BuildSessionSnapshot(cfg *aicommon.Config, loop *ReActLoop, task aicommon.AIStatefulTask) *aicommon.SessionSnapshot {
	if cfg == nil {
		return nil
	}
	execution := cfg.BuildSessionSnapshotExecution(task)
	execution.ExecutionRounds = sessionSnapshotExecutionRounds(loop, task)
	snapshot := &aicommon.SessionSnapshot{
		Revision:            cfg.NextSessionSnapshotRevision(),
		UpdatedAt:           time.Now().Unix(),
		Capabilities:        aicommon.BuildCapabilityInventoryItems(cfg, loopCapabilityContext(loop)),
		Perception:          buildSessionSnapshotPerception(loop, cfg),
		Execution:           execution,
		BackgroundProcesses: cfg.BuildSessionSnapshotBackgroundProcesses(),
		AttachedResources: aicommon.BuildSessionSnapshotAttachedResources(
			loopAttachedResources(loop), loopBrowserAttachments(loop),
		),
	}
	aicommon.NormalizeSessionSnapshot(snapshot)
	return cfg.MaterializeSessionSnapshot(task, snapshot)
}

// loopAttachedResources returns the resources parsed for the loop's current
// task. They are the same records that already rendered into the attached_*
// timeline entries, so the snapshot never advertises an attachment that was
// not actually consumed.
func loopAttachedResources(loop *ReActLoop) []aicommon.AttachedResourceData {
	if loop == nil {
		return nil
	}
	return loop.GetAttachedResources()
}

// loopBrowserAttachments returns the session-scoped browser bindings owned by
// the runtime (aireact browserAttachments). This is the only browser source for
// the snapshot: parsed AttachedBrowserResourceData feeds this state, so reading
// it directly would duplicate entries or report bindings that failed to bind.
func loopBrowserAttachments(loop *ReActLoop) []aicommon.AttachedBrowserBinding {
	if loop == nil {
		return nil
	}
	invoker := loop.GetInvoker()
	if invoker == nil {
		return nil
	}
	provider, ok := invoker.(aicommon.BrowserAttachmentProvider)
	if !ok || provider == nil {
		return nil
	}
	return provider.GetBrowserAttachments()
}

func sessionSnapshotExecutionRounds(loop *ReActLoop, task aicommon.AIStatefulTask) int {
	if loop != nil {
		return loop.GetCurrentIterationIndex()
	}
	if task == nil || task.GetReActLoop() == nil {
		return 0
	}
	if iterationLoop, ok := task.GetReActLoop().(interface{ GetCurrentIterationIndex() int }); ok {
		return iterationLoop.GetCurrentIterationIndex()
	}
	return 0
}

func loopCapabilityContext(loop *ReActLoop) aicommon.CapabilityInventoryLoopContext {
	if loop == nil {
		return nil
	}
	return loop.capabilityInventoryContext()
}

func buildSessionSnapshotPerception(loop *ReActLoop, cfg *aicommon.Config) *aicommon.SessionSnapshotPerception {
	perception := &aicommon.SessionSnapshotPerception{}
	if cfg == nil {
		return perception
	}
	var state *PerceptionState
	if loop != nil {
		state = loop.GetPerceptionState()
	}
	capabilityMatches, knowledge := cfg.GetSessionSnapshotPerceptionExtras()
	perception.CapabilityMatches = capabilityMatches
	perception.Knowledge = knowledge
	if state == nil {
		return perception
	}
	perception.Summary = state.OneLinerSummary
	perception.Topics = append([]string(nil), state.Topics...)
	perception.Keywords = append([]string(nil), state.Keywords...)
	perception.Confidence = state.ConfidenceLevel
	perception.Changed = state.Changed
	perception.Epoch = state.Epoch
	perception.LastTrigger = state.LastTrigger
	perception.IntentShift = state.IntentShift
	if !state.LastUpdateAt.IsZero() {
		perception.LastUpdateAt = state.LastUpdateAt.Unix()
	}
	return perception
}

func EmitSessionSnapshot(cfg *aicommon.Config, loop *ReActLoop, task aicommon.AIStatefulTask) {
	if cfg == nil {
		return
	}
	emitter := cfg.GetEmitter()
	if loop != nil && loop.GetEmitter() != nil {
		emitter = loop.GetEmitter()
	}
	if emitter == nil {
		return
	}

	snapshot := BuildSessionSnapshot(cfg, loop, task)
	if snapshot == nil {
		return
	}
	_, _ = emitter.EmitSystemStructured(aicommon.SessionSnapshotNodeID, snapshot)

	if !cfg.EmitLegacySessionSnapshotEvents() {
		return
	}
	emitCapabilityInventorySnapshot(cfg, emitter, snapshot)
	emitLegacyPerceptionEvents(cfg, emitter, snapshot)
}

func emitCapabilityInventorySnapshot(cfg *aicommon.Config, emitter *aicommon.Emitter, snapshot *aicommon.SessionSnapshot) {
	if cfg == nil || emitter == nil || snapshot == nil {
		return
	}
	payload := aicommon.CapabilityInventoryPayloadFromItems(snapshot.Capabilities, cfg)
	_, _ = emitter.EmitSystemStructured(aicommon.CapabilityInventoryNodeID, payload)
}

func emitLegacyPerceptionEvents(cfg *aicommon.Config, emitter *aicommon.Emitter, snapshot *aicommon.SessionSnapshot) {
	if cfg == nil || snapshot == nil || snapshot.Perception == nil || emitter == nil {
		return
	}

	perception := snapshot.Perception
	if strings.TrimSpace(perception.Summary) != "" || len(perception.Topics) > 0 || len(perception.Keywords) > 0 {
		_, _ = emitter.EmitPerception(
			"perception",
			perception.Summary,
			perception.Topics,
			perception.Keywords,
			perception.Changed,
			perception.Confidence,
			perception.LastTrigger,
			perception.Epoch,
			perception.IntentShift,
		)
	}
	if matches := perception.CapabilityMatches; matches != nil {
		_, _ = emitter.EmitPerceptionCapabilities(
			"perception-capabilities",
			matches.Query,
			matches.MatchedToolNames,
			matches.MatchedForgeNames,
			matches.MatchedSkillNames,
			matches.MatchedFocusModeNames,
			matches.RecommendedCapabilities,
		)
	}
	if knowledge := perception.Knowledge; knowledge != nil && strings.TrimSpace(knowledge.Content) != "" {
		_, _ = emitter.EmitPerceptionKnowledge(
			"perception-knowledge",
			knowledge.Query,
			knowledge.KnowledgeBases,
			knowledge.Content,
		)
	}
}
