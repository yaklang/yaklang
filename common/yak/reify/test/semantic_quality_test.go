package test

import (
	"context"
	"os"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core/structrecover"
)

type expectedField struct {
	offset   int64
	size     int64
	kind     structrecover.Kind
	name     string
	pointee  string
	unsigned bool
	nested   []expectedField
}

type qualitySample struct {
	name          string
	binaryEnv     string
	function      string
	size          int64
	expectedTotal int
	fields        []expectedField
	// partial marks a type whose listed fields are the ones this method
	// exposes, not the whole type. Extra recovered fields are expected and are
	// not scored as mismatches.
	partial bool
	// maxRecovered bounds a partial view so a foreign class cannot enlarge it.
	maxRecovered int
	// classScope lifts every method of the focused C++ class.
	classScope bool
}

func qualitySamples() []qualitySample {
	fileinfo := []expectedField{
		{offset: 0, size: 8, kind: structrecover.KindPointer, name: "name", pointee: "char"},
		{offset: 8, size: 8, kind: structrecover.KindPointer, name: "linkname", pointee: "char"},
		{offset: 16, size: 8, kind: structrecover.KindPointer, name: "absolute_name", pointee: "char"},
		{offset: 24, size: 144, kind: structrecover.KindStruct, name: "stat", nested: []expectedField{
			{offset: 0, size: 8, kind: structrecover.KindInt, name: "st_dev", unsigned: true},
			{offset: 8, size: 8, kind: structrecover.KindInt, name: "st_ino", unsigned: true},
			{offset: 16, size: 8, kind: structrecover.KindInt, name: "st_nlink", unsigned: true},
			{offset: 24, size: 4, kind: structrecover.KindInt, name: "st_mode", unsigned: true},
			{offset: 28, size: 4, kind: structrecover.KindInt, name: "st_uid", unsigned: true},
			{offset: 32, size: 4, kind: structrecover.KindInt, name: "st_gid", unsigned: true},
			{offset: 36, size: 4, kind: structrecover.KindInt, name: "__pad0"},
			{offset: 40, size: 8, kind: structrecover.KindInt, name: "st_rdev", unsigned: true},
			{offset: 48, size: 8, kind: structrecover.KindInt, name: "st_size"},
			{offset: 56, size: 8, kind: structrecover.KindInt, name: "st_blksize"},
			{offset: 64, size: 8, kind: structrecover.KindInt, name: "st_blocks"},
			{offset: 72, size: 16, kind: structrecover.KindStruct, name: "st_atim", nested: []expectedField{
				{offset: 0, size: 8, kind: structrecover.KindInt, name: "tv_sec"},
				{offset: 8, size: 8, kind: structrecover.KindInt, name: "tv_nsec"},
			}},
			{offset: 88, size: 16, kind: structrecover.KindStruct, name: "st_mtim", nested: []expectedField{
				{offset: 0, size: 8, kind: structrecover.KindInt, name: "tv_sec"},
				{offset: 8, size: 8, kind: structrecover.KindInt, name: "tv_nsec"},
			}},
			{offset: 104, size: 16, kind: structrecover.KindStruct, name: "st_ctim", nested: []expectedField{
				{offset: 0, size: 8, kind: structrecover.KindInt, name: "tv_sec"},
				{offset: 8, size: 8, kind: structrecover.KindInt, name: "tv_nsec"},
			}},
			{offset: 120, size: 8, kind: structrecover.KindArray, name: "__glibc_reserved", unsigned: true},
		}},
		{offset: 168, size: 4, kind: structrecover.KindInt, name: "filetype"},
		{offset: 196, size: 4, kind: structrecover.KindInt, name: "quoted"},
		{offset: 200, size: 8, kind: structrecover.KindInt, name: "width", unsigned: true},
	}
	commit := []expectedField{
		{offset: 0, size: 44, kind: structrecover.KindStruct, name: "object", nested: []expectedField{
			{offset: 0, size: 4, kind: structrecover.KindInt, name: "parsed_type", unsigned: true},
			{offset: 4, size: 4, kind: structrecover.KindInt, name: "flags", unsigned: true},
			{offset: 8, size: 1, kind: structrecover.KindArray, name: "hash", unsigned: true},
			{offset: 40, size: 4, kind: structrecover.KindInt, name: "algo", unsigned: true},
		}},
		{offset: 48, size: 8, kind: structrecover.KindInt, name: "date"},
		{offset: 56, size: 8, kind: structrecover.KindPointer, name: "parents", pointee: "struct commit_list"},
		{offset: 64, size: 8, kind: structrecover.KindPointer, name: "maybe_tree", pointee: "struct tree"},
		{offset: 72, size: 4, kind: structrecover.KindInt, name: "index", unsigned: true},
	}
	return []qualitySample{
		{name: "ls-fileinfo", binaryEnv: "REIFY_LS_BINARY", function: "print_dir", size: 208, expectedTotal: 28, fields: fileinfo},
		{name: "git-commit", binaryEnv: "REIFY_GIT_BINARY", function: "parse_commit_buffer", size: 80, expectedTotal: 9, fields: commit},
		// The class-scope expansion lifts every node::Environment method and
		// unions their this views. Every field below is a top-level member of the
		// class layout, and the observed access proves the member is touched.
		// The class-scope expansion lifts every node::Environment method,
		// including constructors, destructors and const methods, and follows
		// RTTI to the base classes. The this views union into one layout: every
		// field below is a top-level member of the class, and the observed
		// access proves the member is touched.
		{name: "node-environment", binaryEnv: "REIFY_NODE_BINARY", function: "_ZN4node11Environment6GetNowEv", size: 3272, expectedTotal: 103, partial: true, classScope: true, maxRecovered: 103, fields: []expectedField{
			{offset: 8, size: 56, kind: structrecover.KindStruct, name: "hash_to_module_map"},
			{offset: 64, size: 24, kind: structrecover.KindStruct, name: "evp_md_cache"},
			{offset: 88, size: 56, kind: structrecover.KindStruct, name: "alias_to_md_id_map"},
			{offset: 144, size: 24, kind: structrecover.KindStruct, name: "supported_hash_algorithms"},
			{offset: 168, size: 8, kind: structrecover.KindPointer, name: "temporary_required_module_facade_original"},
			{offset: 176, size: 24, kind: structrecover.KindStruct, name: "loaded_addons_"},
			{offset: 200, size: 8, kind: structrecover.KindPointer, name: "isolate_"},
			{offset: 208, size: 8, kind: structrecover.KindPointer, name: "isolate_data_"},
			{offset: 216, size: 1, kind: structrecover.KindInt, unsigned: true, name: "env_handle_initialized_"},
			{offset: 224, size: 152, kind: structrecover.KindStruct, name: "timer_handle_"},
			{offset: 376, size: 120, kind: structrecover.KindStruct, name: "immediate_check_handle_"},
			{offset: 496, size: 120, kind: structrecover.KindStruct, name: "immediate_idle_handle_"},
			{offset: 616, size: 120, kind: structrecover.KindStruct, name: "idle_prepare_handle_"},
			{offset: 736, size: 120, kind: structrecover.KindStruct, name: "idle_check_handle_"},
			{offset: 856, size: 128, kind: structrecover.KindStruct, name: "task_queues_async_"},
			{offset: 984, size: 8, kind: structrecover.KindPointer, name: "task_queues_async_refs_"},
			{offset: 992, size: 1, kind: structrecover.KindInt, unsigned: true, name: "is_stopping_"},
			{offset: 993, size: 1, kind: structrecover.KindInt, unsigned: true, name: "can_call_into_js_"},
			{offset: 1000, size: 304, kind: structrecover.KindStruct, name: "async_hooks_"},
			{offset: 1304, size: 64, kind: structrecover.KindStruct, name: "immediate_info_"},
			{offset: 1368, size: 56, kind: structrecover.KindStruct, name: "timeout_info_"},
			{offset: 1424, size: 64, kind: structrecover.KindStruct, name: "tick_info_"},
			{offset: 1488, size: 64, kind: structrecover.KindStruct, name: "permission_"},
			{offset: 1552, size: 8, kind: structrecover.KindInt, unsigned: true, name: "timer_base_"},
			{offset: 1560, size: 16, kind: structrecover.KindStruct, name: "env_vars_"},
			{offset: 1576, size: 1, kind: structrecover.KindInt, unsigned: true, name: "printed_error_"},
			{offset: 1577, size: 1, kind: structrecover.KindInt, unsigned: true, name: "trace_sync_io_"},
			{offset: 1578, size: 1, kind: structrecover.KindInt, unsigned: true, name: "emit_env_nonstring_warning_"},
			{offset: 1579, size: 1, kind: structrecover.KindInt, unsigned: true, name: "emit_err_name_warning_"},
			{offset: 1580, size: 1, kind: structrecover.KindInt, unsigned: true, name: "emit_filehandle_warning_"},
			{offset: 1581, size: 1, kind: structrecover.KindInt, unsigned: true, name: "source_maps_enabled_"},
			{offset: 1584, size: 8, kind: structrecover.KindInt, unsigned: true, name: "async_callback_scope_depth_"},
			{offset: 1592, size: 24, kind: structrecover.KindStruct, name: "destroy_async_id_list_"},
			{offset: 1616, size: 56, kind: structrecover.KindStruct, name: "shadow_realms_"},
			{offset: 1672, size: 8, kind: structrecover.KindPointer, name: "coverage_connection_"},
			{offset: 1680, size: 8, kind: structrecover.KindPointer, name: "cpu_profiler_connection_"},
			{offset: 1688, size: 32, kind: structrecover.KindStruct, name: "coverage_directory_"},
			{offset: 1720, size: 32, kind: structrecover.KindStruct, name: "cpu_prof_dir_"},
			{offset: 1752, size: 32, kind: structrecover.KindStruct, name: "cpu_prof_name_"},
			{offset: 1784, size: 8, kind: structrecover.KindInt, unsigned: true, name: "cpu_prof_interval_"},
			{offset: 1792, size: 8, kind: structrecover.KindPointer, name: "heap_profiler_connection_"},
			{offset: 1800, size: 32, kind: structrecover.KindStruct, name: "heap_prof_dir_"},
			{offset: 1832, size: 32, kind: structrecover.KindStruct, name: "heap_prof_name_"},
			{offset: 1864, size: 8, kind: structrecover.KindInt, unsigned: true, name: "heap_prof_interval_"},
			{offset: 1872, size: 8, kind: structrecover.KindPointer, name: "compile_cache_handler_"},
			{offset: 1880, size: 16, kind: structrecover.KindStruct, name: "options_"},
			{offset: 1896, size: 16, kind: structrecover.KindStruct, name: "inspector_host_port_"},
			{offset: 1912, size: 24, kind: structrecover.KindStruct, name: "exec_argv_"},
			{offset: 1936, size: 24, kind: structrecover.KindStruct, name: "argv_"},
			{offset: 1960, size: 32, kind: structrecover.KindStruct, name: "exec_path_"},
			{offset: 1992, size: 1, kind: structrecover.KindInt, unsigned: true, name: "is_in_heapsnapshot_heap_limit_callback_"},
			{offset: 1996, size: 4, kind: structrecover.KindInt, name: "heap_limit_snapshot_taken_"},
			{offset: 2000, size: 4, kind: structrecover.KindInt, name: "heap_snapshot_near_heap_limit_"},
			{offset: 2004, size: 1, kind: structrecover.KindInt, unsigned: true, name: "heapsnapshot_near_heap_limit_callback_added_"},
			{offset: 2008, size: 4, kind: structrecover.KindInt, unsigned: true, name: "module_id_counter_"},
			{offset: 2012, size: 4, kind: structrecover.KindInt, unsigned: true, name: "script_id_counter_"},
			{offset: 2016, size: 4, kind: structrecover.KindInt, unsigned: true, name: "function_id_counter_"},
			{offset: 2020, size: 4, kind: structrecover.KindInt, unsigned: true, name: "trace_promise_id_counter_"},
			{offset: 2024, size: 56, kind: structrecover.KindStruct, name: "exit_info_"},
			{offset: 2080, size: 56, kind: structrecover.KindStruct, name: "should_abort_on_uncaught_toggle_"},
			{offset: 2136, size: 4, kind: structrecover.KindInt, name: "should_not_abort_scope_counter_"},
			{offset: 2144, size: 8, kind: structrecover.KindStruct, name: "trace_state_observer_"},
			{offset: 2152, size: 56, kind: structrecover.KindStruct, name: "stream_base_state_"},
			{offset: 2208, size: 8, kind: structrecover.KindStruct, name: "time_origin_"},
			{offset: 2216, size: 8, kind: structrecover.KindStruct, name: "time_origin_timestamp_"},
			{offset: 2224, size: 8, kind: structrecover.KindStruct, name: "environment_start_"},
			{offset: 2232, size: 8, kind: structrecover.KindStruct, name: "performance_state_"},
			{offset: 2240, size: 1, kind: structrecover.KindInt, unsigned: true, name: "has_serialized_options_"},
			{offset: 2248, size: 8, kind: structrecover.KindStruct, name: "flags_"},
			{offset: 2256, size: 8, kind: structrecover.KindStruct, name: "thread_id_"},
			{offset: 2264, size: 32, kind: structrecover.KindStruct, name: "thread_name_"},
			{offset: 2296, size: 56, kind: structrecover.KindStruct, name: "sub_worker_contexts_"},
			{offset: 2352, size: 8, kind: structrecover.KindPointer, name: "inspector_agent_"},
			{offset: 2360, size: 1, kind: structrecover.KindInt, unsigned: true, name: "is_in_inspector_console_call_"},
			{offset: 2368, size: 24, kind: structrecover.KindStruct, name: "deserialize_requests_"},
			{offset: 2392, size: 16, kind: structrecover.KindStruct, name: "cleanable_queue_"},
			{offset: 2408, size: 16, kind: structrecover.KindStruct, name: "handle_wrap_queue_"},
			{offset: 2424, size: 16, kind: structrecover.KindStruct, name: "req_wrap_queue_"},
			{offset: 2440, size: 4, kind: structrecover.KindInt, name: "handle_cleanup_waiting_"},
			{offset: 2444, size: 4, kind: structrecover.KindInt, name: "request_waiting_"},
			{offset: 2448, size: 84, kind: structrecover.KindStruct, name: "enabled_debug_list_"},
			{offset: 2536, size: 24, kind: structrecover.KindStruct, name: "contexts_"},
			{offset: 2560, size: 24, kind: structrecover.KindStruct, name: "extra_linked_bindings_"},
			{offset: 2584, size: 40, kind: structrecover.KindStruct, name: "extra_linked_bindings_mutex_"},
			{offset: 2624, size: 24, kind: structrecover.KindStruct, name: "at_exit_functions_"},
			{offset: 2648, size: 24, kind: structrecover.KindStruct, name: "native_immediates_"},
			{offset: 2672, size: 40, kind: structrecover.KindStruct, name: "native_immediates_threadsafe_mutex_"},
			{offset: 2712, size: 24, kind: structrecover.KindStruct, name: "native_immediates_threadsafe_"},
			{offset: 2736, size: 24, kind: structrecover.KindStruct, name: "native_immediates_interrupts_"},
			{offset: 2760, size: 1, kind: structrecover.KindInt, unsigned: true, name: "task_queues_async_initialized_"},
			{offset: 2768, size: 8, kind: structrecover.KindPointer, name: "interrupt_data_"},
			{offset: 2776, size: 72, kind: structrecover.KindStruct, name: "cleanup_queue_"},
			{offset: 2848, size: 1, kind: structrecover.KindInt, unsigned: true, name: "started_cleanup_"},
			{offset: 2856, size: 56, kind: structrecover.KindStruct, name: "unmanaged_fds_"},
			{offset: 2912, size: 32, kind: structrecover.KindStruct, name: "process_exit_handler_"},
			{offset: 2944, size: 8, kind: structrecover.KindPointer, name: "principal_realm_"},
			{offset: 2952, size: 112, kind: structrecover.KindStruct, name: "builtin_loader_"},
			{offset: 3064, size: 32, kind: structrecover.KindStruct, name: "embedder_preload_"},
			{offset: 3096, size: 56, kind: structrecover.KindStruct, name: "released_allocated_buffers_"},
			{offset: 3152, size: 56, kind: structrecover.KindStruct, name: "async_resource_context_frames_"},
			{offset: 3208, size: 8, kind: structrecover.KindPointer, name: "cpu_profiler_"},
			{offset: 3216, size: 56, kind: structrecover.KindStruct, name: "pending_profiles_"},
		}},
	}
}

type qualityCounts struct {
	recovered int
	matched   int
	names     int
	types     int
	pointers  int
	expectedP int
	// strict marks a sample whose expected list is the whole type, so a field
	// outside the list is a mismatch.
	strict bool
}

func scoreFields(t *testing.T, recovered []structrecover.Field, expected []expectedField, counts *qualityCounts) {
	t.Helper()
	for _, got := range recovered {
		counts.recovered++
		var want *expectedField
		for index := range expected {
			if expected[index].offset == got.Offset && expected[index].size == got.Size {
				want = &expected[index]
				break
			}
		}
		if want == nil {
			if counts.strict {
				t.Errorf("unexpected field %+v", got)
			}
			continue
		}
		counts.matched++
		if got.Name == want.name {
			counts.names++
		} else {
			t.Errorf("field %d name = %q, want %q", got.Offset, got.Name, want.name)
		}
		typeOK := got.Kind == want.kind && got.Unsigned == want.unsigned
		if want.kind == structrecover.KindArray {
			typeOK = typeOK && got.Count > 0
		}
		if typeOK {
			counts.types++
		} else {
			t.Errorf("field %d type = %+v, want kind=%v unsigned=%v", got.Offset, got, want.kind, want.unsigned)
		}
		if want.kind == structrecover.KindPointer {
			counts.expectedP++
			if got.Kind == structrecover.KindPointer {
				counts.pointers++
			}
			if want.pointee != "" && got.Pointee != want.pointee {
				t.Errorf("field %d pointee = %q, want %q", got.Offset, got.Pointee, want.pointee)
			}
		}
		if want.nested != nil {
			if got.Nested == nil {
				t.Errorf("field %d has no nested layout", got.Offset)
				continue
			}
			scoreFields(t, got.Nested.Fields, want.nested, counts)
		}
	}
}

func countExpectedFields(fields []expectedField) int {
	total := len(fields)
	for _, field := range fields {
		total += countExpectedFields(field.nested)
	}
	return total
}

func TestSemanticQualitySamples(t *testing.T) {
	samples := qualitySamples()
	for _, sample := range samples {
		if os.Getenv(sample.binaryEnv) == "" {
			t.Skipf("%s is not set", sample.binaryEnv)
		}
	}
	total := qualityCounts{}
	for _, sample := range samples {
		binary := os.Getenv(sample.binaryEnv)
		options := []reify.Option{
			reify.WithMode(reify.ModeAll),
			reify.WithFunction(sample.function),
			reify.WithCallees(true),
		}
		if sample.classScope {
			options = append(options, reify.WithClassScope(true))
		}
		result, err := reify.Lift(context.Background(), binary, options...)
		if err != nil {
			t.Fatalf("%s: lift: %v", sample.name, err)
		}
		typeInfo := structrecover.TypeInfoScopes(result.Artifact)
		recovered, err := structrecover.RecoverDetailed(result.Program,
			structrecover.WithPointerSize(8),
			structrecover.WithClassBases(func(class string) []structrecover.ClassBase {
				return structrecover.ClassBases(result.Artifact, class)
			}),
			structrecover.WithHasTypeInfo(func(class string) bool { return typeInfo[class] }),
			structrecover.WithVTableInfo(func(class string) structrecover.VTableInfo {
				return structrecover.VTableInfoOf(result.Artifact, class)
			}),
		)
		_ = result.Close()
		if err != nil {
			t.Fatalf("%s: recover: %v", sample.name, err)
		}
		var layout *structrecover.Struct
		for _, candidate := range recovered.Structs {
			if candidate.Size == sample.size {
				layout = candidate
				break
			}
		}
		if layout == nil {
			t.Fatalf("%s: no %d-byte layout: %+v", sample.name, sample.size, recovered.Structs)
		}
		counts := qualityCounts{strict: !sample.partial}
		scoreFields(t, layout.Fields, sample.fields, &counts)
		coverage := float64(counts.matched) / float64(sample.expectedTotal)
		nameRate := float64(counts.names) / float64(counts.matched)
		typeRate := float64(counts.types) / float64(counts.matched)
		pointerRate := 1.0
		if counts.expectedP > 0 {
			pointerRate = float64(counts.pointers) / float64(counts.expectedP)
		}
		t.Logf("%s: recovered=%d matched=%d expected=%d shape=%.1f%% coverage=%.1f%% name=%.1f%% type=%.1f%% pointer=%.1f%%",
			sample.name, counts.recovered, counts.matched, sample.expectedTotal,
			100*float64(counts.matched)/float64(counts.recovered), 100*coverage,
			100*nameRate, 100*typeRate, 100*pointerRate)
		expectedKnown := countExpectedFields(sample.fields)
		if sample.partial {
			if sample.maxRecovered > 0 && counts.recovered > sample.maxRecovered {
				t.Fatalf("%s: recovered %d fields, want at most %d: the focused method pulled in another class", sample.name, counts.recovered, sample.maxRecovered)
			}
			if counts.matched != expectedKnown {
				t.Fatalf("%s: only %d/%d listed fields match", sample.name, counts.matched, expectedKnown)
			}
		} else if counts.matched != counts.recovered {
			t.Fatalf("%s: only %d/%d recovered fields match", sample.name, counts.matched, counts.recovered)
		}
		if counts.names != counts.matched || counts.types != counts.matched || counts.pointers != counts.expectedP {
			t.Fatalf("%s: semantic counters = %+v", sample.name, counts)
		}
		total.recovered += counts.recovered
		total.matched += counts.matched
		total.names += counts.names
		total.types += counts.types
		total.pointers += counts.pointers
		total.expectedP += counts.expectedP
	}
	t.Logf("aggregate: recovered=%d matched=%d names=%d types=%d pointers=%d/%d shape=%.1f%% name=%.1f%% type=%.1f%% pointer=%.1f%%",
		total.recovered, total.matched, total.names, total.types, total.pointers, total.expectedP,
		100*float64(total.matched)/float64(total.recovered), 100*float64(total.names)/float64(total.matched),
		100*float64(total.types)/float64(total.matched), 100*float64(total.pointers)/float64(total.expectedP))
}
