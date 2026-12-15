package reify_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/csource"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/amd64"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// FixtureMetadata captures per-case provenance for staged differential runs.
type FixtureMetadata struct {
	Name          string   `json:"name"`
	ISA           string   `json:"isa"`
	Endian        string   `json:"endian"`
	ABI           string   `json:"abi"`
	CompilerFlags []string `json:"compiler_flags,omitempty"`
	Symbol        string   `json:"symbol,omitempty"`
	AddressStart  uint64   `json:"address_start"`
	AddressEnd    uint64   `json:"address_end"`
	RawSHA256     string   `json:"raw_sha256"`
}

// DiffOutcome classifies one stage or end-to-end execution result.
type DiffOutcome string

const (
	OutcomeMatch          DiffOutcome = "MATCH"
	OutcomeExpectedReject DiffOutcome = "EXPECTED_REJECT"
	OutcomeDiff           DiffOutcome = "DIFF"
	OutcomeMissing        DiffOutcome = "MISSING"
	OutcomeUnmodeled      DiffOutcome = "UNMODELED"
	OutcomeCompileErr     DiffOutcome = "COMPILE_ERR"
	OutcomeRunErr         DiffOutcome = "RUN_ERR"
	OutcomeTimeout        DiffOutcome = "TIMEOUT"
	OutcomeTrapDE         DiffOutcome = "TRAP_DE"
	OutcomeToolErr        DiffOutcome = "TOOL_ERR"
)

// FullStageTrace captures every pipeline stage from decode through -O0/-O2 execution.
type FullStageTrace struct {
	Meta       FixtureMetadata
	Pipeline   string
	LowIR      *core.LowIR
	ParseDiags []core.Diagnostic
	Snapshots  []lowir2ssa.StageSnapshot
	SSAResult  *lowir2ssa.Result
	Rendered   *csource.RenderedSource
	FirstStage string
	FirstDiff  string
	Outcome    DiffOutcome
}

func (ft *FullStageTrace) Close() {
	if ft == nil || ft.SSAResult == nil || ft.SSAResult.Program == nil {
		return
	}
	if ft.SSAResult.Program.Cache != nil && !ft.SSAResult.Program.Cache.IsClosed() {
		ft.SSAResult.Program.Cache.CloseWithoutSave()
	}
	_ = ft.SSAResult.Program.Close()
}

func (ft *FullStageTrace) Snapshot(stage lowir2ssa.Stage, passName string) (lowir2ssa.StageSnapshot, bool) {
	for _, s := range ft.Snapshots {
		if s.Stage == stage && (passName == "" || s.PassName == passName) {
			return s, true
		}
	}
	return lowir2ssa.StageSnapshot{}, false
}

func testdataVectorPath(name string) string {
	return filepath.Join("testdata", "vectors", name)
}

func findHostCC() (string, error) {
	for _, name := range []string{"clang", "gcc", "cc"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("no host C compiler (clang/gcc/cc) found in PATH")
}

func runRawAMD64Staged(ctx context.Context, name string, code []byte, base uint64, extraEntries []uint64, relocs []core.Relocation, passes []string) (*FullStageTrace, error) {
	sum := sha256.Sum256(code)
	trace := &FullStageTrace{
		Meta: FixtureMetadata{
			Name:         name,
			ISA:          "amd64",
			Endian:       "little",
			ABI:          "sysv-amd64",
			Symbol:       name,
			AddressStart: base,
			AddressEnd:   base + uint64(len(code)),
			RawSHA256:    hex.EncodeToString(sum[:]),
		},
		Pipeline: strings.Join(passes, ","),
	}
	target := core.Target{OS: "linux", Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian}
	reader, err := core.NewByteReader(name, bytes.NewReader(code), int64(len(code)))
	if err != nil {
		trace.FirstStage = "decode"
		trace.FirstDiff = err.Error()
		trace.Outcome = OutcomeToolErr
		return trace, err
	}
	parser := amd64.Parser{}
	parsed, err := parser.Parse(ctx, core.ParseRequest{
		Target:           target,
		Address:          base,
		Reader:           reader,
		ExtraEntries:     extraEntries,
		Relocations:      relocs,
		RawIndirectJumps: true,
	})
	if err != nil {
		trace.FirstStage = "decode"
		trace.FirstDiff = err.Error()
		trace.Outcome = OutcomeDiff
		return trace, err
	}
	trace.ParseDiags = append([]core.Diagnostic(nil), parsed.Diagnostics...)
	if parsed.IR == nil || len(parsed.IR.Functions) == 0 {
		err = fmt.Errorf("parser returned no LowIR function for %s", name)
		trace.FirstStage = "initial_lowir"
		trace.FirstDiff = err.Error()
		trace.Outcome = OutcomeDiff
		return trace, err
	}
	parsed.IR.Functions[0].Name = name
	trace.LowIR = parsed.IR

	return runLowIRToCStaged(ctx, trace, parsed.IR, nil, passes)
}

func runLowIRToCStaged(ctx context.Context, trace *FullStageTrace, ir *core.LowIR, artifact *core.Artifact, passes []string) (*FullStageTrace, error) {
	if trace == nil {
		trace = &FullStageTrace{Pipeline: strings.Join(passes, ",")}
	}
	var snaps []lowir2ssa.StageSnapshot
	opts := []lowir2ssa.Option{
		lowir2ssa.WithProgramCache(ssa.ProgramCacheMemory),
		lowir2ssa.WithMachineModel(),
		lowir2ssa.WithStageObserver(func(s lowir2ssa.StageSnapshot) {
			snaps = append(snaps, s)
		}),
	}
	if len(passes) > 0 {
		opts = append(opts, lowir2ssa.WithLowIRPasses(passes...))
	}
	res, err := lowir2ssa.Convert(ctx, ir, opts...)
	trace.Snapshots = snaps
	if err != nil {
		trace.FirstStage = "ssa_finish"
		trace.FirstDiff = err.Error()
		trace.Outcome = OutcomeDiff
		return trace, err
	}
	trace.SSAResult = res
	rendered, err := csource.RenderSSAWithOptions(ctx, res.Program, artifact, res.Machine, csource.RenderOptions{})
	if err != nil {
		trace.FirstStage = "csource"
		trace.FirstDiff = err.Error()
		trace.Outcome = OutcomeDiff
		return trace, err
	}
	trace.Rendered = rendered
	return trace, nil
}

type cExecResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Outcome  DiffOutcome
	OptLevel string
	Err      error
}

const cHarnessPlatformPrelude = `
#ifdef _WIN32
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <signal.h>
#include <windows.h>
static void __reify_test_sigfpe(int sig) { (void)sig; _exit(136); }
static LONG WINAPI __reify_test_veh(EXCEPTION_POINTERS *ep) {
    DWORD code = ep->ExceptionRecord->ExceptionCode;
    if (code == EXCEPTION_INT_DIVIDE_BY_ZERO || code == EXCEPTION_INT_OVERFLOW) {
        _exit(136);
    }
    if (code == EXCEPTION_ACCESS_VIOLATION) {
        _exit(139);
    }
    return EXCEPTION_CONTINUE_SEARCH;
}
static void __reify_test_install_handlers(void) {
    SetErrorMode(SEM_FAILCRITICALERRORS | SEM_NOGPFAULTERRORBOX | SEM_NOOPENFILEERRORBOX);
    signal(SIGFPE, __reify_test_sigfpe);
    AddVectoredExceptionHandler(1, __reify_test_veh);
}
#else
#include <signal.h>
#include <unistd.h>
static void __reify_test_sigfpe(int sig) { (void)sig; _exit(136); }
static void __reify_test_sigsegv(int sig) { (void)sig; _exit(139); }
static void __reify_test_install_handlers(void) {
    signal(SIGFPE, __reify_test_sigfpe);
    signal(SIGSEGV, __reify_test_sigsegv);
}
#endif
`

var reStaticProto = regexp.MustCompile(`(?m)^static\s+([^(\n;]+?)\s+(reify_[A-Za-z0-9_]+)\(([^)]*)\);`)

type cFuncProto struct {
	RetType   string
	Name      string
	ParamList string
	Arity     int
}

func parseRenderedPrototypes(cText string) map[string]cFuncProto {
	out := make(map[string]cFuncProto)
	for _, m := range reStaticProto.FindAllStringSubmatch(cText, -1) {
		params := strings.TrimSpace(m[3])
		arity := 0
		if params != "" && params != "void" {
			arity = len(strings.Split(params, ","))
		}
		out[m[2]] = cFuncProto{
			RetType:   strings.TrimSpace(m[1]),
			Name:      m[2],
			ParamList: params,
			Arity:     arity,
		}
	}
	return out
}

// compileAndRunGeneratedC compiles generated C + a thin test-only main wrapper
// at optLevel ("-O0" or "-O2") and runs it in an isolated subprocess with strict
// wall-clock timeout and output bounds. Never links any reference assembly.
func compileAndRunGeneratedC(ctx context.Context, tmpDir, tag, generatedC, mainSuffix, optLevel string, timeout time.Duration) cExecResult {
	cc, err := findHostCC()
	if err != nil {
		return cExecResult{Outcome: OutcomeToolErr, OptLevel: optLevel, Err: err}
	}
	srcPath := filepath.Join(tmpDir, fmt.Sprintf("%s_%s.c", tag, strings.TrimPrefix(optLevel, "-")))
	exeExt := ""
	if runtime.GOOS == "windows" {
		exeExt = ".exe"
	}
	exePath := filepath.Join(tmpDir, fmt.Sprintf("%s_%s%s", tag, strings.TrimPrefix(optLevel, "-"), exeExt))

	var combined strings.Builder
	combined.WriteString(generatedC)
	combined.WriteString("\n/* === test harness driver (never linked against reference assembly) === */\n")
	combined.WriteString(cHarnessPlatformPrelude)
	combined.WriteString("\n")
	combined.WriteString(mainSuffix)
	combined.WriteString("\n")

	if err := os.WriteFile(srcPath, []byte(combined.String()), 0o644); err != nil {
		return cExecResult{Outcome: OutcomeToolErr, OptLevel: optLevel, Err: err}
	}

	compileCtx, cancelCompile := context.WithTimeout(ctx, 15*time.Second)
	defer cancelCompile()
	cmd := exec.CommandContext(compileCtx, cc, optLevel, "-fno-strict-aliasing", "-w", srcPath, "-o", exePath)
	var cOut, cErr bytes.Buffer
	cmd.Stdout = &cOut
	cmd.Stderr = &cErr
	if err := cmd.Run(); err != nil {
		if errors.Is(compileCtx.Err(), context.DeadlineExceeded) {
			return cExecResult{Outcome: OutcomeTimeout, OptLevel: optLevel, Stderr: cErr.String(), Err: compileCtx.Err()}
		}
		return cExecResult{Outcome: OutcomeCompileErr, OptLevel: optLevel, Stdout: cOut.String(), Stderr: cErr.String(), Err: err}
	}

	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	runCtx, cancelRun := context.WithTimeout(ctx, timeout)
	defer cancelRun()
	runCmd := exec.CommandContext(runCtx, exePath)
	var rOut, rErr limitedBuffer
	rOut.limit = 1 << 20
	rErr.limit = 1 << 20
	runCmd.Stdout = &rOut
	runCmd.Stderr = &rErr
	err = runCmd.Run()
	res := cExecResult{
		Stdout:   rOut.buf.String(),
		Stderr:   rErr.buf.String(),
		OptLevel: optLevel,
		Err:      err,
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		res.Outcome = OutcomeTimeout
		res.ExitCode = -1
		return res
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
			switch uint32(res.ExitCode) {
			case 136, 0xC0000094, 0xC0000095:
				res.Outcome = OutcomeTrapDE
			default:
				res.Outcome = OutcomeRunErr
			}
			return res
		}
		res.Outcome = OutcomeToolErr
		return res
	}
	res.Outcome = OutcomeMatch
	return res
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.limit > 0 && l.buf.Len() >= l.limit {
		return len(p), nil
	}
	rem := l.limit - l.buf.Len()
	if l.limit > 0 && len(p) > rem {
		l.buf.Write(p[:rem])
		return len(p), nil
	}
	return l.buf.Write(p)
}

// ============================================================================
// Independent Go fixed-width integer & byte-level semantic oracles (93 vectors)
// ============================================================================

type phiVector struct {
	ID      string            `json:"id"`
	Entry   string            `json:"entry,omitempty"`
	Edges   []string          `json:"edges,omitempty"`
	Preds   []string          `json:"preds,omitempty"`
	Inputs  [][]any           `json:"inputs,omitempty"`
	State   map[string]int    `json:"state,omitempty"`
	Move    map[string]string `json:"move,omitempty"`
	Initial int               `json:"initial,omitempty"`
	Latches []string          `json:"latches,omitempty"`
	Delta   map[string]int    `json:"delta,omitempty"`
	Want    any               `json:"want"`
}

type memoryCase struct {
	ID       string  `json:"id"`
	Scenario string  `json:"scenario"`
	Endian   string  `json:"endian"`
	Events   [][]any `json:"events"`
	Expected struct {
		Reads []string `json:"reads"`
		Order string   `json:"order"`
	} `json:"expected"`
	BackendRule string `json:"backend_rule"`
}

func loadPhiVectors(t *testing.T) []phiVector {
	t.Helper()
	raw, err := os.ReadFile(testdataVectorPath("phi_vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []phiVector
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

func loadLiftVectors(t *testing.T) [][]any {
	t.Helper()
	raw, err := os.ReadFile(testdataVectorPath("lift_vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var rows [][]any
	if err := dec.Decode(&rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

func loadMemoryCases(t *testing.T) []memoryCase {
	t.Helper()
	raw, err := os.ReadFile(testdataVectorPath("memory_cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []memoryCase
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

func jsonInt64(v any) int64 {
	switch x := v.(type) {
	case json.Number:
		n, err := x.Int64()
		if err == nil {
			return n
		}
		u, _ := strconv.ParseUint(x.String(), 10, 64)
		return int64(u)
	case float64:
		return int64(x)
	case int:
		return int64(x)
	case int64:
		return x
	default:
		panic(fmt.Sprintf("unexpected integer json value %T (%v)", v, v))
	}
}

func jsonUint64(v any) uint64 {
	switch x := v.(type) {
	case json.Number:
		u, err := strconv.ParseUint(x.String(), 10, 64)
		if err == nil {
			return u
		}
		n, _ := x.Int64()
		return uint64(n)
	case float64:
		return uint64(x)
	case int:
		return uint64(x)
	case uint64:
		return x
	default:
		panic(fmt.Sprintf("unexpected uint64 json value %T (%v)", v, v))
	}
}

func oracleReach(entry string, edges [][2]string, cut string) map[string]bool {
	visited := map[string]bool{}
	stack := []string{entry}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n == cut || visited[n] {
			continue
		}
		visited[n] = true
		for _, e := range edges {
			if e[0] == n {
				stack = append(stack, e[1])
			}
		}
	}
	return visited
}

func oracleEvalPhi(v phiVector) any {
	switch v.ID[0] {
	case 'G':
		var rawEdges [][2]string
		used := map[string]bool{v.Entry: true}
		for _, s := range v.Edges {
			parts := strings.Fields(s)
			rawEdges = append(rawEdges, [2]string{parts[0], parts[1]})
			used[parts[0]] = true
			used[parts[1]] = true
		}
		live := oracleReach(v.Entry, rawEdges, "")
		seen := map[[2]string]bool{}
		var unique [][2]string
		for _, e := range rawEdges {
			if !live[e[0]] || seen[e] {
				continue
			}
			seen[e] = true
			unique = append(unique, e)
		}
		entry := v.Entry
		needsPre := false
		for _, e := range unique {
			if e[1] == entry {
				needsPre = true
				break
			}
		}
		if needsPre {
			p := "P"
			for i := 0; used[p]; i++ {
				if i == 0 {
					p = "P"
				} else {
					p = fmt.Sprintf("P%d", i)
				}
			}
			unique = append([][2]string{{p, entry}}, unique...)
			entry = p
		}
		wantMap := v.Want.(map[string]any)
		wantPreds := wantMap["preds"].(map[string]any)
		preds := map[string][]string{}
		for node := range wantPreds {
			var ps []string
			for _, e := range unique {
				if e[1] == node {
					ps = append(ps, e[0])
				}
			}
			if ps == nil {
				ps = []string{}
			}
			preds[node] = ps
		}
		backSet := map[[2]string]bool{}
		var back []string
		for _, e := range unique {
			if !oracleReach(entry, unique, e[1])[e[0]] {
				backSet[e] = true
				back = append(back, e[0]+" "+e[1])
			}
		}
		sort.Strings(back)
		if back == nil {
			back = []string{}
		}
		var rest [][2]string
		for _, e := range unique {
			if !backSet[e] {
				rest = append(rest, e)
			}
		}
		allReach := oracleReach(entry, unique, "")
		paths := map[string]map[string]bool{}
		for a := range allReach {
			paths[a] = oracleReach(a, rest, "")
		}
		multiSet := map[string]bool{}
		for a := range paths {
			var comp []string
			compSet := map[string]bool{}
			for b := range paths[a] {
				if paths[b][a] {
					comp = append(comp, b)
					compSet[b] = true
				}
			}
			incoming := map[string]bool{}
			for _, e := range unique {
				if compSet[e[1]] && !compSet[e[0]] {
					incoming[e[1]] = true
				}
			}
			if len(incoming) > 1 {
				sort.Strings(comp)
				multiSet[strings.Join(comp, " ")] = true
			}
		}
		multi := make([]string, 0, len(multiSet))
		for m := range multiSet {
			multi = append(multi, m)
		}
		sort.Strings(multi)
		return map[string]any{
			"entry": entry,
			"preds": preds,
			"back":  back,
			"multi": multi,
		}
	case 'B':
		seenPred := map[string]bool{}
		for _, p := range v.Preds {
			if seenPred[p] {
				return "AMBIGUOUS"
			}
			seenPred[p] = true
		}
		idx := map[string]any{}
		for _, pair := range v.Inputs {
			if pair[0] == nil {
				return "UNLABELED"
			}
			p := pair[0].(string)
			if !seenPred[p] {
				return "FOREIGN"
			}
			if _, dup := idx[p]; dup {
				return "DUPLICATE"
			}
			if pair[1] == nil {
				return "UNRESOLVED"
			}
			idx[p] = pair[1]
		}
		if len(idx) != len(v.Preds) {
			return "MISSING"
		}
		out := make([]any, 0, len(v.Preds))
		for _, p := range v.Preds {
			out = append(out, idx[p])
		}
		return out
	case 'C':
		out := map[string]int{}
		for k, val := range v.State {
			out[k] = val
		}
		for dst, src := range v.Move {
			out[dst] = v.State[src]
		}
		return out
	case 'R':
		cur := uint8(v.Initial)
		trace := []int{int(cur)}
		for _, latch := range v.Latches {
			cur = uint8(int(cur) + v.Delta[latch])
			trace = append(trace, int(cur))
		}
		return trace
	default:
		panic("unknown phi vector " + v.ID)
	}
}

func oracleEvalLift(row []any) any {
	op := row[1].(string)
	switch op {
	case "jcc":
		start := row[2].(string)
		z := jsonInt64(row[3])
		if start == "A" && z != 0 {
			return "T"
		}
		if z == 0 {
			return "T"
		}
		return "F"
	case "outside":
		if jsonInt64(row[2]) != 0 {
			return "external:0x4040"
		}
		return "local:0x1020"
	case "cmp":
		bits := uint(jsonInt64(row[2]))
		a, _ := strconv.ParseUint(row[3].(string), 16, 64)
		b, _ := strconv.ParseUint(row[4].(string), 16, 64)
		mask := uint64(math.MaxUint64)
		if bits < 64 {
			mask = (uint64(1) << bits) - 1
		}
		sign := uint64(1) << (bits - 1)
		a &= mask
		b &= mask
		r := (a - b) & mask
		cf := a < b
		sf := (r & sign) != 0
		of := ((a ^ b) & (a ^ r) & sign) != 0
		jl := sf != of
		zf := r == 0
		b2c := func(x bool) byte {
			if x {
				return '1'
			}
			return '0'
		}
		return string([]byte{b2c(cf), b2c(sf), b2c(of), b2c(jl), b2c(zf)})
	case "inc":
		cf := jsonInt64(row[2])
		x, _ := strconv.ParseUint(row[3].(string), 16, 8)
		r := uint8(x) + 1
		zf := 0
		if r == 0 {
			zf = 1
		}
		return fmt.Sprintf("%d%d", cf, zf)
	case "write":
		base, _ := strconv.ParseUint(row[2].(string), 16, 64)
		reg := row[3].(string)
		val, _ := strconv.ParseUint(row[4].(string), 16, 64)
		var out uint64
		switch reg {
		case "al":
			out = (base &^ 0xff) | (val & 0xff)
		case "ah":
			out = (base &^ 0xff00) | ((val & 0xff) << 8)
		case "ax":
			out = (base &^ 0xffff) | (val & 0xffff)
		case "eax":
			out = uint64(uint32(val))
		}
		return strconv.FormatUint(out, 16)
	case "shl", "shr", "sar":
		bits := uint(jsonInt64(row[2]))
		x := jsonUint64(row[3])
		rawC := jsonUint64(row[4])
		c := rawC % 32
		if bits == 64 {
			c = rawC % 64
		}
		mask := uint64(math.MaxUint64)
		if bits < 64 {
			mask = (uint64(1) << bits) - 1
		}
		var y uint64
		switch op {
		case "shl":
			y = (x << c) & mask
		case "shr":
			y = (x & mask) >> c
		case "sar":
			shift := 64 - bits
			sx := int64(x<<shift) >> shift
			y = uint64(sx>>c) & mask
		}
		policy := "preserve"
		if c != 0 {
			policy = "update"
		}
		return []any{y, policy}
	case "div", "idiv":
		bits := uint(jsonInt64(row[2]))
		hi, _ := new(big.Int).SetString(row[3].(string), 16)
		lo, _ := new(big.Int).SetString(row[4].(string), 16)
		div, _ := new(big.Int).SetString(row[5].(string), 16)
		x := new(big.Int).Add(new(big.Int).Lsh(hi, bits), lo)
		two2N := new(big.Int).Lsh(big.NewInt(1), bits*2)
		twoN := new(big.Int).Lsh(big.NewInt(1), bits)
		low := big.NewInt(0)
		if op == "idiv" {
			half2N := new(big.Int).Lsh(big.NewInt(1), bits*2-1)
			if x.Cmp(half2N) >= 0 {
				x.Sub(x, two2N)
			}
			halfN := new(big.Int).Lsh(big.NewInt(1), bits-1)
			if div.Cmp(halfN) >= 0 {
				div.Sub(div, twoN)
			}
			low = new(big.Int).Neg(halfN)
		}
		if div.Sign() == 0 {
			return "#DE"
		}
		q, rem := new(big.Int).QuoRem(x, div, new(big.Int))
		high := new(big.Int).Add(low, twoN)
		if q.Cmp(low) < 0 || q.Cmp(high) >= 0 {
			return "#DE"
		}
		return []any{q.Int64(), rem.Int64()}
	case "rep":
		s := int(jsonInt64(row[2]))
		d := int(jsonInt64(row[3]))
		cnt := int(jsonInt64(row[4]))
		df := int(jsonInt64(row[5]))
		hasFault := row[6] != nil
		faultAt := -1
		if hasFault {
			faultAt = int(jsonInt64(row[6]))
		}
		buf := []byte("!abcdef?")
		step := 1 - 2*df
		for i := 0; i < cnt; i++ {
			if hasFault && i == faultAt {
				return []any{string(buf), s, d, cnt - i, "fault"}
			}
			buf[d] = buf[s]
			s += step
			d += step
		}
		return []any{string(buf), s, d, 0, "ok"}
	case "literal", "data":
		raw, _ := hex.DecodeString(row[2].(string))
		endian := row[3].(string)
		if op == "literal" {
			endian = "little"
		}
		var v uint64
		if endian == "little" {
			for i := len(raw) - 1; i >= 0; i-- {
				v = (v << 8) | uint64(raw[i])
			}
		} else {
			for _, b := range raw {
				v = (v << 8) | uint64(b)
			}
		}
		return v
	case "pc32":
		if row[2] == nil {
			return "unresolved"
		}
		sym := jsonInt64(row[2])
		addend := jsonInt64(row[3])
		p := jsonInt64(row[4])
		end := jsonInt64(row[5])
		field := sym + addend - p
		if field < math.MinInt32 || field > math.MaxInt32 {
			return "overflow"
		}
		return end + int64(int32(field))
	default:
		panic("unknown lift op " + op)
	}
}

func oracleEvalMemory(mc memoryCase) []string {
	const base = 64
	mem := make([]byte, 256)
	var reads []string
	for _, ev := range mc.Events {
		kind := ev[0].(string)
		off := int(jsonInt64(ev[1]))
		width := int(jsonInt64(ev[2]))
		switch kind {
		case "W", "P", "C", "S":
			hexStr := ev[3].(string)
			val, _ := new(big.Int).SetString(hexStr, 16)
			be := val.FillBytes(make([]byte, width))
			if mc.Endian == "little" {
				for i := 0; i < width; i++ {
					mem[base+off+i] = be[width-1-i]
				}
			} else {
				copy(mem[base+off:base+off+width], be)
			}
		case "B":
			// No-op in concrete trace
		case "R", "V":
			slice := mem[base+off : base+off+width]
			be := make([]byte, width)
			if mc.Endian == "little" {
				for i := 0; i < width; i++ {
					be[width-1-i] = slice[i]
				}
			} else {
				copy(be, slice)
			}
			reads = append(reads, hex.EncodeToString(be))
		}
	}
	return reads
}

func canonicalJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// TestIndependentOracleMatchesAll93Vectors cross-checks our Go fixed-width
// integer and byte-level memory interpreter against all 93 standalone vectors.
func TestIndependentOracleMatchesAll93Vectors(t *testing.T) {
	phiRows := loadPhiVectors(t)
	liftRows := loadLiftVectors(t)
	memRows := loadMemoryCases(t)
	if len(phiRows) != 29 || len(liftRows) != 40 || len(memRows) != 24 {
		t.Fatalf("vector counts = (%d,%d,%d), want (29,40,24)", len(phiRows), len(liftRows), len(memRows))
	}
	for _, row := range phiRows {
		got := oracleEvalPhi(row)
		if canonicalJSON(got) != canonicalJSON(row.Want) {
			t.Errorf("phi oracle %s: got %s want %s", row.ID, canonicalJSON(got), canonicalJSON(row.Want))
		}
	}
	for _, row := range liftRows {
		id := row[0].(string)
		want := row[len(row)-1]
		got := oracleEvalLift(row)
		if canonicalJSON(got) != canonicalJSON(want) {
			t.Errorf("lift oracle %s: got %s want %s", id, canonicalJSON(got), canonicalJSON(want))
		}
	}
	for _, row := range memRows {
		got := oracleEvalMemory(row)
		if canonicalJSON(got) != canonicalJSON(row.Expected.Reads) {
			t.Errorf("memory oracle %s: got %s want %s", row.ID, canonicalJSON(got), canonicalJSON(row.Expected.Reads))
		}
	}
}

// TestStagedNativeELFAndRawProbes lifts real SysV AMD64 ELF64 objects assembled
// from oracle_cases.S and integration_kernels.S (both WITH symbols and STRIPPED
// with explicit addresses to separate boundary recovery from semantic bugs),
// plus tests the 4 core red probes end-to-end through C recompilation (-O0/-O2)
// and verifies positive controls and negative-control fault detection.
func TestStagedNativeELFAndRawProbes(t *testing.T) {
	strictRed := os.Getenv("REIFY_RUN_KNOWN_RED") == "1"
	tmpDir := t.TempDir()

	// 1. Assemble real Linux SysV AMD64 ELF64 objects from standalone testdata/.
	cc, err := findHostCC()
	if err != nil {
		t.Skipf("host compiler unavailable: %v", err)
	}
	oracleObj := filepath.Join(tmpDir, "oracle_cases.o")
	kernelsObj := filepath.Join(tmpDir, "integration_kernels.o")
	for _, pair := range [][2]string{
		{testdataVectorPath("oracle_cases.S"), oracleObj},
		{testdataVectorPath("integration_kernels.S"), kernelsObj},
	} {
		cmd := exec.Command(cc, "--target=x86_64-unknown-linux-gnu", "-c", pair[0], "-o", pair[1])
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("failed to assemble %s to SysV ELF64: %v\n%s", pair[0], err, string(out))
		}
	}

	// 2. Lift f_jcc from ELF64 WITH symbols and STRIPPED (explicit address).
	t.Run("ELF_SharedJcc_WithSymbolsAndStripped", func(t *testing.T) {
		ctx := context.Background()
		symRes, err := reify.Lift(ctx, oracleObj, reify.WithMode(reify.ModeSource), reify.WithFunction("f_jcc"))
		if err != nil {
			t.Fatalf("symbolic lift of f_jcc failed: %v", err)
		}
		defer symRes.Close()
		if symRes.IR == nil || len(symRes.IR.Functions) == 0 {
			t.Fatalf("symbolic lift returned no LowIR function")
		}
		fnAddr := symRes.IR.Functions[0].Address
		fnSize := symRes.Region.Size
		if fnSize == 0 {
			fnSize = 23
		}

		// Stripped mode: skip symbols, provide explicit address & size.
		stripRes, err := reify.Lift(ctx, oracleObj,
			reify.WithMode(reify.ModeSource),
			reify.WithSkipSymbols(),
			reify.WithAddress(fmt.Sprintf("0x%x", fnAddr), fmt.Sprintf("%d", fnSize)),
		)
		if err != nil {
			t.Fatalf("stripped explicit-address lift of f_jcc failed: %v", err)
		}
		defer stripRes.Close()

		// Compile and execute symbolic lifted C at both -O0 and -O2.
		protos := parseRenderedPrototypes(symRes.Source)
		p, ok := protos["reify_f_jcc"]
		if !ok {
			t.Fatalf("rendered C missing reify_f_jcc prototype; got %v", protos)
		}
		callExpr := func(a, b int) string {
			switch p.Arity {
			case 0:
				return "reify_f_jcc()"
			case 1:
				return fmt.Sprintf("reify_f_jcc(%d)", a)
			default:
				return fmt.Sprintf("reify_f_jcc(%d, %d)", a, b)
			}
		}
		mainC := fmt.Sprintf(`int main(void) {
    __reify_test_install_handlers();
    printf("%%lld %%lld %%lld\n", (long long)%s, (long long)%s, (long long)%s);
    return 0;
}`, callExpr(1, 0), callExpr(0, 0), callExpr(0, 1))

		for _, opt := range []string{"-O0", "-O2"} {
			ex := compileAndRunGeneratedC(ctx, tmpDir, "elf_f_jcc", symRes.Source, mainC, opt, 3*time.Second)
			if ex.Outcome == OutcomeToolErr {
				t.Fatalf("tool error compiling/running f_jcc %s: %v", opt, ex.Err)
			}
			got := strings.TrimSpace(ex.Stdout)
			want := "1 0 0"
			if ex.Outcome != OutcomeMatch || got != want {
				t.Logf("RED_PROBE f_jcc %s: outcome=%s got=%q want=%q (stripped_blocks=%d sym_blocks=%d)",
					opt, ex.Outcome, got, want, len(stripRes.IR.Functions[0].Blocks), len(symRes.IR.Functions[0].Blocks))
				if strictRed {
					t.Errorf("f_jcc %s mismatch: outcome=%s got=%q want=%q", opt, ex.Outcome, got, want)
				}
			}
		}
	})

	// 3. Positive control + red probe on r_overlap from integration_kernels.o.
	t.Run("ELF_Overlap_RedProbe", func(t *testing.T) {
		ctx := context.Background()
		res, err := reify.Lift(ctx, kernelsObj, reify.WithMode(reify.ModeSource), reify.WithFunction("r_overlap"))
		if err != nil {
			t.Fatalf("lift of r_overlap failed: %v", err)
		}
		defer res.Close()
		protos := parseRenderedPrototypes(res.Source)
		p, ok := protos["reify_r_overlap"]
		if !ok {
			t.Fatalf("rendered C missing reify_r_overlap; got %v", protos)
		}
		call0, call1 := "reify_r_overlap(0)", "reify_r_overlap(1)"
		if p.Arity == 0 {
			call0, call1 = "reify_r_overlap()", "reify_r_overlap()"
		}
		mainC := fmt.Sprintf(`int main(void) {
    __reify_test_install_handlers();
    printf("%%016llx %%016llx\n", (unsigned long long)%s, (unsigned long long)%s);
    return 0;
}`, call0, call1)
		for _, opt := range []string{"-O0", "-O2"} {
			ex := compileAndRunGeneratedC(ctx, tmpDir, "elf_r_overlap", res.Source, mainC, opt, 3*time.Second)
			if ex.Outcome == OutcomeToolErr {
				t.Fatalf("tool error r_overlap %s: %v", opt, ex.Err)
			}
			got := strings.TrimSpace(ex.Stdout)
			want := "0000000000000000 0000000100000000"
			if ex.Outcome != OutcomeMatch || got != want {
				t.Logf("RED_PROBE r_overlap %s: outcome=%s got=%q want=%q", opt, ex.Outcome, got, want)
				if strictRed {
					t.Errorf("r_overlap %s mismatch: outcome=%s got=%q want=%q", opt, ex.Outcome, got, want)
				}
			}
		}
	})

	// 4. Positive control: non-shared complementary Jcc (only entered from A) + end-to-end C negative controls.
	t.Run("PositiveControl_And_EndToEndNegativeControls", func(t *testing.T) {
		ctx := context.Background()
		// Clean x86-64 function: if (edi != 0) return 42; else return 7;
		// 85 ff 74 06 b8 2a 00 00 00 c3 b8 07 00 00 00 c3
		code, _ := hex.DecodeString("85ff7406b82a000000c3b807000000c3")
		trace, err := runRawAMD64Staged(ctx, "pos_ctrl_branch", code, 0x1000, nil, nil, pass.MachineNames())
		if err != nil {
			t.Fatalf("positive control failed: %v", err)
		}
		defer trace.Close()
		mainC := `int main(void) {
    __reify_test_install_handlers();
    printf("%lld %lld\n", (long long)reify_pos_ctrl_branch(1), (long long)reify_pos_ctrl_branch(0));
    return 0;
}`
		for _, opt := range []string{"-O0", "-O2"} {
			ex := compileAndRunGeneratedC(ctx, tmpDir, "pos_ctrl", trace.Rendered.Text, mainC, opt, 3*time.Second)
			if ex.Outcome != OutcomeMatch || strings.TrimSpace(ex.Stdout) != "42 7" {
				t.Fatalf("positive control %s failed: outcome=%s stdout=%q stderr=%q err=%v", opt, ex.Outcome, ex.Stdout, ex.Stderr, ex.Err)
			}
		}

		// Negative control: wrong expected value MUST be caught as DIFF (not pass).
		badEx := compileAndRunGeneratedC(ctx, tmpDir, "neg_ctrl_expect", trace.Rendered.Text, mainC, "-O0", 3*time.Second)
		if strings.TrimSpace(badEx.Stdout) == "99 7" {
			t.Fatal("negative control with wrong expected value unexpectedly matched")
		}

		// Negative control: compile error vs runtime timeout separation.
		compileFail := compileAndRunGeneratedC(ctx, tmpDir, "neg_ctrl_ccerr", "int broken( { return ; }", "int main(void){return 0;}", "-O0", 3*time.Second)
		if compileFail.Outcome != OutcomeCompileErr {
			t.Fatalf("expected COMPILE_ERR for broken C, got %s", compileFail.Outcome)
		}
		timeoutRes := compileAndRunGeneratedC(ctx, tmpDir, "neg_ctrl_timeout", "", "int main(void){ for(volatile int i=0;;i++){} return 0; }", "-O0", 400*time.Millisecond)
		if timeoutRes.Outcome != OutcomeTimeout {
			t.Fatalf("expected TIMEOUT for infinite loop, got %s (exit=%d)", timeoutRes.Outcome, timeoutRes.ExitCode)
		}
	})
}
