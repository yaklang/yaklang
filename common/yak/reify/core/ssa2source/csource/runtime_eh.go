package csource

import (
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func isSetjmpName(name string) bool {
	switch normalizeRuntimeSym(name) {
	case "setjmp", "_setjmp", "sigsetjmp", "__sigsetjmp":
		return true
	}
	return false
}

func isLongjmpName(name string) bool {
	switch normalizeRuntimeSym(name) {
	case "longjmp", "_longjmp", "siglongjmp", "__longjmp_chk":
		return true
	}
	return false
}

func isCppEHRuntimeName(name string) bool {
	switch normalizeRuntimeSym(name) {
	case "__cxa_allocate_exception", "__cxa_free_exception",
		"__cxa_throw", "__cxa_rethrow",
		"__cxa_begin_catch", "__cxa_end_catch",
		"_Unwind_Resume", "_Unwind_Resume_or_Rethrow",
		"__reify_eh_push", "__reify_eh_pop", "__reify_eh_exc", "__reify_eh_sel":
		return true
	}
	return false
}

func normalizeRuntimeSym(name string) string {
	if at := strings.IndexByte(name, '@'); at >= 0 {
		name = name[:at]
	}
	name = strings.TrimSuffix(name, ".plt")
	name = strings.TrimPrefix(name, "__imp_")
	return name
}

func (e *ssaEmitter) functionNeedsVolatileLocals(fn *ssa.Function) bool {
	if fn == nil {
		return false
	}
	for _, blockID := range fn.Blocks {
		block, ok := fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, id := range block.Insts {
			val, ok := fn.GetValueById(id)
			if !ok || val == nil {
				continue
			}
			call, ok := ssa.ToCall(val)
			if !ok || call == nil {
				continue
			}
			callee, ok := fn.GetValueById(call.Method)
			if !ok || callee == nil {
				continue
			}
			cname := callee.GetName()
			if isSetjmpName(cname) || cname == "__reify_eh_push" {
				return true
			}
		}
	}
	return false
}

func (e *ssaEmitter) emitSetjmpOrEHCall(rawName string, args []string) (string, bool) {
	norm := normalizeRuntimeSym(rawName)
	switch norm {
	case "setjmp", "_setjmp", "sigsetjmp", "__sigsetjmp":
		e.usedSetjmp = true
		arg0 := "0"
		if len(args) >= 1 {
			arg0 = args[0]
		}
		return fmt.Sprintf("((int32_t)setjmp(*__reify_jmpbuf_for((uintptr_t)(%s))))", arg0), true
	case "longjmp", "_longjmp", "siglongjmp", "__longjmp_chk":
		e.usedSetjmp = true
		arg0, arg1 := "0", "1"
		if len(args) >= 1 {
			arg0 = args[0]
		}
		if len(args) >= 2 {
			arg1 = args[1]
		}
		return fmt.Sprintf("(__reify_longjmp((uintptr_t)(%s), (int)(%s)), 0)", arg0, arg1), true
	case "__reify_eh_push":
		e.usedSetjmp = true
		e.usedCppEH = true
		desc := "0"
		if len(args) >= 1 {
			desc = args[0]
		}
		return fmt.Sprintf("((int32_t)setjmp(*__reify_eh_push_frame((int)(%s))))", desc), true
	case "__reify_eh_pop":
		e.usedCppEH = true
		return "(__reify_eh_pop_frame(), 0)", true
	case "__reify_eh_exc":
		e.usedCppEH = true
		return "((uint64_t)(uintptr_t)__reify_eh_current_exc())", true
	case "__reify_eh_sel":
		e.usedCppEH = true
		return "((uint64_t)(int64_t)__reify_eh_current_sel())", true
	case "__cxa_allocate_exception":
		e.usedSetjmp = true
		e.usedCppEH = true
		sz := "8"
		if len(args) >= 1 {
			sz = args[0]
		}
		return fmt.Sprintf("((uint64_t)(uintptr_t)__reify_cxa_allocate_exception((size_t)(%s)))", sz), true
	case "__cxa_free_exception":
		e.usedCppEH = true
		ptr := "0"
		if len(args) >= 1 {
			ptr = args[0]
		}
		return fmt.Sprintf("(__reify_cxa_free_exception((void *)(uintptr_t)(%s)), 0)", ptr), true
	case "__cxa_throw":
		e.usedSetjmp = true
		e.usedCppEH = true
		a0, a1, a2 := "0", "0", "0"
		if len(args) >= 1 {
			a0 = args[0]
		}
		if len(args) >= 2 {
			a1 = args[1]
		}
		if len(args) >= 3 {
			a2 = args[2]
		}
		return fmt.Sprintf("(__reify_cxa_throw((void *)(uintptr_t)(%s), (uintptr_t)(%s), (void (*)(void *))(uintptr_t)(%s)), 0)", a0, a1, a2), true
	case "__cxa_rethrow":
		e.usedSetjmp = true
		e.usedCppEH = true
		return "(__reify_cxa_rethrow(), 0)", true
	case "__cxa_begin_catch":
		e.usedCppEH = true
		ptr := "0"
		if len(args) >= 1 {
			ptr = args[0]
		}
		return fmt.Sprintf("((uint64_t)(uintptr_t)__reify_cxa_begin_catch((void *)(uintptr_t)(%s)))", ptr), true
	case "__cxa_end_catch":
		e.usedCppEH = true
		return "(__reify_cxa_end_catch(), 0)", true
	case "_Unwind_Resume", "_Unwind_Resume_or_Rethrow":
		e.usedSetjmp = true
		e.usedCppEH = true
		ptr := "0"
		if len(args) >= 1 {
			ptr = args[0]
		}
		return fmt.Sprintf("(__reify_unwind_resume((void *)(uintptr_t)(%s)), 0)", ptr), true
	}
	return "", false
}

func (e *ssaEmitter) emitSetjmpHeader() {
	if e.noExterns || (!e.usedSetjmp && !e.usedCppEH) {
		return
	}
	e.out.WriteString(`#include <setjmp.h>
struct __jmp_buf_tag;
typedef struct { uintptr_t key; jmp_buf env; int active; } __reify_jmp_slot;
static __reify_jmp_slot __reify_jmp_slots[64];
static jmp_buf *__reify_jmpbuf_for(uintptr_t key) {
    for (int i = 0; i < 64; i++) {
        if (__reify_jmp_slots[i].active && __reify_jmp_slots[i].key == key) {
            return &__reify_jmp_slots[i].env;
        }
    }
    for (int i = 0; i < 64; i++) {
        if (!__reify_jmp_slots[i].active) {
            __reify_jmp_slots[i].active = 1;
            __reify_jmp_slots[i].key = key;
            return &__reify_jmp_slots[i].env;
        }
    }
    __reify_jmp_slots[0].active = 1;
    __reify_jmp_slots[0].key = key;
    return &__reify_jmp_slots[0].env;
}
static void __attribute__((__noreturn__, unused)) __reify_longjmp(uintptr_t key, int val) {
    longjmp(*__reify_jmpbuf_for(key), val == 0 ? 1 : val);
}
`)
}

func (e *ssaEmitter) emitCppEHHeader() {
	if e.noExterns || !e.usedCppEH {
		return
	}
	// Pre-ensure any type_info data blobs referenced by EH descriptors before
	// emitDataDeclarations runs.
	var descBuf strings.Builder
	descBuf.WriteString("typedef struct { int64_t filter; uintptr_t tinfo; uintptr_t raw_tinfo; int is_cleanup; int is_catch_all; } __reify_eh_action;\n")
	descBuf.WriteString("typedef struct { const __reify_eh_action *actions; int count; } __reify_eh_desc;\n")

	descs := e.machine.EHDescriptors
	for _, d := range descs {
		fmt.Fprintf(&descBuf, "static const __reify_eh_action __reify_eh_actions_%d[] = {\n", d.ID)
		if len(d.Actions) == 0 {
			descBuf.WriteString("    { 0, 0, 0, 1, 0 },\n")
		} else {
			for _, a := range d.Actions {
				tinfoExpr := "0"
				if a.TypeAddress != 0 {
					if blob, off, ok := e.data.ensure(a.TypeAddress); ok {
						tinfoExpr = "(uintptr_t)" + e.data.pointerExpr(blob, off)
					} else {
						tinfoExpr = fmt.Sprintf("(uintptr_t)0x%xULL", a.TypeAddress)
					}
				}
				isCleanup := 0
				if a.IsCleanup {
					isCleanup = 1
				}
				isCatchAll := 0
				if a.IsCatchAll {
					isCatchAll = 1
				}
				fmt.Fprintf(&descBuf, "    { %dLL, %s, (uintptr_t)0x%xULL, %d, %d },\n",
					a.TypeFilter, tinfoExpr, a.TypeAddress, isCleanup, isCatchAll)
			}
		}
		descBuf.WriteString("};\n")
	}
	descBuf.WriteString("static const __reify_eh_desc __reify_eh_descs[] = {\n")
	if len(descs) == 0 {
		descBuf.WriteString("    { NULL, 0 },\n")
	} else {
		for _, d := range descs {
			n := len(d.Actions)
			if n == 0 {
				n = 1
			}
			fmt.Fprintf(&descBuf, "    { __reify_eh_actions_%d, %d },\n", d.ID, n)
		}
	}
	descBuf.WriteString("};\n")
	descBuf.WriteString(fmt.Sprintf("static const int __reify_eh_desc_count = %d;\n", len(descs)))
	e.cppEHDescCode = descBuf.String()
}

func (e *ssaEmitter) writeCppEHRuntimeAfterData() {
	if e.noExterns || !e.usedCppEH {
		return
	}
	e.out.WriteString(e.cppEHDescCode)
	e.out.WriteString("void *calloc(size_t, size_t);\nvoid free(void *);\n")
	e.out.WriteString(`typedef struct {
    uintptr_t tinfo;
    void (*dtor)(void *);
    int caught_count;
    int rethrown;
    void *obj;
} __reify_eh_obj;
typedef struct {
    jmp_buf env;
    int desc_id;
} __reify_eh_frame;
static __reify_eh_frame __reify_eh_stack[256];
static int __reify_eh_sp = 0;
static __reify_eh_obj *__reify_eh_catch_stack[64];
static int __reify_eh_catch_sp = 0;
static void *__reify_eh_cur_exc = NULL;
static int64_t __reify_eh_cur_sel = 0;
static jmp_buf *__reify_eh_push_frame(int desc_id) {
    if (__reify_eh_sp >= 256) abort();
    __reify_eh_frame *f = &__reify_eh_stack[__reify_eh_sp++];
    f->desc_id = desc_id;
    return &f->env;
}
static void __reify_eh_pop_frame(void) {
    if (__reify_eh_sp > 0) __reify_eh_sp--;
}
static void *__reify_eh_current_exc(void) { return __reify_eh_cur_exc; }
static int64_t __reify_eh_current_sel(void) { return __reify_eh_cur_sel; }
static void *__reify_cxa_allocate_exception(size_t sz) {
    size_t hdr_pad = (sizeof(__reify_eh_obj) + sizeof(uintptr_t) + 15) & ~(size_t)15;
    size_t total = hdr_pad + (sz > 0 ? sz : 8) + 16;
    uint8_t *raw = (uint8_t *)calloc(1, total);
    if (!raw) abort();
    __reify_eh_obj *hdr = (__reify_eh_obj *)raw;
    void *obj = (void *)(raw + hdr_pad);
    hdr->obj = obj;
    /* Stash back-pointer right before obj for O(1) header recovery. */
    uintptr_t hdr_addr = (uintptr_t)hdr;
    memcpy((uint8_t *)obj - sizeof(uintptr_t), &hdr_addr, sizeof(uintptr_t));
    return obj;
}
static __reify_eh_obj *__reify_eh_header_of(void *obj) {
    if (!obj) return NULL;
    uintptr_t hdr_addr = 0;
    memcpy(&hdr_addr, (uint8_t *)obj - sizeof(uintptr_t), sizeof(uintptr_t));
    return (__reify_eh_obj *)hdr_addr;
}
static void __reify_cxa_free_exception(void *obj) {
    __reify_eh_obj *hdr = __reify_eh_header_of(obj);
    if (hdr) free(hdr);
}
static void __attribute__((__noreturn__)) __reify_eh_unwind(__reify_eh_obj *hdr) {
    while (__reify_eh_sp > 0) {
        __reify_eh_frame f = __reify_eh_stack[--__reify_eh_sp];
        if (f.desc_id < 0 || f.desc_id >= __reify_eh_desc_count) {
            continue;
        }
        const __reify_eh_desc *d = &__reify_eh_descs[f.desc_id];
        int has_cleanup = 0;
        for (int i = 0; i < d->count; i++) {
            const __reify_eh_action *a = &d->actions[i];
            if (a->is_cleanup) {
                has_cleanup = 1;
                continue;
            }
            if (a->is_catch_all || (a->tinfo != 0 && a->tinfo == hdr->tinfo) || (a->raw_tinfo != 0 && a->raw_tinfo == hdr->tinfo)) {
                __reify_eh_cur_exc = (void *)hdr;
                __reify_eh_cur_sel = a->filter;
                longjmp(f.env, 1);
            }
        }
        if (has_cleanup) {
            __reify_eh_cur_exc = (void *)hdr;
            __reify_eh_cur_sel = 0;
            longjmp(f.env, 1);
        }
    }
    abort();
}
static void __attribute__((__noreturn__)) __reify_cxa_throw(void *obj, uintptr_t tinfo, void (*dtor)(void *)) {
    __reify_eh_obj *hdr = __reify_eh_header_of(obj);
    if (!hdr) abort();
    hdr->tinfo = tinfo;
    hdr->dtor = dtor;
    hdr->rethrown = 0;
    __reify_eh_unwind(hdr);
}
static void __attribute__((__noreturn__)) __reify_cxa_rethrow(void) {
    if (__reify_eh_catch_sp <= 0) abort();
    __reify_eh_obj *hdr = __reify_eh_catch_stack[__reify_eh_catch_sp - 1];
    hdr->rethrown = 1;
    __reify_eh_unwind(hdr);
}
static void *__reify_cxa_begin_catch(void *exc) {
    __reify_eh_obj *hdr = (__reify_eh_obj *)exc;
    if (!hdr) return NULL;
    hdr->caught_count++;
    hdr->rethrown = 0;
    if (__reify_eh_catch_sp < 64) {
        __reify_eh_catch_stack[__reify_eh_catch_sp++] = hdr;
    }
    return hdr->obj;
}
static void __reify_cxa_end_catch(void) {
    if (__reify_eh_catch_sp <= 0) return;
    __reify_eh_obj *hdr = __reify_eh_catch_stack[--__reify_eh_catch_sp];
    hdr->caught_count--;
    if (hdr->caught_count <= 0 && !hdr->rethrown) {
        if (hdr->dtor) hdr->dtor(hdr->obj);
        free(hdr);
    }
}
static void __attribute__((__noreturn__)) __reify_unwind_resume(void *exc) {
    __reify_eh_obj *hdr = (__reify_eh_obj *)exc;
    if (!hdr) abort();
    __reify_eh_unwind(hdr);
}
`)
}
