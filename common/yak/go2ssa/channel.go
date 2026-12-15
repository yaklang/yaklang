package go2ssa

import (
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A non-escaping channel allocated and used in a single block has a
// deterministic FIFO prefix. Other receives retain their channel input.
type localChannel struct {
	block        int64
	capacity     int64
	users        int
	pending      []int64
	closed       bool
	asynchronous bool
}

func (b *astbuilder) trackChannel(channel ssa.Value, capacity int64) {
	if capacity <= 0 || channel == nil || channel.GetType() == nil || channel.GetType().GetTypeKind() != ssa.ChanTypeKind {
		return
	}
	if b.channels == nil {
		b.channels = make(map[int64]*localChannel)
	}
	b.channels[channel.GetId()] = &localChannel{capacity: capacity, block: b.CurrentBlock.GetId()}
}

func (q *localChannel) pop() int64 {
	id := q.pending[0]
	if len(q.pending) == 1 {
		q.pending = q.pending[:0]
	} else {
		q.pending = q.pending[1:]
	}
	return id
}

func (b *astbuilder) localQueue(channel ssa.Value) *localChannel { return b.nextQueue(channel, 0) }

func (b *astbuilder) nextQueue(channel ssa.Value, added int) *localChannel {
	if b.channels == nil || channel == nil {
		return nil
	}
	id := channel.GetId()
	queue := b.channels[id]
	if queue == nil {
		return nil
	}
	if channel.Masked() || !localChannelOwner(channel, b.Function) || b.inSelect || !channelFollows(b.CurrentBlock, queue.block) || ssa.UserCount(channel) != queue.users+added {
		delete(b.channels, id)
		return nil
	}
	queue.block = b.CurrentBlock.GetId()
	queue.users++
	return queue
}

func (b *astbuilder) closeChannel(channel ssa.Value) {
	if q := b.localQueue(channel); q != nil {
		q.closed = true
	}
}

func (b *astbuilder) sendChannel(channel, value ssa.Value) ssa.Value {
	q := b.localQueue(channel)
	send := b.EmitBinOp(ssa.OpSend, channel, value)
	if q != nil {
		if q.asynchronous || q.closed || int64(len(q.pending)) >= q.capacity || send == nil {
			delete(b.channels, channel.GetId())
		} else {
			q.pending = append(q.pending, send.GetId())
		}
	}
	return send
}

func (b *astbuilder) receiveChannel(channel ssa.Value) ssa.Value {
	var message ssa.Value
	closedEmpty := false
	if q := b.localQueue(channel); q != nil {
		if len(q.pending) > 0 {
			message, _ = channel.GetValueById(q.pop())
		} else if q.closed {
			closedEmpty = true
		} else {
			delete(b.channels, channel.GetId())
		}
	}
	if message == nil && !closedEmpty && !b.inSelect {
		message = b.singleChannelSource(channel)
	}
	rec := b.EmitReceive(channel, message)
	if closedEmpty && rec != nil {
		var elemTyp ssa.Type = ssa.CreateAnyType()
		if channel != nil && channel.GetType() != nil {
			t := channel.GetType()
			for {
				if alias, ok := t.(*ssa.AliasType); ok && alias.GetType() != nil {
					t = alias.GetType()
					continue
				}
				break
			}
			if ct, ok := t.(*ssa.ChanType); ok && ct != nil && ct.Elem != nil {
				elemTyp = ct.Elem
			} else if objTyp := ssa.UnderlyingObjectType(t); objTyp != nil && objTyp.FieldType != nil {
				elemTyp = objTyp.FieldType
			}
		}
		if b.closedReceives == nil {
			b.closedReceives = make(map[int64]ssa.Type)
		}
		b.closedReceives[rec.GetId()] = elemTyp
	}
	return rec
}

// Nested lexical blocks form a single-predecessor chain. Never walk
// through a merge, a back edge or a different function to consume a value.
func channelFollows(block *ssa.BasicBlock, id int64) bool {
	for block != nil {
		if block.GetId() == id {
			return true
		}
		if len(block.Preds) != 1 || block.Preds[0] >= block.GetId() {
			return false
		}
		block, _ = block.GetBasicBlockByID(block.Preds[0])
	}
	return false
}

// Model a local helper only when the formal has one unconditional
// communication and the message can be resolved in this caller.
func (b *astbuilder) projectChannelCall(call *ssa.Call) {
	if call == nil || len(b.channels) == 0 || call.IsEllipsis {
		return
	}
	if len(call.Binding) > 0 {
		b.projectClosureSend(call)
	}
	for i, id := range call.Args {
		if b.channels[id] == nil {
			continue
		}
		actual, _ := call.GetValueById(id)
		queue := b.nextQueue(actual, 1)
		if queue == nil {
			continue
		}
		if queue.asynchronous || call.Async && len(queue.pending) > 0 || !b.applyDirectChannelCall(call, i, queue) {
			delete(b.channels, id)
		}
	}
}

func (b *astbuilder) applyDirectChannelCall(call *ssa.Call, i int, q *localChannel) bool {
	method, _ := call.GetValueById(call.Method)
	fn, ok := ssa.ToFunction(method)
	if ok && call.Async && !fn.IsExtern() && fn != b.Function && fn.GetProgram() == b.GetProgram() && !fn.IsFinished() {
		fn.LazyBuilder.Build()
	}
	if !ok || fn.IsExtern() || fn.GetProgram() != b.GetProgram() || !fn.IsFinished() || i >= len(fn.Params) || len(fn.Blocks) != 1 {
		return false
	}
	raw, _ := fn.GetValueById(fn.Params[i])
	p, ok := ssa.ToParameter(raw)
	if !ok || p.Masked() || p.IsMember() {
		return false
	}
	users, ok := p.UsersWithinLimit(1)
	if !ok || len(users) != 1 {
		return false
	}
	use := users[0]
	if op, ok := ssa.ToBinOp(use); ok && op.Op == ssa.OpSend && op.X == p.GetId() && !q.closed && int64(len(q.pending)) < q.capacity {
		id := channelArgument(call, fn, op.Y)
		if id <= 0 {
			return false
		}
		q.asynchronous = call.Async
		q.pending = append(q.pending, id)
		return true
	}
	if call.Async {
		return false
	}
	if r, ok := ssa.ToUnOp(use); ok && r.Op == ssa.OpChan && r.X == p.GetId() && len(q.pending) > 0 {
		message, ok := call.GetValueById(q.pop())
		if !ok {
			return false
		}
		call.BindInput(ssa.ChannelReceiveBinding(i), message)
		return true
	}
	return false
}

func channelArgument(call *ssa.Call, fn *ssa.Function, id int64) int64 {
	x, _ := fn.GetValueById(id)
	if param, ok := ssa.ToParameter(x); ok && !param.Masked() && param.GetFunc() == fn {
		if param.IsFreeValue {
			return call.Binding[param.GetName()]
		}
		slot := param.FormalParameterIndex
		if slot >= 0 && slot < len(call.Args) {
			return call.Args[slot]
		}
	}
	if c, ok := ssa.ToConstInst(x); ok && !c.Masked() {
		return c.GetId()
	}
	return 0
}

// A local record with no escaping users can hold another handle to the
// same channel. Reject external records and nested ownership.
func localChannelOwner(v ssa.Value, fn *ssa.Function) bool {
	if !v.IsMember() {
		return true
	}
	for _, pair := range ssa.GetObjectKeyPairs(v) {
		obj, ok := ssa.ToMake(pair.Object)
		if !ok || obj.GetFunc() != fn || obj.IsMember() || obj.HasUsers() {
			return false
		}
	}
	return true
}

// A direct call of a closure may be the only producer of its captured
// channel. Require a single, unconditional send from this lexical instance.
func (b *astbuilder) projectClosureSend(call *ssa.Call) {
	method, _ := call.GetValueById(call.Method)
	fn, ok := ssa.ToFunction(method)
	if !ok || fn.IsExtern() || fn.GetBlock() == nil || fn.GetBlock().GetFunc() != b.Function || len(fn.Params) != 0 || !fn.IsFinished() {
		return
	}
	for _, fid := range fn.FreeValues {
		raw, _ := fn.GetValueById(fid)
		free, ok := ssa.ToParameter(raw)
		if !ok || !free.IsFreeValue {
			continue
		}
		id := call.Binding[free.GetName()]
		q := b.channels[id]
		if q == nil || q.closed || q.asynchronous || len(q.pending) > 0 || q.users != 0 {
			continue
		}
		actual, _ := call.GetValueById(id)
		if actual == nil || !ssa.SameValue(free.GetDefault(), actual) || !ssa.HasUserID(actual, free.GetId()) {
			continue
		}
		users, ok := free.UsersWithinLimit(1)
		if !ok || len(users) != 1 {
			continue
		}
		send, ok := ssa.ToBinOp(users[0])
		if !ok || send.Op != ssa.OpSend || send.X != fid || !linearChannelBlock(send.GetBlock(), fn.EnterBlock) {
			continue
		}
		src := channelArgument(call, fn, send.Y)
		if src == 0 {
			if value, _ := send.GetValueById(send.Y); value != nil && value.GetFunc() == fn {
				src = send.GetId()
			}
		}
		if src == 0 || b.nextQueue(actual, 2) == nil {
			continue
		}
		q.users++
		q.asynchronous = call.Async
		q.pending = append(q.pending, src)
	}
}

func linearChannelBlock(block *ssa.BasicBlock, start int64) bool {
	for block != nil {
		if block.GetId() == start {
			return true
		}
		if len(block.Preds) != 1 || block.Preds[0] >= block.GetId() {
			return false
		}
		block, _ = block.GetBasicBlockByID(block.Preds[0])
		if block == nil || len(block.Succs) != 1 {
			return false
		}
	}
	return false
}

// Recover a single reaching message on paths where a FIFO cannot safely
// be shared between sibling branches. Join only a distinct send in each
// immediate predecessor, in CFG edge order.
func (b *astbuilder) singleChannelSource(channel ssa.Value) ssa.Value {
	if channel == nil || channel.Masked() {
		return nil
	}
	if call, ok := ssa.ToCall(channel); ok {
		return b.returnedChannelMessage(call)
	}
	ch, ok := ssa.ToMake(channel)
	if !ok || ch.GetFunc() != b.Function || !localChannelOwner(ch, b.Function) {
		return nil
	}
	users, ok := ch.UsersWithinLimit(64)
	if !ok || len(users) == 0 {
		return nil
	}
	inputs := make(ssa.Values, len(b.CurrentBlock.Preds))
	for _, user := range users {
		send, ok := ssa.ToBinOp(user)
		if !ok || send.Op != ssa.OpSend || send.X != ch.GetId() || send.GetBlock() == nil {
			return nil
		}
		if len(users) == 1 {
			return send
		}
		if len(inputs) != len(users) {
			return nil
		}
		found := false
		for i, id := range b.CurrentBlock.Preds {
			if id != send.GetBlock().GetId() {
				continue
			}
			if inputs[i] != nil {
				return nil
			}
			inputs[i], found = send, true
		}
		if !found {
			return nil
		}
	}
	return b.EmitPhi(b.nextGoStableName("channel_message"), inputs)
}

// A factory returning a freshly allocated buffer can have one known
// initial message. Bind its value to the actual for this particular call.
func (b *astbuilder) returnedChannelMessage(call *ssa.Call) ssa.Value {
	if call.Async || call.IsEllipsis || call.HasUsers() || call.IsMember() {
		return nil
	}
	method, _ := call.GetValueById(call.Method)
	fn, ok := ssa.ToFunction(method)
	if !ok || fn.IsExtern() || fn == b.Function || fn.GetProgram() != b.GetProgram() {
		return nil
	}
	if !fn.IsFinished() {
		fn.LazyBuilder.Build()
	}
	if !fn.IsFinished() || len(fn.Return) != 1 || len(fn.Blocks) != 1 {
		return nil
	}
	raw, _ := fn.GetValueById(fn.Return[0])
	ret, ok := ssa.ToReturn(raw)
	if !ok || len(ret.Results) != 1 {
		return nil
	}
	v, _ := ret.GetValueById(ret.Results[0])
	ch, ok := ssa.ToMake(v)
	if !ok || ch.GetFunc() != fn || ch.IsMember() || ch.Masked() || ch.GetType() == nil || ch.GetType().GetTypeKind() != ssa.ChanTypeKind {
		return nil
	}
	users, ok := ch.UsersWithinLimit(2)
	if !ok || len(users) != 2 {
		return nil
	}
	for _, user := range users {
		if send, ok := ssa.ToBinOp(user); ok && send.Op == ssa.OpSend && send.X == ch.GetId() {
			if id := channelArgument(call, fn, send.Y); id > 0 {
				value, _ := call.GetValueById(id)
				return value
			}
		}
	}
	return nil
}
