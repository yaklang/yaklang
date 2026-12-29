package csource

import (
	"fmt"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

const vec128Typedef = `typedef union __reify_v128 {
    uint8_t u8[16];
    int8_t i8[16];
    uint16_t u16[8];
    int16_t i16[8];
    uint32_t u32[4];
    int32_t i32[4];
    uint64_t u64[2];
    int64_t i64[2];
    float f32[4];
    double f64[2];
} __reify_v128_t;
`

var vec128HelperDefs = map[string]string{
	"__reify_v128_zero": `static inline __reify_v128_t __reify_v128_zero(void) {
    __reify_v128_t r = {{0}}; return r;
}`,
	"__reify_v128_allones": `static inline __reify_v128_t __reify_v128_allones(void) {
    __reify_v128_t r; r.u64[0] = ~0ULL; r.u64[1] = ~0ULL; return r;
}`,
	"__reify_v128_load": `static inline __reify_v128_t __reify_v128_load_raw(uintptr_t addr) {
    __reify_v128_t r; memcpy(&r, (const void *)addr, 16); return r;
}
#define __reify_v128_load(addr) __reify_v128_load_raw((uintptr_t)(addr))`,
	"__reify_v128_store": `static inline void __reify_v128_store_raw(uintptr_t addr, __reify_v128_t v) {
    memcpy((void *)addr, &v, 16);
}
#define __reify_v128_store(addr, value) __reify_v128_store_raw((uintptr_t)(addr), (value))`,
	"__reify_v128_from_u32": `static inline __reify_v128_t __reify_v128_from_u32(uint32_t x) {
    __reify_v128_t r = {{0}}; r.u32[0] = x; return r;
}`,
	"__reify_v128_from_u64": `static inline __reify_v128_t __reify_v128_from_u64(uint64_t x) {
    __reify_v128_t r = {{0}}; r.u64[0] = x; return r;
}`,
	"__reify_v128_to_u32": `static inline uint32_t __reify_v128_to_u32(__reify_v128_t v) { return v.u32[0]; }`,
	"__reify_v128_to_u64": `static inline uint64_t __reify_v128_to_u64(__reify_v128_t v) { return v.u64[0]; }`,
	"__reify_v128_splat_u8": `static inline __reify_v128_t __reify_v128_splat_u8(uint8_t x) {
    __reify_v128_t r; for (int i = 0; i < 16; i++) r.u8[i] = x; return r;
}`,
	"__reify_v128_splat_u16": `static inline __reify_v128_t __reify_v128_splat_u16(uint16_t x) {
    __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = x; return r;
}`,
	"__reify_v128_splat_u32": `static inline __reify_v128_t __reify_v128_splat_u32(uint32_t x) {
    __reify_v128_t r; for (int i = 0; i < 4; i++) r.u32[i] = x; return r;
}`,
	"__reify_v128_splat_u64": `static inline __reify_v128_t __reify_v128_splat_u64(uint64_t x) {
    __reify_v128_t r; r.u64[0] = x; r.u64[1] = x; return r;
}`,
	"__reify_v128_not": `static inline __reify_v128_t __reify_v128_not(__reify_v128_t a) {
    __reify_v128_t r; r.u64[0] = ~a.u64[0]; r.u64[1] = ~a.u64[1]; return r;
}`,
	"__reify_v128_xor": `static inline __reify_v128_t __reify_v128_xor(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; r.u64[0] = a.u64[0] ^ b.u64[0]; r.u64[1] = a.u64[1] ^ b.u64[1]; return r;
}`,
	"__reify_v128_and": `static inline __reify_v128_t __reify_v128_and(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; r.u64[0] = a.u64[0] & b.u64[0]; r.u64[1] = a.u64[1] & b.u64[1]; return r;
}`,
	"__reify_v128_andn": `static inline __reify_v128_t __reify_v128_andn(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; r.u64[0] = (~a.u64[0]) & b.u64[0]; r.u64[1] = (~a.u64[1]) & b.u64[1]; return r;
}`,
	"__reify_v128_or": `static inline __reify_v128_t __reify_v128_or(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; r.u64[0] = a.u64[0] | b.u64[0]; r.u64[1] = a.u64[1] | b.u64[1]; return r;
}`,
	"__reify_v128_add_i8": `static inline __reify_v128_t __reify_v128_add_i8(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 16; i++) r.u8[i] = (uint8_t)(a.u8[i] + b.u8[i]); return r;
}`,
	"__reify_v128_add_i16": `static inline __reify_v128_t __reify_v128_add_i16(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = (uint16_t)(a.u16[i] + b.u16[i]); return r;
}`,
	"__reify_v128_add_i32": `static inline __reify_v128_t __reify_v128_add_i32(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 4; i++) r.u32[i] = (uint32_t)(a.u32[i] + b.u32[i]); return r;
}`,
	"__reify_v128_add_i64": `static inline __reify_v128_t __reify_v128_add_i64(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; r.u64[0] = a.u64[0] + b.u64[0]; r.u64[1] = a.u64[1] + b.u64[1]; return r;
}`,
	"__reify_v128_sub_i8": `static inline __reify_v128_t __reify_v128_sub_i8(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 16; i++) r.u8[i] = (uint8_t)(a.u8[i] - b.u8[i]); return r;
}`,
	"__reify_v128_sub_i16": `static inline __reify_v128_t __reify_v128_sub_i16(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = (uint16_t)(a.u16[i] - b.u16[i]); return r;
}`,
	"__reify_v128_sub_i32": `static inline __reify_v128_t __reify_v128_sub_i32(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 4; i++) r.u32[i] = (uint32_t)(a.u32[i] - b.u32[i]); return r;
}`,
	"__reify_v128_sub_i64": `static inline __reify_v128_t __reify_v128_sub_i64(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; r.u64[0] = a.u64[0] - b.u64[0]; r.u64[1] = a.u64[1] - b.u64[1]; return r;
}`,
	"__reify_v128_adds_s8": `static inline __reify_v128_t __reify_v128_adds_s8(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 16; i++) { int v = (int)a.i8[i] + (int)b.i8[i]; r.i8[i] = (int8_t)(v > 127 ? 127 : (v < -128 ? -128 : v)); } return r;
}`,
	"__reify_v128_adds_s16": `static inline __reify_v128_t __reify_v128_adds_s16(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 8; i++) { int v = (int)a.i16[i] + (int)b.i16[i]; r.i16[i] = (int16_t)(v > 32767 ? 32767 : (v < -32768 ? -32768 : v)); } return r;
}`,
	"__reify_v128_adds_u8": `static inline __reify_v128_t __reify_v128_adds_u8(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 16; i++) { unsigned v = (unsigned)a.u8[i] + (unsigned)b.u8[i]; r.u8[i] = (uint8_t)(v > 255 ? 255 : v); } return r;
}`,
	"__reify_v128_adds_u16": `static inline __reify_v128_t __reify_v128_adds_u16(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 8; i++) { unsigned v = (unsigned)a.u16[i] + (unsigned)b.u16[i]; r.u16[i] = (uint16_t)(v > 65535 ? 65535 : v); } return r;
}`,
	"__reify_v128_subs_s8": `static inline __reify_v128_t __reify_v128_subs_s8(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 16; i++) { int v = (int)a.i8[i] - (int)b.i8[i]; r.i8[i] = (int8_t)(v > 127 ? 127 : (v < -128 ? -128 : v)); } return r;
}`,
	"__reify_v128_subs_s16": `static inline __reify_v128_t __reify_v128_subs_s16(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 8; i++) { int v = (int)a.i16[i] - (int)b.i16[i]; r.i16[i] = (int16_t)(v > 32767 ? 32767 : (v < -32768 ? -32768 : v)); } return r;
}`,
	"__reify_v128_subs_u8": `static inline __reify_v128_t __reify_v128_subs_u8(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 16; i++) r.u8[i] = a.u8[i] > b.u8[i] ? (uint8_t)(a.u8[i] - b.u8[i]) : 0; return r;
}`,
	"__reify_v128_subs_u16": `static inline __reify_v128_t __reify_v128_subs_u16(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = a.u16[i] > b.u16[i] ? (uint16_t)(a.u16[i] - b.u16[i]) : 0; return r;
}`,
	"__reify_v128_mul_i16": `static inline __reify_v128_t __reify_v128_mul_i16(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = (uint16_t)((uint32_t)a.u16[i] * (uint32_t)b.u16[i]); return r;
}`,
	"__reify_v128_mul_i32": `static inline __reify_v128_t __reify_v128_mul_i32(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 4; i++) r.u32[i] = (uint32_t)(a.u32[i] * b.u32[i]); return r;
}`,
	"__reify_v128_mulhi_s16": `static inline __reify_v128_t __reify_v128_mulhi_s16(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = (uint16_t)(((int32_t)a.i16[i] * (int32_t)b.i16[i]) >> 16); return r;
}`,
	"__reify_v128_mulhi_u16": `static inline __reify_v128_t __reify_v128_mulhi_u16(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = (uint16_t)(((uint32_t)a.u16[i] * (uint32_t)b.u16[i]) >> 16); return r;
}`,
	"__reify_v128_muludq": `static inline __reify_v128_t __reify_v128_muludq(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r; r.u64[0] = (uint64_t)a.u32[0] * (uint64_t)b.u32[0]; r.u64[1] = (uint64_t)a.u32[2] * (uint64_t)b.u32[2]; return r;
}`,
	"__reify_v128_maddwd": `static inline __reify_v128_t __reify_v128_maddwd(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r;
    for (int i = 0; i < 4; i++) {
        int32_t p0 = (int32_t)a.i16[2*i] * (int32_t)b.i16[2*i];
        int32_t p1 = (int32_t)a.i16[2*i+1] * (int32_t)b.i16[2*i+1];
        r.u32[i] = (uint32_t)p0 + (uint32_t)p1;
    }
    return r;
}`,
	"__reify_v128_sadbw": `static inline __reify_v128_t __reify_v128_sadbw(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r = {{0}};
    uint16_t s0 = 0, s1 = 0;
    for (int i = 0; i < 8; i++) { int d = (int)a.u8[i] - (int)b.u8[i]; s0 += (uint16_t)(d < 0 ? -d : d); }
    for (int i = 8; i < 16; i++) { int d = (int)a.u8[i] - (int)b.u8[i]; s1 += (uint16_t)(d < 0 ? -d : d); }
    r.u16[0] = s0; r.u16[4] = s1;
    return r;
}`,
	"__reify_v128_min_u8":  `static inline __reify_v128_t __reify_v128_min_u8(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 16; i++) r.u8[i] = a.u8[i] < b.u8[i] ? a.u8[i] : b.u8[i]; return r; }`,
	"__reify_v128_max_u8":  `static inline __reify_v128_t __reify_v128_max_u8(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 16; i++) r.u8[i] = a.u8[i] > b.u8[i] ? a.u8[i] : b.u8[i]; return r; }`,
	"__reify_v128_min_s8":  `static inline __reify_v128_t __reify_v128_min_s8(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 16; i++) r.i8[i] = a.i8[i] < b.i8[i] ? a.i8[i] : b.i8[i]; return r; }`,
	"__reify_v128_max_s8":  `static inline __reify_v128_t __reify_v128_max_s8(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 16; i++) r.i8[i] = a.i8[i] > b.i8[i] ? a.i8[i] : b.i8[i]; return r; }`,
	"__reify_v128_min_s16": `static inline __reify_v128_t __reify_v128_min_s16(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 8; i++) r.i16[i] = a.i16[i] < b.i16[i] ? a.i16[i] : b.i16[i]; return r; }`,
	"__reify_v128_max_s16": `static inline __reify_v128_t __reify_v128_max_s16(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 8; i++) r.i16[i] = a.i16[i] > b.i16[i] ? a.i16[i] : b.i16[i]; return r; }`,
	"__reify_v128_min_u16": `static inline __reify_v128_t __reify_v128_min_u16(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = a.u16[i] < b.u16[i] ? a.u16[i] : b.u16[i]; return r; }`,
	"__reify_v128_max_u16": `static inline __reify_v128_t __reify_v128_max_u16(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = a.u16[i] > b.u16[i] ? a.u16[i] : b.u16[i]; return r; }`,
	"__reify_v128_min_s32": `static inline __reify_v128_t __reify_v128_min_s32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.i32[i] = a.i32[i] < b.i32[i] ? a.i32[i] : b.i32[i]; return r; }`,
	"__reify_v128_max_s32": `static inline __reify_v128_t __reify_v128_max_s32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.i32[i] = a.i32[i] > b.i32[i] ? a.i32[i] : b.i32[i]; return r; }`,
	"__reify_v128_min_u32": `static inline __reify_v128_t __reify_v128_min_u32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.u32[i] = a.u32[i] < b.u32[i] ? a.u32[i] : b.u32[i]; return r; }`,
	"__reify_v128_max_u32": `static inline __reify_v128_t __reify_v128_max_u32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.u32[i] = a.u32[i] > b.u32[i] ? a.u32[i] : b.u32[i]; return r; }`,
	"__reify_v128_avg_u8":  `static inline __reify_v128_t __reify_v128_avg_u8(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 16; i++) r.u8[i] = (uint8_t)(((unsigned)a.u8[i] + (unsigned)b.u8[i] + 1U) >> 1); return r; }`,
	"__reify_v128_avg_u16": `static inline __reify_v128_t __reify_v128_avg_u16(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = (uint16_t)(((unsigned)a.u16[i] + (unsigned)b.u16[i] + 1U) >> 1); return r; }`,
	"__reify_v128_abs_i8":  `static inline __reify_v128_t __reify_v128_abs_i8(__reify_v128_t a) { __reify_v128_t r; for (int i = 0; i < 16; i++) r.u8[i] = a.i8[i] < 0 ? (uint8_t)(-(int)a.i8[i]) : a.u8[i]; return r; }`,
	"__reify_v128_abs_i16": `static inline __reify_v128_t __reify_v128_abs_i16(__reify_v128_t a) { __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = a.i16[i] < 0 ? (uint16_t)(-(int)a.i16[i]) : a.u16[i]; return r; }`,
	"__reify_v128_abs_i32": `static inline __reify_v128_t __reify_v128_abs_i32(__reify_v128_t a) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.u32[i] = a.i32[i] < 0 ? (uint32_t)(0U - a.u32[i]) : a.u32[i]; return r; }`,
	"__reify_v128_shl_i16": `static inline __reify_v128_t __reify_v128_shl_i16(__reify_v128_t a, uint64_t c) {
    __reify_v128_t r = {{0}}; if (c >= 16) return r; for (int i = 0; i < 8; i++) r.u16[i] = (uint16_t)(a.u16[i] << c); return r;
}`,
	"__reify_v128_shl_i32": `static inline __reify_v128_t __reify_v128_shl_i32(__reify_v128_t a, uint64_t c) {
    __reify_v128_t r = {{0}}; if (c >= 32) return r; for (int i = 0; i < 4; i++) r.u32[i] = a.u32[i] << c; return r;
}`,
	"__reify_v128_shl_i64": `static inline __reify_v128_t __reify_v128_shl_i64(__reify_v128_t a, uint64_t c) {
    __reify_v128_t r = {{0}}; if (c >= 64) return r; r.u64[0] = a.u64[0] << c; r.u64[1] = a.u64[1] << c; return r;
}`,
	"__reify_v128_lshr_i16": `static inline __reify_v128_t __reify_v128_lshr_i16(__reify_v128_t a, uint64_t c) {
    __reify_v128_t r = {{0}}; if (c >= 16) return r; for (int i = 0; i < 8; i++) r.u16[i] = (uint16_t)(a.u16[i] >> c); return r;
}`,
	"__reify_v128_lshr_i32": `static inline __reify_v128_t __reify_v128_lshr_i32(__reify_v128_t a, uint64_t c) {
    __reify_v128_t r = {{0}}; if (c >= 32) return r; for (int i = 0; i < 4; i++) r.u32[i] = a.u32[i] >> c; return r;
}`,
	"__reify_v128_lshr_i64": `static inline __reify_v128_t __reify_v128_lshr_i64(__reify_v128_t a, uint64_t c) {
    __reify_v128_t r = {{0}}; if (c >= 64) return r; r.u64[0] = a.u64[0] >> c; r.u64[1] = a.u64[1] >> c; return r;
}`,
	"__reify_v128_ashr_i16": `static inline __reify_v128_t __reify_v128_ashr_i16(__reify_v128_t a, uint64_t c) {
    __reify_v128_t r; if (c >= 16) c = 15; for (int i = 0; i < 8; i++) r.i16[i] = (int16_t)(a.i16[i] >> c); return r;
}`,
	"__reify_v128_ashr_i32": `static inline __reify_v128_t __reify_v128_ashr_i32(__reify_v128_t a, uint64_t c) {
    __reify_v128_t r; if (c >= 32) c = 31; for (int i = 0; i < 4; i++) r.i32[i] = a.i32[i] >> c; return r;
}`,
	"__reify_v128_shl_bytes": `static inline __reify_v128_t __reify_v128_shl_bytes(__reify_v128_t a, uint64_t c) {
    __reify_v128_t r = {{0}}; if (c >= 16) return r; for (int i = (int)c; i < 16; i++) r.u8[i] = a.u8[i - (int)c]; return r;
}`,
	"__reify_v128_shr_bytes": `static inline __reify_v128_t __reify_v128_shr_bytes(__reify_v128_t a, uint64_t c) {
    __reify_v128_t r = {{0}}; if (c >= 16) return r; for (int i = 0; i < 16 - (int)c; i++) r.u8[i] = a.u8[i + (int)c]; return r;
}`,
	"__reify_v128_cmpeq_i8":  `static inline __reify_v128_t __reify_v128_cmpeq_i8(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 16; i++) r.u8[i] = a.u8[i] == b.u8[i] ? 0xffU : 0U; return r; }`,
	"__reify_v128_cmpeq_i16": `static inline __reify_v128_t __reify_v128_cmpeq_i16(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = a.u16[i] == b.u16[i] ? 0xffffU : 0U; return r; }`,
	"__reify_v128_cmpeq_i32": `static inline __reify_v128_t __reify_v128_cmpeq_i32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.u32[i] = a.u32[i] == b.u32[i] ? 0xffffffffU : 0U; return r; }`,
	"__reify_v128_cmpeq_i64": `static inline __reify_v128_t __reify_v128_cmpeq_i64(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; r.u64[0] = a.u64[0] == b.u64[0] ? ~0ULL : 0ULL; r.u64[1] = a.u64[1] == b.u64[1] ? ~0ULL : 0ULL; return r; }`,
	"__reify_v128_cmpgt_i8":  `static inline __reify_v128_t __reify_v128_cmpgt_i8(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 16; i++) r.u8[i] = a.i8[i] > b.i8[i] ? 0xffU : 0U; return r; }`,
	"__reify_v128_cmpgt_i16": `static inline __reify_v128_t __reify_v128_cmpgt_i16(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = a.i16[i] > b.i16[i] ? 0xffffU : 0U; return r; }`,
	"__reify_v128_cmpgt_i32": `static inline __reify_v128_t __reify_v128_cmpgt_i32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.u32[i] = a.i32[i] > b.i32[i] ? 0xffffffffU : 0U; return r; }`,
	"__reify_v128_cmpgt_i64": `static inline __reify_v128_t __reify_v128_cmpgt_i64(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; r.u64[0] = a.i64[0] > b.i64[0] ? ~0ULL : 0ULL; r.u64[1] = a.i64[1] > b.i64[1] ? ~0ULL : 0ULL; return r; }`,
	"__reify_v128_cmpgt_u8":  `static inline __reify_v128_t __reify_v128_cmpgt_u8(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 16; i++) r.u8[i] = a.u8[i] > b.u8[i] ? 0xffU : 0U; return r; }`,
	"__reify_v128_cmpgt_u16": `static inline __reify_v128_t __reify_v128_cmpgt_u16(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = a.u16[i] > b.u16[i] ? 0xffffU : 0U; return r; }`,
	"__reify_v128_cmpgt_u32": `static inline __reify_v128_t __reify_v128_cmpgt_u32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.u32[i] = a.u32[i] > b.u32[i] ? 0xffffffffU : 0U; return r; }`,
	"__reify_v128_movmskb": `static inline uint32_t __reify_v128_movmskb(__reify_v128_t a) {
    uint32_t m = 0; for (int i = 0; i < 16; i++) m |= ((uint32_t)(a.u8[i] >> 7) << i); return m;
}`,
	"__reify_v128_shufd": `static inline __reify_v128_t __reify_v128_shufd(__reify_v128_t a, uint32_t imm) {
    __reify_v128_t r; for (int i = 0; i < 4; i++) r.u32[i] = a.u32[(imm >> (2*i)) & 3U]; return r;
}`,
	"__reify_v128_shuflw": `static inline __reify_v128_t __reify_v128_shuflw(__reify_v128_t a, uint32_t imm) {
    __reify_v128_t r = a; for (int i = 0; i < 4; i++) r.u16[i] = a.u16[(imm >> (2*i)) & 3U]; return r;
}`,
	"__reify_v128_shufhw": `static inline __reify_v128_t __reify_v128_shufhw(__reify_v128_t a, uint32_t imm) {
    __reify_v128_t r = a; for (int i = 0; i < 4; i++) r.u16[4+i] = a.u16[4 + ((imm >> (2*i)) & 3U)]; return r;
}`,
	"__reify_v128_shufb": `static inline __reify_v128_t __reify_v128_shufb(__reify_v128_t a, __reify_v128_t idx) {
    __reify_v128_t r; for (int i = 0; i < 16; i++) r.u8[i] = (idx.u8[i] & 0x80U) ? 0U : a.u8[idx.u8[i] & 0x0fU]; return r;
}`,
	"__reify_v128_punpckl_i8":  `static inline __reify_v128_t __reify_v128_punpckl_i8(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 8; i++) { r.u8[2*i] = a.u8[i]; r.u8[2*i+1] = b.u8[i]; } return r; }`,
	"__reify_v128_punpckh_i8":  `static inline __reify_v128_t __reify_v128_punpckh_i8(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 8; i++) { r.u8[2*i] = a.u8[8+i]; r.u8[2*i+1] = b.u8[8+i]; } return r; }`,
	"__reify_v128_punpckl_i16": `static inline __reify_v128_t __reify_v128_punpckl_i16(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) { r.u16[2*i] = a.u16[i]; r.u16[2*i+1] = b.u16[i]; } return r; }`,
	"__reify_v128_punpckh_i16": `static inline __reify_v128_t __reify_v128_punpckh_i16(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) { r.u16[2*i] = a.u16[4+i]; r.u16[2*i+1] = b.u16[4+i]; } return r; }`,
	"__reify_v128_punpckl_i32": `static inline __reify_v128_t __reify_v128_punpckl_i32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; r.u32[0] = a.u32[0]; r.u32[1] = b.u32[0]; r.u32[2] = a.u32[1]; r.u32[3] = b.u32[1]; return r; }`,
	"__reify_v128_punpckh_i32": `static inline __reify_v128_t __reify_v128_punpckh_i32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; r.u32[0] = a.u32[2]; r.u32[1] = b.u32[2]; r.u32[2] = a.u32[3]; r.u32[3] = b.u32[3]; return r; }`,
	"__reify_v128_punpckl_i64": `static inline __reify_v128_t __reify_v128_punpckl_i64(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; r.u64[0] = a.u64[0]; r.u64[1] = b.u64[0]; return r; }`,
	"__reify_v128_punpckh_i64": `static inline __reify_v128_t __reify_v128_punpckh_i64(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; r.u64[0] = a.u64[1]; r.u64[1] = b.u64[1]; return r; }`,
	"__reify_v128_packsswb": `static inline __reify_v128_t __reify_v128_packsswb(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r;
    for (int i = 0; i < 8; i++) { int v = a.i16[i]; r.i8[i] = (int8_t)(v > 127 ? 127 : (v < -128 ? -128 : v)); }
    for (int i = 0; i < 8; i++) { int v = b.i16[i]; r.i8[8+i] = (int8_t)(v > 127 ? 127 : (v < -128 ? -128 : v)); }
    return r;
}`,
	"__reify_v128_packuswb": `static inline __reify_v128_t __reify_v128_packuswb(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r;
    for (int i = 0; i < 8; i++) { int v = a.i16[i]; r.u8[i] = (uint8_t)(v > 255 ? 255 : (v < 0 ? 0 : v)); }
    for (int i = 0; i < 8; i++) { int v = b.i16[i]; r.u8[8+i] = (uint8_t)(v > 255 ? 255 : (v < 0 ? 0 : v)); }
    return r;
}`,
	"__reify_v128_packssdw": `static inline __reify_v128_t __reify_v128_packssdw(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r;
    for (int i = 0; i < 4; i++) { int32_t v = a.i32[i]; r.i16[i] = (int16_t)(v > 32767 ? 32767 : (v < -32768 ? -32768 : v)); }
    for (int i = 0; i < 4; i++) { int32_t v = b.i32[i]; r.i16[4+i] = (int16_t)(v > 32767 ? 32767 : (v < -32768 ? -32768 : v)); }
    return r;
}`,
	"__reify_v128_packusdw": `static inline __reify_v128_t __reify_v128_packusdw(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r;
    for (int i = 0; i < 4; i++) { int32_t v = a.i32[i]; r.u16[i] = (uint16_t)(v > 65535 ? 65535 : (v < 0 ? 0 : v)); }
    for (int i = 0; i < 4; i++) { int32_t v = b.i32[i]; r.u16[4+i] = (uint16_t)(v > 65535 ? 65535 : (v < 0 ? 0 : v)); }
    return r;
}`,
	"__reify_v128_palignr": `static inline __reify_v128_t __reify_v128_palignr(__reify_v128_t hi, __reify_v128_t lo, uint32_t imm) {
    __reify_v128_t r = {{0}};
    for (int i = 0; i < 16; i++) {
        unsigned idx = (unsigned)i + imm;
        if (idx < 16U) r.u8[i] = lo.u8[idx];
        else if (idx < 32U) r.u8[i] = hi.u8[idx - 16U];
    }
    return r;
}`,
	"__reify_v128_pextr_u8":      `static inline uint32_t __reify_v128_pextr_u8(__reify_v128_t a, uint32_t imm) { return (uint32_t)a.u8[imm & 15U]; }`,
	"__reify_v128_pextr_u16":     `static inline uint32_t __reify_v128_pextr_u16(__reify_v128_t a, uint32_t imm) { return (uint32_t)a.u16[imm & 7U]; }`,
	"__reify_v128_pextr_u32":     `static inline uint32_t __reify_v128_pextr_u32(__reify_v128_t a, uint32_t imm) { return a.u32[imm & 3U]; }`,
	"__reify_v128_pextr_u64":     `static inline uint64_t __reify_v128_pextr_u64(__reify_v128_t a, uint32_t imm) { return a.u64[imm & 1U]; }`,
	"__reify_v128_pinsr_i8":      `static inline __reify_v128_t __reify_v128_pinsr_i8(__reify_v128_t a, uint32_t v, uint32_t imm) { a.u8[imm & 15U] = (uint8_t)v; return a; }`,
	"__reify_v128_pinsr_i16":     `static inline __reify_v128_t __reify_v128_pinsr_i16(__reify_v128_t a, uint32_t v, uint32_t imm) { a.u16[imm & 7U] = (uint16_t)v; return a; }`,
	"__reify_v128_pinsr_i32":     `static inline __reify_v128_t __reify_v128_pinsr_i32(__reify_v128_t a, uint32_t v, uint32_t imm) { a.u32[imm & 3U] = v; return a; }`,
	"__reify_v128_pinsr_i64":     `static inline __reify_v128_t __reify_v128_pinsr_i64(__reify_v128_t a, uint64_t v, uint32_t imm) { a.u64[imm & 1U] = v; return a; }`,
	"__reify_v128_zext_lo_8_16":  `static inline __reify_v128_t __reify_v128_zext_lo_8_16(__reify_v128_t a) { __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = a.u8[i]; return r; }`,
	"__reify_v128_zext_hi_8_16":  `static inline __reify_v128_t __reify_v128_zext_hi_8_16(__reify_v128_t a) { __reify_v128_t r; for (int i = 0; i < 8; i++) r.u16[i] = a.u8[8+i]; return r; }`,
	"__reify_v128_zext_lo_16_32": `static inline __reify_v128_t __reify_v128_zext_lo_16_32(__reify_v128_t a) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.u32[i] = a.u16[i]; return r; }`,
	"__reify_v128_zext_hi_16_32": `static inline __reify_v128_t __reify_v128_zext_hi_16_32(__reify_v128_t a) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.u32[i] = a.u16[4+i]; return r; }`,
	"__reify_v128_zext_lo_32_64": `static inline __reify_v128_t __reify_v128_zext_lo_32_64(__reify_v128_t a) { __reify_v128_t r; r.u64[0] = a.u32[0]; r.u64[1] = a.u32[1]; return r; }`,
	"__reify_v128_zext_hi_32_64": `static inline __reify_v128_t __reify_v128_zext_hi_32_64(__reify_v128_t a) { __reify_v128_t r; r.u64[0] = a.u32[2]; r.u64[1] = a.u32[3]; return r; }`,
	"__reify_v128_zext_lo_8_32":  `static inline __reify_v128_t __reify_v128_zext_lo_8_32(__reify_v128_t a) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.u32[i] = a.u8[i]; return r; }`,
	"__reify_v128_zext_lo_8_64":  `static inline __reify_v128_t __reify_v128_zext_lo_8_64(__reify_v128_t a) { __reify_v128_t r; r.u64[0] = a.u8[0]; r.u64[1] = a.u8[1]; return r; }`,
	"__reify_v128_zext_lo_16_64": `static inline __reify_v128_t __reify_v128_zext_lo_16_64(__reify_v128_t a) { __reify_v128_t r; r.u64[0] = a.u16[0]; r.u64[1] = a.u16[1]; return r; }`,
	"__reify_v128_sext_lo_8_16":  `static inline __reify_v128_t __reify_v128_sext_lo_8_16(__reify_v128_t a) { __reify_v128_t r; for (int i = 0; i < 8; i++) r.i16[i] = a.i8[i]; return r; }`,
	"__reify_v128_sext_hi_8_16":  `static inline __reify_v128_t __reify_v128_sext_hi_8_16(__reify_v128_t a) { __reify_v128_t r; for (int i = 0; i < 8; i++) r.i16[i] = a.i8[8+i]; return r; }`,
	"__reify_v128_sext_lo_16_32": `static inline __reify_v128_t __reify_v128_sext_lo_16_32(__reify_v128_t a) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.i32[i] = a.i16[i]; return r; }`,
	"__reify_v128_sext_hi_16_32": `static inline __reify_v128_t __reify_v128_sext_hi_16_32(__reify_v128_t a) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.i32[i] = a.i16[4+i]; return r; }`,
	"__reify_v128_sext_lo_32_64": `static inline __reify_v128_t __reify_v128_sext_lo_32_64(__reify_v128_t a) { __reify_v128_t r; r.i64[0] = a.i32[0]; r.i64[1] = a.i32[1]; return r; }`,
	"__reify_v128_sext_hi_32_64": `static inline __reify_v128_t __reify_v128_sext_hi_32_64(__reify_v128_t a) { __reify_v128_t r; r.i64[0] = a.i32[2]; r.i64[1] = a.i32[3]; return r; }`,
	"__reify_v128_sext_lo_8_32":  `static inline __reify_v128_t __reify_v128_sext_lo_8_32(__reify_v128_t a) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.i32[i] = a.i8[i]; return r; }`,
	"__reify_v128_sext_lo_8_64":  `static inline __reify_v128_t __reify_v128_sext_lo_8_64(__reify_v128_t a) { __reify_v128_t r; r.i64[0] = a.i8[0]; r.i64[1] = a.i8[1]; return r; }`,
	"__reify_v128_sext_lo_16_64": `static inline __reify_v128_t __reify_v128_sext_lo_16_64(__reify_v128_t a) { __reify_v128_t r; r.i64[0] = a.i16[0]; r.i64[1] = a.i16[1]; return r; }`,
	"__reify_v128_movhlps": `static inline __reify_v128_t __reify_v128_movhlps(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r = a; r.u64[0] = b.u64[1]; return r;
}`,
	"__reify_v128_movlhps": `static inline __reify_v128_t __reify_v128_movlhps(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r = a; r.u64[1] = b.u64[0]; return r;
}`,
	"__reify_v128_movsd": `static inline __reify_v128_t __reify_v128_movsd(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r = a; r.u64[0] = b.u64[0]; return r;
}`,
	"__reify_v128_movss": `static inline __reify_v128_t __reify_v128_movss(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r = a; r.u32[0] = b.u32[0]; return r;
}`,
	"__reify_v128_shufps": `static inline __reify_v128_t __reify_v128_shufps(__reify_v128_t a, __reify_v128_t b, uint32_t imm) {
    __reify_v128_t r;
    r.u32[0] = a.u32[imm & 3U];
    r.u32[1] = a.u32[(imm >> 2) & 3U];
    r.u32[2] = b.u32[(imm >> 4) & 3U];
    r.u32[3] = b.u32[(imm >> 6) & 3U];
    return r;
}`,
	"__reify_v128_shufpd": `static inline __reify_v128_t __reify_v128_shufpd(__reify_v128_t a, __reify_v128_t b, uint32_t imm) {
    __reify_v128_t r;
    r.u64[0] = a.u64[imm & 1U];
    r.u64[1] = b.u64[(imm >> 1) & 1U];
    return r;
}`,
	"__reify_v128_addv_i8":  `static inline uint32_t __reify_v128_addv_i8(__reify_v128_t a) { uint8_t s = 0; for (int i = 0; i < 16; i++) s = (uint8_t)(s + a.u8[i]); return (uint32_t)s; }`,
	"__reify_v128_addv_i16": `static inline uint32_t __reify_v128_addv_i16(__reify_v128_t a) { uint16_t s = 0; for (int i = 0; i < 8; i++) s = (uint16_t)(s + a.u16[i]); return (uint32_t)s; }`,
	"__reify_v128_addv_i32": `static inline uint32_t __reify_v128_addv_i32(__reify_v128_t a) { uint32_t s = 0; for (int i = 0; i < 4; i++) s += a.u32[i]; return s; }`,
	"__reify_v128_addp_i32": `static inline __reify_v128_t __reify_v128_addp_i32(__reify_v128_t a, __reify_v128_t b) {
    __reify_v128_t r;
    r.u32[0] = a.u32[0] + a.u32[1]; r.u32[1] = a.u32[2] + a.u32[3];
    r.u32[2] = b.u32[0] + b.u32[1]; r.u32[3] = b.u32[2] + b.u32[3];
    return r;
}`,
	"__reify_v128_uzp1_i8":  `static inline __reify_v128_t __reify_v128_uzp1_i8(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 8; i++) { r.u8[i] = a.u8[2*i]; r.u8[8+i] = b.u8[2*i]; } return r; }`,
	"__reify_v128_uzp2_i8":  `static inline __reify_v128_t __reify_v128_uzp2_i8(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 8; i++) { r.u8[i] = a.u8[2*i+1]; r.u8[8+i] = b.u8[2*i+1]; } return r; }`,
	"__reify_v128_uzp1_i16": `static inline __reify_v128_t __reify_v128_uzp1_i16(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) { r.u16[i] = a.u16[2*i]; r.u16[4+i] = b.u16[2*i]; } return r; }`,
	"__reify_v128_uzp2_i16": `static inline __reify_v128_t __reify_v128_uzp2_i16(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) { r.u16[i] = a.u16[2*i+1]; r.u16[4+i] = b.u16[2*i+1]; } return r; }`,
	"__reify_v128_uzp1_i32": `static inline __reify_v128_t __reify_v128_uzp1_i32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; r.u32[0] = a.u32[0]; r.u32[1] = a.u32[2]; r.u32[2] = b.u32[0]; r.u32[3] = b.u32[2]; return r; }`,
	"__reify_v128_uzp2_i32": `static inline __reify_v128_t __reify_v128_uzp2_i32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; r.u32[0] = a.u32[1]; r.u32[1] = a.u32[3]; r.u32[2] = b.u32[1]; r.u32[3] = b.u32[3]; return r; }`,
	"__reify_v128_trn1_i8":  `static inline __reify_v128_t __reify_v128_trn1_i8(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 8; i++) { r.u8[2*i] = a.u8[2*i]; r.u8[2*i+1] = b.u8[2*i]; } return r; }`,
	"__reify_v128_trn2_i8":  `static inline __reify_v128_t __reify_v128_trn2_i8(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 8; i++) { r.u8[2*i] = a.u8[2*i+1]; r.u8[2*i+1] = b.u8[2*i+1]; } return r; }`,
	"__reify_v128_trn1_i16": `static inline __reify_v128_t __reify_v128_trn1_i16(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) { r.u16[2*i] = a.u16[2*i]; r.u16[2*i+1] = b.u16[2*i]; } return r; }`,
	"__reify_v128_trn2_i16": `static inline __reify_v128_t __reify_v128_trn2_i16(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) { r.u16[2*i] = a.u16[2*i+1]; r.u16[2*i+1] = b.u16[2*i+1]; } return r; }`,
	"__reify_v128_trn1_i32": `static inline __reify_v128_t __reify_v128_trn1_i32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; r.u32[0] = a.u32[0]; r.u32[1] = b.u32[0]; r.u32[2] = a.u32[2]; r.u32[3] = b.u32[2]; return r; }`,
	"__reify_v128_trn2_i32": `static inline __reify_v128_t __reify_v128_trn2_i32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; r.u32[0] = a.u32[1]; r.u32[1] = b.u32[1]; r.u32[2] = a.u32[3]; r.u32[3] = b.u32[3]; return r; }`,
	"__reify_v128_add_f64":  `static inline __reify_v128_t __reify_v128_add_f64(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; r.f64[0] = a.f64[0] + b.f64[0]; r.f64[1] = a.f64[1] + b.f64[1]; return r; }`,
	"__reify_v128_sub_f64":  `static inline __reify_v128_t __reify_v128_sub_f64(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; r.f64[0] = a.f64[0] - b.f64[0]; r.f64[1] = a.f64[1] - b.f64[1]; return r; }`,
	"__reify_v128_mul_f64":  `static inline __reify_v128_t __reify_v128_mul_f64(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; r.f64[0] = a.f64[0] * b.f64[0]; r.f64[1] = a.f64[1] * b.f64[1]; return r; }`,
	"__reify_v128_div_f64":  `static inline __reify_v128_t __reify_v128_div_f64(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; r.f64[0] = a.f64[0] / b.f64[0]; r.f64[1] = a.f64[1] / b.f64[1]; return r; }`,
	"__reify_v128_add_f32":  `static inline __reify_v128_t __reify_v128_add_f32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.f32[i] = a.f32[i] + b.f32[i]; return r; }`,
	"__reify_v128_sub_f32":  `static inline __reify_v128_t __reify_v128_sub_f32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.f32[i] = a.f32[i] - b.f32[i]; return r; }`,
	"__reify_v128_mul_f32":  `static inline __reify_v128_t __reify_v128_mul_f32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.f32[i] = a.f32[i] * b.f32[i]; return r; }`,
	"__reify_v128_div_f32":  `static inline __reify_v128_t __reify_v128_div_f32(__reify_v128_t a, __reify_v128_t b) { __reify_v128_t r; for (int i = 0; i < 4; i++) r.f32[i] = a.f32[i] / b.f32[i]; return r; }`,
	"__reify_v128_cvtdq2pd": `static inline __reify_v128_t __reify_v128_cvtdq2pd(__reify_v128_t a) { __reify_v128_t r; r.f64[0] = (double)a.i32[0]; r.f64[1] = (double)a.i32[1]; return r; }`,
}

func (e *ssaEmitter) useVecHelper(name string) {
	if e.usedVecHelpers == nil {
		e.usedVecHelpers = make(map[string]bool)
	}
	e.usedVecHelpers[name] = true
	e.hasVec128 = true
}

func (e *ssaEmitter) emitVecHeader() {
	if !e.hasVec128 && len(e.usedVecHelpers) == 0 {
		return
	}
	e.out.WriteString(vec128Typedef)
	names := make([]string, 0, len(e.usedVecHelpers))
	for name := range e.usedVecHelpers {
		if _, ok := vec128HelperDefs[name]; ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		e.out.WriteString(vec128HelperDefs[name])
		e.out.WriteByte('\n')
	}
}

func (e *ssaEmitter) isVec128Value(v ssa.Value) bool {
	if v == nil {
		return false
	}
	if t := e.valueType(v.GetId()); t != nil && t.Kind == TypeVec128 {
		return true
	}
	if vt := v.GetType(); vt != nil && vt.String() == "v128" {
		return true
	}
	return false
}

// isVec128ResultText reports that rendered text is a call to a vector helper
// whose result has the __reify_v128_t union type. Helpers that extract one
// scalar lane are excluded.
func isVec128ResultText(text string) bool {
	s := strings.TrimSpace(text)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if !strings.HasPrefix(s, "__reify_v128_") {
		return false
	}
	end := strings.IndexByte(s, '(')
	if end < 0 {
		return false
	}
	name := s[:end]
	switch name {
	case "__reify_v128_to_u32", "__reify_v128_to_u64", "__reify_v128_movmskb":
		return false
	}
	if strings.Contains(name, "_pextr_") {
		return false
	}
	return true
}

// coerceExprToVec128 turns an arbitrary SSA operand expression into a valid C99
// __reify_v128_t expression without emitting invalid scalar-to-union casts.
func (e *ssaEmitter) coerceExprToVec128(v ssa.Value, expr string) string {
	if e.isVec128Value(v) {
		return expr
	}
	if expr == "" || expr == "0" || expr == "0.0" || expr == "0.0f" {
		e.useVecHelper("__reify_v128_zero")
		return "__reify_v128_zero()"
	}
	if v != nil {
		t := e.valueType(v.GetId())
		if t == nil {
			t = e.cType(v.GetType())
		}
		if t != nil && t.Kind == TypeFloat {
			if t.Bits == 32 {
				e.useVecHelper("__reify_v128_from_u32")
				return fmt.Sprintf("__reify_v128_from_u32(((union { float f; uint32_t u; }){ .f = (float)(%s) }).u)", expr)
			}
			e.useVecHelper("__reify_v128_from_u64")
			return fmt.Sprintf("__reify_v128_from_u64(((union { double d; uint64_t u; }){ .d = (double)(%s) }).u)", expr)
		}
	}
	e.useVecHelper("__reify_v128_from_u64")
	return fmt.Sprintf("__reify_v128_from_u64((uint64_t)(uintptr_t)(%s))", expr)
}

// vecAddrExpr formats a 128-bit memory address operand, relocating constant
// image addresses into __reify_data_N blobs and resolving frame/pointer offsets.
func (e *ssaEmitter) vecAddrExpr(v ssa.Value, expr string) string {
	if v != nil {
		info := e.analyze(v, 0)
		if info.isAbsolute && info.absolute != 0 {
			if blob, off, ok := e.data.ensure(info.absolute); ok {
				return e.data.pointerExpr(blob, off)
			}
		}
		if !info.failed {
			if info.base == "frame" && info.index == "" {
				return offsetExpression("(frame)", info.disp)
			}
			if addr, ok := e.addressExpression(v, info); ok {
				return addr
			}
		}
		if c, ok := ssa.ToConstInst(v); ok {
			if addr, ok := constAddress(c); ok && addr != 0 {
				if blob, off, ok := e.data.ensure(addr); ok {
					return e.data.pointerExpr(blob, off)
				}
			}
		}
	}
	return expr
}

func (e *ssaEmitter) emitVecCall(rawName string, args []string, argVals []ssa.Value) (string, bool) {
	if !strings.HasPrefix(rawName, "__reify_v128_") {
		return "", false
	}
	if _, ok := vec128HelperDefs[rawName]; !ok {
		return "", false
	}
	e.useVecHelper(rawName)
	vecArg := func(i int) string {
		if i >= len(args) {
			e.useVecHelper("__reify_v128_zero")
			return "__reify_v128_zero()"
		}
		var v ssa.Value
		if i < len(argVals) {
			v = argVals[i]
		}
		return e.coerceExprToVec128(v, args[i])
	}
	scalarArg := func(i int, ctype string) string {
		if i >= len(args) {
			return "0"
		}
		var v ssa.Value
		if i < len(argVals) {
			v = argVals[i]
		}
		if e.isVec128Value(v) {
			return fmt.Sprintf("(%s)((%s).u64[0])", ctype, args[i])
		}
		return fmt.Sprintf("(%s)(uintptr_t)(%s)", ctype, args[i])
	}

	switch rawName {
	case "__reify_v128_zero", "__reify_v128_allones":
		return rawName + "()", true
	case "__reify_v128_load":
		if len(args) >= 1 {
			var v ssa.Value
			if len(argVals) > 0 {
				v = argVals[0]
			}
			if e.readableC && v != nil && e.p != nil && e.p.bits == 64 && !e.isBigEndian() {
				info := e.analyze(v, 0)
				if info.base == "frame" && info.local == nil && !info.isAbsolute && info.index == "" {
					if ref, ok := e.frameElement(info, cTypeVec128); ok {
						return ref, true
					}
				}
			}
			return fmt.Sprintf("__reify_v128_load(%s)", wrapMacroArg(e.vecAddrExpr(v, args[0]))), true
		}
	case "__reify_v128_store":
		if len(args) >= 2 {
			var v ssa.Value
			if len(argVals) > 0 {
				v = argVals[0]
			}
			if e.readableC && v != nil && e.p != nil && e.p.bits == 64 && !e.isBigEndian() {
				info := e.analyze(v, 0)
				if info.base == "frame" && info.local == nil && !info.isAbsolute && info.index == "" {
					if ref, ok := e.frameElement(info, cTypeVec128); ok {
						return "(" + ref + " = " + vecArg(1) + ")", true
					}
				}
			}
			return fmt.Sprintf("__reify_v128_store(%s, %s)", wrapMacroArg(e.vecAddrExpr(v, args[0])), vecArg(1)), true
		}
	case "__reify_v128_from_u32", "__reify_v128_splat_u32":
		return fmt.Sprintf("%s(%s)", rawName, scalarArg(0, "uint32_t")), true
	case "__reify_v128_from_u64", "__reify_v128_splat_u64":
		return fmt.Sprintf("%s(%s)", rawName, scalarArg(0, "uint64_t")), true
	case "__reify_v128_splat_u8":
		return fmt.Sprintf("%s(%s)", rawName, scalarArg(0, "uint8_t")), true
	case "__reify_v128_splat_u16":
		return fmt.Sprintf("%s(%s)", rawName, scalarArg(0, "uint16_t")), true
	case "__reify_v128_to_u32", "__reify_v128_to_u64", "__reify_v128_not",
		"__reify_v128_movmskb", "__reify_v128_abs_i8", "__reify_v128_abs_i16", "__reify_v128_abs_i32",
		"__reify_v128_addv_i8", "__reify_v128_addv_i16", "__reify_v128_addv_i32",
		"__reify_v128_zext_lo_8_16", "__reify_v128_zext_hi_8_16",
		"__reify_v128_zext_lo_16_32", "__reify_v128_zext_hi_16_32",
		"__reify_v128_zext_lo_32_64", "__reify_v128_zext_hi_32_64",
		"__reify_v128_zext_lo_8_32", "__reify_v128_zext_lo_8_64", "__reify_v128_zext_lo_16_64",
		"__reify_v128_sext_lo_8_16", "__reify_v128_sext_hi_8_16",
		"__reify_v128_sext_lo_16_32", "__reify_v128_sext_hi_16_32",
		"__reify_v128_sext_lo_32_64", "__reify_v128_sext_hi_32_64",
		"__reify_v128_sext_lo_8_32", "__reify_v128_sext_lo_8_64", "__reify_v128_sext_lo_16_64",
		"__reify_v128_cvtdq2pd":
		return fmt.Sprintf("%s(%s)", rawName, vecArg(0)), true
	case "__reify_v128_shl_i16", "__reify_v128_shl_i32", "__reify_v128_shl_i64",
		"__reify_v128_lshr_i16", "__reify_v128_lshr_i32", "__reify_v128_lshr_i64",
		"__reify_v128_ashr_i16", "__reify_v128_ashr_i32",
		"__reify_v128_shl_bytes", "__reify_v128_shr_bytes":
		return fmt.Sprintf("%s(%s, %s)", rawName, vecArg(0), scalarArg(1, "uint64_t")), true
	case "__reify_v128_shufd", "__reify_v128_shuflw", "__reify_v128_shufhw",
		"__reify_v128_pextr_u8", "__reify_v128_pextr_u16", "__reify_v128_pextr_u32", "__reify_v128_pextr_u64":
		return fmt.Sprintf("%s(%s, %s)", rawName, vecArg(0), scalarArg(1, "uint32_t")), true
	case "__reify_v128_palignr", "__reify_v128_shufps", "__reify_v128_shufpd":
		return fmt.Sprintf("%s(%s, %s, %s)", rawName, vecArg(0), vecArg(1), scalarArg(2, "uint32_t")), true
	case "__reify_v128_pinsr_i8", "__reify_v128_pinsr_i16", "__reify_v128_pinsr_i32":
		return fmt.Sprintf("%s(%s, %s, %s)", rawName, vecArg(0), scalarArg(1, "uint32_t"), scalarArg(2, "uint32_t")), true
	case "__reify_v128_pinsr_i64":
		return fmt.Sprintf("%s(%s, %s, %s)", rawName, vecArg(0), scalarArg(1, "uint64_t"), scalarArg(2, "uint32_t")), true
	default:
		// Binary vector-vector operation.
		return fmt.Sprintf("%s(%s, %s)", rawName, vecArg(0), vecArg(1)), true
	}
	return "", false
}
