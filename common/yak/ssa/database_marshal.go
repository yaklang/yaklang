package ssa

import (
	"encoding/base64"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/go-funk"
	"github.com/yaklang/yaklang/common/utils"

	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func fetchIds(origin any) any {
	var ids []int64
	switch ret := origin.(type) {
	case []Instruction:
		ids = make([]int64, len(ret))
		for i := 0; i < len(ret); i++ {
			ids[i] = ret[i].GetId()
		}
		return ids
	case map[string]Value:
		params := make(map[string]any)
		for k, v := range ret {
			params[k] = v.GetId()
		}
		return params
	case map[string]*Variable:
		params := make(map[string]any)
		for k, v := range ret {
			params[k] = v.GetId()
		}
		return params
	case []SwitchLabel:
		results := make([]map[string]int64, len(ret))
		for i := 0; i < len(ret); i++ {
			results[i] = map[string]int64{
				"value": ret[i].Value,
				"dest":  ret[i].Dest,
			}
		}
		return results
	case []*Parameter:
		ids = make([]int64, len(ret))
		for i := 0; i < len(ret); i++ {
			ids[i] = ret[i].GetId()
		}
		return ids
	case []Value:
		ids = make([]int64, len(ret))
		for i := 0; i < len(ret); i++ {
			ids[i] = ret[i].GetId()
		}
		return ids
	case []int64:
		return ret
	default:
		t := reflect.TypeOf(origin).Kind()
		if t == reflect.Array || t == reflect.Slice {
			ids := make([]int64, 0, reflect.ValueOf(origin).Len())
			for i := 0; i < len(ids); i++ {
				ins, ok := reflect.ValueOf(origin).Index(i).Interface().(Instruction)
				if ok {
					ids[i] = ins.GetId()
				} else {
					ids[i] = 0
				}
			}
			return ids
		}
		log.Warnf("fetchIds: unknown type: %v", reflect.TypeOf(origin).String())
	}
	return ids
}

func marshalExtraInformation(raw Instruction) map[string]any {
	params := make(map[string]any)
	fillExtraInformation(raw, params)
	return params
}

func fillExtraInformation(raw Instruction, params map[string]any) {
	switch ret := raw.(type) {
	case *Function:
		params["params"] = fetchIds(ret.Params)
		params["param_length"] = ret.ParamLength
		if len(ret.PackageInputs) != 0 {
			params["package_inputs"] = maps.Clone(ret.PackageInputs)
		}
		// Multiple variable versions may have the same spelling. Keep
		// one ID in the legacy name map, using the lowest ID for stable
		// output, and preserve any remaining bindings separately.
		freeValues := make(map[string]int64, len(ret.FreeValues))
		var extras map[string][]int64
		for variable, id := range ret.FreeValues {
			name := variable.GetName()
			if first, ok := freeValues[name]; ok {
				if extras == nil {
					extras = make(map[string][]int64)
				}
				if first < id {
					first, id = id, first
				}
				extras[name] = append(extras[name], first)
			}
			freeValues[name] = id
		}
		params["free_values"] = freeValues
		if len(extras) > 0 {
			for _, ids := range extras {
				slices.Sort(ids)
			}
			params["free_value_versions"] = extras
		}
		params["current_blueprint"] = -1
		if ret.currentBlueprint != nil {
			typID := saveType(ret.currentBlueprint)
			params["current_blueprint"] = typID
		}
		params["is_method"] = ret.isMethod
		params["method_name"] = ret.methodName
		if ret.boundaryMeta != "" {
			params["boundary_meta"] = ret.boundaryMeta
		}
		params["parameter_members"] = fetchIds(ret.ParameterMembers)
		var sideEffects []map[string]any
		for _, se := range ret.SideEffects {
			element := map[string]any{
				"name":         se.Name,
				"verbose_name": se.VerboseName,
				"modify":       se.Modify,
				"forceCreate":  se.forceCreate,
				"kind":         se.Kind,
			}
			if se.MayWrite {
				element["may_write"] = true
			}
			if se.parameterMemberInner != nil {
				element["object_name"] = se.ObjectName
				if se.depth != 0 {
					element["member_depth"] = se.depth
				}
				element["member_call_kind"] = se.MemberCallKind
				element["member_call_object_index"] = se.MemberCallObjectIndex
				element["member_call_name"] = se.MemberCallObjectName
				if se.MemberCallKey > 0 {
					element["member_call_key"] = se.MemberCallKey
				}
			}
			sideEffects = append(sideEffects, element)
		}
		params["side_effect"] = sideEffects
		params["parent"] = ret.parent
		// if p := ret.GetParent(); p != nil {
		// 	params["parent"] = p.GetId()
		// }
		params["throws"] = fetchIds(ret.Throws)
		params["child_funcs"] = fetchIds(ret.ChildFuncs)
		params["return"] = fetchIds(ret.Return)
		params["blocks"] = fetchIds(ret.Blocks)
		params["enter_block"] = ret.EnterBlock
		params["exit_block"] = ret.ExitBlock
		params["defer_block"] = ret.DeferBlock
		var files [][2]string
		params["reference_files"] = files
		params["has_ellipsis"] = ret.hasEllipsis
	case *Assert:
		params["assert_condition_id"] = ret.Cond
		if ret.MsgValue > 0 {
			params["assert_message_id"] = ret.MsgValue
		}
		params["assert_message_string"] = ret.Msg
	case *BasicBlock:
		params["block_id"] = ret.GetId()
		params["block_name"] = ret.GetName()
		params["block_preds"] = fetchIds(ret.Preds)
		params["block_succs"] = fetchIds(ret.Succs)
		params["block_can_be_reached"] = ret.canBeReached
		// The compile may still update these three fields from another
		// goroutine while the block is written. Copy them under the block's
		// condition lock: SetConditionFromValue/SetConditionInstID take the
		// same shard, and json.Marshal later runs on the copy, not on the
		// live map.
		ret.conditionMu.Lock()
		if ret.ConditionInst > 0 {
			params["block_condition_inst"] = ret.ConditionInst
		}
		if len(ret.ConditionValues) > 0 {
			values := make([]int64, len(ret.ConditionValues))
			copy(values, ret.ConditionValues)
			params["block_condition_values"] = fetchIds(values)
		}
		if len(ret.ConditionMeta) > 0 {
			meta := make(map[string]any, len(ret.ConditionMeta))
			for k, v := range ret.ConditionMeta {
				meta[k] = v
			}
			params["block_condition_meta"] = meta
		}
		ret.conditionMu.Unlock()
		if ret.Condition > 0 {
			if ret.Condition > 0 {
				params["block_condition"] = ret.Condition
			} else {
				if condValue, ok := ret.GetValueById(ret.Condition); ok && condValue != nil {
					log.Warnf("strange things happening when marshal BasicBlock: invalid condition(%T: %v) ", ret.Condition, condValue.String())
				} else {
					log.Warnf("strange things happening when marshal BasicBlock: invalid condition(%T: nil) ", ret.Condition)
				}
			}
		}
		params["block_insts"] = fetchIds(ret.Insts)
		params["block_phis"] = fetchIds(ret.Phis)
		params["block_finish"] = ret.finish
		if ret.ScopeTable != nil {
			// params["block_scope_table"] = ret.ScopeTable.GetPersistentId()
		}
		params["block_parent"] = ret.Parent
		params["block_child"] = fetchIds(ret.Child)
	case *BinOp:
		params["binop_op"] = ret.Op
		if ret.X > 0 {
			params["binop_x"] = ret.X
		}
		if ret.Y > 0 {
			params["binop_y"] = ret.Y
		}
	case *Call:
		params["call_method"] = ret.Method
		params["call_args"] = ret.Args
		params["call_binding"] = ret.Binding
		params["call_arg_member"] = ret.ArgMember
		if len(ret.deferredMembers) != 0 {
			params["call_deferred_members"] = ret.deferredMembers
		}
		params["call_async"] = ret.Async
		params["call_unpack"] = ret.Unpack
		params["call_non_virtual"] = ret.IsNonVirtual
		if ret.IsSequenceFactory {
			params["call_sequence_factory"] = true
		}
		params["call_drop_error"] = ret.IsDropError
		params["call_ellipsis"] = ret.IsEllipsis
		//params["mark_parameter_member"] = fetchIds(ret.MarkParameterMember)
	case *ErrorHandler:
		// try-catch-finally-done
		params["errorhandler_try"] = ret.Try
		params["errorhandler_catch"] = fetchIds(ret.Catch)
		params["errorhandler_finally"] = ret.Final
		params["errorhandler_done"] = ret.Done
	case *ErrorCatch:
		params["errorcatch_exception"] = ret.Exception
		params["errorcatch_catch"] = ret.CatchBody
	case *ExternLib:
		// Name, opcode, and member relations use the generic instruction
		// record. This branch intentionally adds no extra fields and must
		// not warn: every persisted import otherwise repeats the same TBD.
	case *If:
		if ret.Cond > 0 {
			params["if_cond"] = ret.Cond
		}
		if ret.True > 0 {
			params["if_true"] = ret.True
		}
		if ret.False > 0 {
			params["if_false"] = ret.False
		}
	case *Jump:
		params["jump_to"] = ret.To
	case *Loop:
		params["loop_body"] = ret.Body
		if ret.Exit > 0 {
			params["loop_exit"] = ret.Exit
		}
		if ret.Init > 0 {
			params["loop_init"] = ret.Init
		}
		if ret.Cond > 0 {
			params["loop_cond"] = ret.Cond
		}
		if ret.Step > 0 {
			params["loop_step"] = ret.Step
		}
		if ret.Key > 0 {
			params["loop_key"] = ret.Key
		}
	case *Make:
		if ret.parentI > 0 {
			params["make_parent"] = ret.parentI
		}
		if ret.low > 0 {
			params["make_low"] = ret.low
		}
		if ret.high > 0 {
			params["make_high"] = ret.high
		}
		if ret.step > 0 {
			params["make_step"] = ret.step
		}
		if ret.Len > 0 {
			params["make_len"] = ret.Len
		}
		if ret.Cap > 0 {
			params["make_cap"] = ret.Cap
		}
	case *Next:
		if ret.Iter > 0 {
			params["next_iter"] = ret.Iter
		}
		params["next_in_next"] = ret.InNext
	case *Panic:
		params["panic_value"] = ret.Info
	case *Parameter:
		params["formalParam_is_freevalue"] = ret.IsFreeValue
		if ret.capture != captureLexical {
			params["formalParam_capture"] = int(ret.capture)
		}
		if ret.defaultValue > 0 {
			params["formalParam_default"] = ret.defaultValue
		}
		params["formalParam_index"] = ret.FormalParameterIndex
	case *ParameterMember:
		params["formalParamMember_index"] = ret.FormalParameterIndex
		// Reusing a projection requires both its root object and its depth.
		// Restore the same chain after eviction as while building in memory.
		if ret.ObjectName != "" {
			params["object_name"] = ret.ObjectName
		}
		if ret.depth != 0 {
			params["member_depth"] = ret.depth
		}
		params["member_call_kind"] = ret.MemberCallKind
		params["member_call_index"] = ret.MemberCallObjectIndex
		params["member_call_name"] = ret.MemberCallObjectName
		if ret.MemberCallKey > 0 {
			params["member_call_key"] = ret.MemberCallKey
		}
		// params["member_call_obj"] = ret.GetObject()
	case *Phi:
		params["phi_edges"] = ret.Edge
		if ret.SelectBranch > 0 {
			params["phi_select_branch"] = ret.SelectBranch
		}
		if len(ret.LoopCarriedEdges) > 0 {
			params["phi_loop_carried_edges"] = ret.LoopCarriedEdges
		}
		if ret.CFGEntryBasicBlock > 0 {
			params["cfg_entry"] = ret.CFGEntryBasicBlock
		}
	case *Return:
		params["return_results"] = ret.Results
	case *SideEffect:
		params["sideEffect_call"] = ret.CallSite
		params["sideEffect_value"] = ret.Value
	case *Switch:
		if ret.Cond > 0 {
			params["switch_cond"] = ret.Cond
		}
		params["switch_label"] = fetchIds(ret.Label)
	case *TypeCast:
		if ret.Value > 0 {
			params["typecast_value"] = ret.Value
		}
	case *TypeValue:
		// nothing to do
	case *UnOp:
		params["unop_op"] = ret.Op
		if ret.Message > 0 {
			params["unop_message"] = ret.Message
		}
		if ret.X > 0 {
			params["unop_x"] = ret.X
		}
	case *Undefined:
		params["undefined_kind"] = ret.Kind
	case *ConstInst:
		// A normal const's text lives once, in ir_const_pool_v1, and the IR row
		// references it by const_id. Placeholder consts are member-call keys,
		// are never searched, and stay inline.
		// The pool identity is shared across integer widths. Keep the
		// original scalar type on the instruction, including member keys,
		// without duplicating the literal or changing existing pool IDs.
		switch raw := ret.GetRawValue().(type) {
		case int, int8, int16, int32, uint, uint8, uint16, uint32, uint64, float32:
			params["const_number_type"] = reflect.TypeOf(raw).Name()
		}
		if ret.ConstType != ConstTypeNormal {
			raw := ret.Const.GetRawValue()
			params["const_value"] = raw
			// JSON preserves escaped NULs but substitutes invalid UTF-8.
			if text, ok := raw.(string); ok && !utf8.ValidString(text) {
				params["const_bytes"] = base64.StdEncoding.EncodeToString([]byte(text))
			}
			// Extra info is JSON. An untyped number is decoded as float64,
			// losing its integer kind and possibly its low bits. Keep the
			// old field for older readers and tag only exact integer keys.
			if bits, negative, ok := ret.Const.decodeInt(); ok {
				if negative {
					params["const_integer"] = strconv.FormatInt(int64(bits), 10)
				} else {
					params["const_integer"] = strconv.FormatUint(bits, 10)
				}
			}
		}
		if ret.Unary != 0 {
			params["const_unary"] = ret.Unary
		}
		if ret.isIdentify {
			params["const_identify"] = true
		}
		if ret.Origin > 0 {
			params["const_origin"] = ret.Origin
		}
	default:
		log.Warnf("marshalExtraInformation: unknown type: %v", reflect.TypeOf(raw).String())
	}
}

// parseSwitchLabelsFromExtra unmarshals switch_label from DB/JSON where the slice
// element type may be map[string]any (JSON) rather than []map[string]int64.
func parseSwitchLabelsFromExtra(labels any) []SwitchLabel {
	if labels == nil {
		return nil
	}
	toLabel := func(m map[string]any) (SwitchLabel, bool) {
		if m == nil {
			return SwitchLabel{}, false
		}
		return SwitchLabel{
			Value: int64(utils.InterfaceToInt(m["value"])),
			Dest:  int64(utils.InterfaceToInt(m["dest"])),
		}, true
	}
	switch sl := labels.(type) {
	case []map[string]int64:
		out := make([]SwitchLabel, len(sl))
		for i, label := range sl {
			out[i] = SwitchLabel{Value: label["value"], Dest: label["dest"]}
		}
		return out
	case []map[string]any:
		out := make([]SwitchLabel, 0, len(sl))
		for _, m := range sl {
			if l, ok := toLabel(m); ok {
				out = append(out, l)
			}
		}
		return out
	case []any:
		out := make([]SwitchLabel, 0, len(sl))
		for _, item := range sl {
			switch m := item.(type) {
			case map[string]any:
				if l, ok := toLabel(m); ok {
					out = append(out, l)
				}
			case map[string]int64:
				out = append(out, SwitchLabel{Value: m["value"], Dest: m["dest"]})
			}
		}
		return out
	default:
		return nil
	}
}

func unmarshalExtraInformation(cache *ProgramCache, inst Instruction, ir *ssadb.IrCode) {
	params := ir.GetExtraInfo()
	if len(ir.Variable) > 0 || params["variable_names"] != nil {
		if value, ok := ToValue(inst); ok {
			restoreStoredVariables(cache, value, ir, params)
		}
	}
	switch ret := inst.(type) {
	case *Assert:
		ret.Cond = utils.MapGetInt64(params, "assert_condition_id")
		ret.MsgValue = utils.MapGetInt64(params, "assert_message_id")
		ret.Msg = utils.MapGetString(params, "assert_message_string")
	case *BasicBlock:
		ret.Preds = utils.MapGetInt64Slice(params, "block_preds")
		ret.Succs = utils.MapGetInt64Slice(params, "block_succs")
		ret.ConditionInst = utils.MapGetInt64(params, "block_condition_inst")
		ret.ConditionValues = utils.MapGetInt64Slice(params, "block_condition_values")
		ret.ConditionMeta = utils.MapGetMapRaw(params, "block_condition_meta")
		ret.Condition = utils.MapGetInt64(params, "block_condition")
		if len(ret.ConditionValues) == 0 && ret.Condition > 0 {
			ret.ConditionValues = []int64{ret.Condition}
		}
		if ret.ConditionInst <= 0 && ret.Condition > 0 {
			ret.ConditionInst = ret.Condition
		}
		if ret.ConditionMeta == nil {
			ret.ConditionMeta = map[string]any{}
		}
		if _, ok := ret.ConditionMeta["schema_version"]; !ok {
			ret.ConditionMeta["schema_version"] = 1
		}
		ret.canBeReached = BasicBlockReachableKind(utils.MapGetInt(params, "block_can_be_reached"))
		ret.Insts = utils.MapGetInt64Slice(params, "block_insts")
		ret.Phis = utils.MapGetInt64Slice(params, "block_phis")
		ret.finish = utils.MapGetBool(params, "block_finish")
		ret.Parent = utils.MapGetInt64(params, "block_parent")
		ret.Child = utils.MapGetInt64Slice(params, "block_child")
	case *BinOp:
		ret.Op = BinaryOpcode(params["binop_op"].(string))
		ret.X = utils.MapGetInt64(params, "binop_x")
		ret.Y = utils.MapGetInt64(params, "binop_y")
	case *Call:
		ret.Method = utils.MapGetInt64(params, "call_method")
		ret.Args = utils.MapGetInt64Slice(params, "call_args")
		ret.ArgMember = utils.MapGetInt64Slice(params, "call_arg_member")
		ret.deferredMembers = utils.MapGetInt64Slice(params, "call_deferred_members")
		ret.Binding = utils.MapGetMapStringInt64(params, "call_binding")
		ret.Async = utils.MapGetBool(params, "call_async")
		ret.Unpack = utils.MapGetBool(params, "call_unpack")
		ret.IsNonVirtual = utils.MapGetBool(params, "call_non_virtual")
		ret.IsSequenceFactory = utils.MapGetBool(params, "call_sequence_factory")
		ret.IsDropError = utils.MapGetBool(params, "call_drop_error")
		ret.IsEllipsis = utils.MapGetBool(params, "call_ellipsis")
	case *Next:
		ret.InNext = utils.MapGetBool(params, "next_item")
		ret.Iter = utils.MapGetInt64(params, "next_iter")
	case *Panic:
		ret.Info = utils.MapGetInt64(params, "panic_value")
	case *Parameter:
		ret.IsFreeValue = utils.MapGetBool(params, "formalParam_is_freevalue")
		ret.capture = captureBinding(utils.MapGetInt(params, "formalParam_capture"))
		ret.defaultValue = utils.MapGetInt64(params, "formalParam_default")
		ret.FormalParameterIndex = utils.MapGetInt(params, "formalParam_index")
	case *ParameterMember:
		ret.FormalParameterIndex = utils.MapGetInt(params, "formalParamMember_index")
		ret.ObjectName = utils.MapGetString(params, "object_name")
		ret.depth = uint8(utils.MapGetInt(params, "member_depth"))
		ret.MemberCallKind = ParameterMemberCallKind(utils.MapGetInt(params, "member_call_kind"))
		ret.MemberCallObjectIndex = utils.MapGetInt(params, "member_call_index")
		ret.MemberCallObjectName = utils.MapGetString(params, "member_call_name")
		ret.MemberCallKey = utils.MapGetInt64(params, "member_call_key")
	case *Phi:
		ret.Edge = utils.MapGetInt64Slice(params, "phi_edges")
		ret.SelectBranch = utils.MapGetInt64(params, "phi_select_branch")
		ret.LoopCarriedEdges = utils.MapGetInt64Slice(params, "phi_loop_carried_edges")
		ret.CFGEntryBasicBlock = utils.MapGetInt64(params, "cfg_entry")
	case *Return:
		ret.Results = utils.MapGetInt64Slice(params, "return_results")
	case *SideEffect:
		ret.CallSite = utils.MapGetInt64(params, "sideEffect_call")
		ret.Value = utils.MapGetInt64(params, "sideEffect_value")
	case *UnOp:
		ret.Op = UnaryOpcode(utils.MapGetString(params, "unop_op"))
		ret.Message = utils.MapGetInt64(params, "unop_message")
		ret.X = utils.MapGetInt64(params, "unop_x")
	case *Undefined:
		ret.Kind = UndefinedKind(utils.MapGetInt(params, "undefined_kind"))
	case *ErrorHandler:
		ret.Try = utils.MapGetInt64(params, "errorhandler_try")
		ret.Catch = utils.MapGetInt64Slice(params, "errorhandler_catch")
		ret.Final = utils.MapGetInt64(params, "errorhandler_finally")
		ret.Done = utils.MapGetInt64(params, "errorhandler_done")
	case *ErrorCatch:
		ret.Exception = utils.MapGetInt64(params, "errorcatch_exception")
		ret.CatchBody = utils.MapGetInt64(params, "errorcatch_catch")
	case *Jump:
		ret.To = utils.MapGetInt64(params, "jump_to")
	case *ConstInst:
		// A normal const's text lives once in the pool; the row carries only
		// const_id. GetIrConstValue answers from the program's short-const
		// cache, so this is a map lookup unless the value is long.
		raw := params["const_value"]
		if encoded, ok := params["const_bytes"].(string); ok && ir.ConstID == 0 {
			if decoded, err := base64.StdEncoding.DecodeString(encoded); err == nil {
				raw = string(decoded)
			}
		}
		if ir.ConstID != 0 {
			var db *gorm.DB
			if cache != nil {
				db = cache.db
			}
			if value := ssadb.GetIrConstValue(db, ir.ProgramName, ir.ConstID); value != nil {
				raw = value.Raw()
			}
		} else if text, ok := params["const_integer"].(string); ok && ir.ConstType == string(ConstTypePlaceholder) {
			if n, err := strconv.ParseInt(text, 10, 64); err == nil {
				raw = n
			} else if n, err := strconv.ParseUint(text, 10, 64); err == nil {
				raw = n
			}
		}
		if kind, ok := params["const_number_type"].(string); ok {
			raw = restoreNumberType(raw, kind)
		}
		c := newConstByMap(raw)
		if c == nil {
			c = newConstCreate(raw)
		}
		ret.Const = c
		ret.ConstType = ConstType(ir.ConstType)
		if ret.ConstType == "" {
			ret.ConstType = ConstTypeNormal
		}
		ret.Unary = utils.MapGetInt(params, "const_unary")
		ret.isIdentify = utils.MapGetBool(params, "const_identify")
		ret.Origin = utils.MapGetInt64(params, "const_origin")
	case *If:
		ret.Cond = utils.MapGetInt64(params, "if_cond")
		ret.True = utils.MapGetInt64(params, "if_true")
		ret.False = utils.MapGetInt64(params, "if_false")
	case *Loop:
		ret.Body = utils.MapGetInt64(params, "loop_body")
		ret.Exit = utils.MapGetInt64(params, "loop_exit")
		ret.Init = utils.MapGetInt64(params, "loop_init")
		ret.Cond = utils.MapGetInt64(params, "loop_cond")
		ret.Step = utils.MapGetInt64(params, "loop_step")
		ret.Key = utils.MapGetInt64(params, "loop_key")
	case *Switch:
		ret.Cond = utils.MapGetInt64(params, "switch_cond")
		if labels, ok := params["switch_label"]; ok {
			parsed := parseSwitchLabelsFromExtra(labels)
			if len(parsed) == 0 && labels != nil {
				log.Warnf("switch_label could not be parsed (type %T): %v", labels, labels)
			}
			ret.Label = parsed
		}
	case *Make:
		ret.parentI = utils.MapGetInt64(params, "make_parent")
		ret.low = utils.MapGetInt64(params, "make_low")
		ret.high = utils.MapGetInt64(params, "make_high")
		ret.step = utils.MapGetInt64(params, "make_step")
		ret.Len = utils.MapGetInt64(params, "make_len")
		ret.Cap = utils.MapGetInt64(params, "make_cap")
	case *Function:
		ret.Params = utils.MapGetInt64Slice(params, "params")
		ret.ParamLength = utils.MapGetInt(params, "param_length")
		if _, ok := params["package_inputs"]; ok {
			ret.PackageInputs = utils.MapGetMapStringInt64(params, "package_inputs")
		}
		ret.isMethod = utils.MapGetBool(params, "is_method")
		ret.methodName = utils.MapGetString(params, "method_name")
		ret.boundaryMeta = utils.MapGetString(params, "boundary_meta")
		free_values := utils.MapGetMapStringInt64(params, "free_values")
		if ret.FreeValues == nil {
			ret.FreeValues = make(map[*Variable]int64)
		}
		progName := ""
		if cache != nil && cache.program != nil {
			progName = cache.program.GetProgramName()
		}
		restoreCapture := func(name string, id int64) {
			variable := newDatabaseVariable(cache, id, name, progName)
			RestoreVariableFinish(variable)
			ret.FreeValues[variable] = id
		}
		for k, v := range free_values {
			restoreCapture(k, v)
		}
		if versions, ok := params["free_value_versions"].(map[string]any); ok {
			for name := range versions {
				for _, id := range utils.MapGetInt64Slice(versions, name) {
					restoreCapture(name, id)
				}
			}
		}
		ret.ParameterMembers = utils.MapGetInt64Slice(params, "parameter_members")

		currentBlueprint := utils.MapGetInt64(params, "current_blueprint")
		if currentBlueprint != -1 {
			typ := GetTypeFromDB(cache, currentBlueprint)
			blueprint, ok := ToBluePrintType(typ)
			if ok {
				ret.currentBlueprint = blueprint
			}
		}
		if ses := params["side_effect"]; ses != nil && funk.IsIteratee(ses) {
			var se []*FunctionSideEffect
			funk.ForEach(params["side_effect"], func(a any) {
				ins := &FunctionSideEffect{parameterMemberInner: &parameterMemberInner{}}
				extra := utils.InterfaceToGeneralMap(a)
				// name / verbose_name / modified / forcecreate
				ins.Name = utils.MapGetString(extra, "name")
				ins.VerboseName = utils.MapGetString(extra, "verbose_name")
				ins.Modify = utils.MapGetInt64(extra, "modify")
				ins.forceCreate = utils.MapGetBool(extra, "forceCreate")
				ins.MayWrite = utils.MapGetBool(extra, "may_write")
				ins.Kind = SwitchSideEffectKind(utils.MapGetString(extra, "kind"))
				ins.ObjectName = utils.MapGetString(extra, "object_name")
				ins.depth = uint8(utils.MapGetInt(extra, "member_depth"))
				ins.MemberCallKind = ParameterMemberCallKind(utils.MapGetInt(extra, "member_call_kind"))
				ins.MemberCallObjectIndex = utils.MapGetInt(extra, "member_call_object_index")
				ins.MemberCallObjectName = utils.MapGetString(extra, "member_call_name")
				if extra["member_call_key"] != nil {
					ins.MemberCallKey = utils.MapGetInt64(extra, "member_call_key")
				}
				se = append(se, ins)
			})
			ret.SideEffects = se
		}
		// ExtraInformation goes through JSON, so numbers need not be int64.
		ret.parent = utils.MapGetInt64(params, "parent")
		ret.Throws = utils.MapGetInt64Slice(params, "throws")
		ret.ChildFuncs = utils.MapGetInt64Slice(params, "child_funcs")
		ret.Return = utils.MapGetInt64Slice(params, "return")
		ret.Blocks = utils.MapGetInt64Slice(params, "blocks")
		ret.EnterBlock = utils.MapGetInt64(params, "enter_block")
		ret.ExitBlock = utils.MapGetInt64(params, "exit_block")
		ret.DeferBlock = utils.MapGetInt64(params, "defer_block")

		if hasEllipsis, ok := params["has_ellipsis"].(bool); ok {
			ret.hasEllipsis = hasEllipsis
		}
	case *ExternLib:

	case *TypeCast:
		ret.Value = utils.MapGetInt64(params, "typecast_value")

	default:
		// log.Warnf("unmarshalExtraInformation: unknown type: %v", reflect.TypeOf(inst).String())
	}
}

// Old rows carry no width. Ignore an unknown or inconsistent tag rather
// than narrowing an out-of-range value, including on 32-bit hosts.
func restoreNumberType(raw any, kind string) any {
	switch kind {
	case "int":
		return exactInteger[int](raw)
	case "int8":
		return exactInteger[int8](raw)
	case "int16":
		return exactInteger[int16](raw)
	case "int32":
		return exactInteger[int32](raw)
	case "uint":
		return exactInteger[uint](raw)
	case "uint8":
		return exactInteger[uint8](raw)
	case "uint16":
		return exactInteger[uint16](raw)
	case "uint32":
		return exactInteger[uint32](raw)
	case "uint64":
		return exactInteger[uint64](raw)
	case "float32":
		if f, ok := raw.(float64); ok {
			return float32(f)
		}
	}
	return raw
}

func exactInteger[T int | int8 | int16 | int32 | uint | uint8 | uint16 | uint32 | uint64](raw any) any {
	switch v := raw.(type) {
	case int64:
		if n := T(v); (n < 0) == (v < 0) && int64(n) == v {
			return n
		}
	case uint64:
		if n := T(v); n >= 0 && uint64(n) == v {
			return n
		}
	}
	return raw
}
