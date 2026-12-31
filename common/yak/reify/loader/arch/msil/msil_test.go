package msil

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source"
	"github.com/yaklang/yaklang/common/yak/reify/loader/internal/dotnetmeta"
)

func TestOpcodeTableHasLegacyEncodings(t *testing.T) {
	for _, name := range []string{"nop", "ret", "switch", "ldstr", "callvirt", "stfld", "arglist", "ldftn", "rethrow"} {
		if _, ok := opcodeByName[name]; !ok {
			t.Fatalf("opcode %q is missing", name)
		}
	}
	if got := cilOneByte[0x2a].name; got != "ret" {
		t.Fatalf("0x2a = %q, want ret", got)
	}
	if got := cilTwoByte[0x00].name; got != "arglist" {
		t.Fatalf("0xfe00 = %q, want arglist", got)
	}
}

func TestFactsDescribeVirtualRegisters(t *testing.T) {
	facts := Facts()
	if len(facts.Registers.Arguments) < 8 || facts.Registers.Return == "" || facts.Frame.StackPointer == "" {
		t.Fatalf("facts = %+v", facts)
	}
	if facts.Registers.Width != 64 || facts.Frame.StackGrowth != -1 {
		t.Fatalf("facts widths = %+v", facts)
	}
}

func TestParserContract(t *testing.T) {
	parser := Parser{}
	if parser.Kind() != core.ArchMSIL || parser.Name() != "msil" || !parser.Available() {
		t.Fatalf("parser identity = %s/%s/%v", parser.Kind(), parser.Name(), parser.Available())
	}
	if err := parser.Check(core.Target{Architecture: core.ArchMSIL, Bits: 64}); err != nil {
		t.Fatal(err)
	}
	if err := parser.Check(core.Target{Architecture: core.ArchAMD64, Bits: 64}); err == nil {
		t.Fatal("msil accepted an amd64 target")
	}
	if err := parser.Check(core.Target{Architecture: core.ArchMSIL, Bits: 16}); err == nil {
		t.Fatal("msil accepted a 16-bit target")
	}
}

func TestDecodeBodyRejectsInvalidRequests(t *testing.T) {
	meta := &dotnetmeta.Image{}
	cases := []struct {
		name   string
		req    core.ParseRequest
		meta   *dotnetmeta.Image
		method *dotnetmeta.Method
	}{
		{name: "nil method", meta: meta},
		{name: "no rva", meta: meta, method: &dotnetmeta.Method{Name: "M"}},
		{name: "not IL", meta: meta, method: &dotnetmeta.Method{Name: "M", RVA: 0x1000, ImplFlags: 1}},
		{name: "no reader", meta: meta, method: &dotnetmeta.Method{Name: "M", RVA: 0x1000}},
	}
	for _, item := range cases {
		if _, _, err := decodeBody(item.req, item.meta, item.method); err == nil {
			t.Fatalf("%s accepted", item.name)
		}
	}
}

func decoderFor(code []byte) *ilDecoder {
	return &ilDecoder{code: code, meta: &dotnetmeta.Image{}, method: &dotnetmeta.Method{Name: "M"}}
}

func TestILDecoderInstructionOffsetsAndBranches(t *testing.T) {
	decoder := decoderFor([]byte{
		0x2b, 0x00, // br.s IL_0002
		0x2a, // ret
	})
	decoder.decode()
	if len(decoder.diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v", decoder.diagnostics)
	}
	if len(decoder.instructions) != 2 {
		t.Fatalf("instructions = %+v", decoder.instructions)
	}
	branch := decoder.instructions[0]
	if branch.Name != "br.s" || branch.Offset != 0 || branch.Size != 2 || branch.Operand != "IL_0002" ||
		len(branch.Targets) != 1 || branch.Targets[0] != 2 {
		t.Fatalf("branch = %+v", branch)
	}
	if ret := decoder.instructions[1]; ret.Name != "ret" || ret.Offset != 2 || ret.Size != 1 || len(ret.Raw) != 1 {
		t.Fatalf("ret = %+v", ret)
	}
}

func TestILDecoderReportsMalformedCode(t *testing.T) {
	unknown := decoderFor([]byte{0xfe, 0xff})
	unknown.decode()
	if len(unknown.instructions) != 0 || len(unknown.diagnostics) == 0 || unknown.diagnostics[0].Code != "il-unknown-opcode" {
		t.Fatalf("unknown diagnostics = %+v", unknown.diagnostics)
	}
	badTarget := decoderFor([]byte{0x2b, 0x7f, 0x2a})
	badTarget.decode()
	if len(badTarget.diagnostics) == 0 || badTarget.diagnostics[0].Code != "il-truncated" {
		t.Fatalf("bad target diagnostics = %+v", badTarget.diagnostics)
	}
	truncated := decoderFor([]byte{0x20, 0x01, 0x00})
	truncated.decode()
	if len(truncated.diagnostics) == 0 || truncated.diagnostics[0].Code != "il-truncated" {
		t.Fatalf("truncated diagnostics = %+v", truncated.diagnostics)
	}
}

func TestBuildFunctionSplitsBlocksAndEmitsLowIR(t *testing.T) {
	meta := &dotnetmeta.Image{Types: []dotnetmeta.Type{{FullName: "Program"}}}
	method := &dotnetmeta.Method{Token: 0x06000001, Name: "Main", DeclaringType: 0}
	body := &MethodBody{
		HeaderSize: 1,
		CodeSize:   5,
		Instructions: []Instruction{
			{Offset: 0, Size: 1, Name: "ldc.i4.1"},
			{Offset: 1, Size: 2, Name: "brtrue.s", Targets: []uint32{4}},
			{Offset: 3, Size: 1, Name: "nop"},
			{Offset: 4, Size: 1, Name: "ret"},
		},
	}
	req := core.ParseRequest{Target: core.Target{Architecture: core.ArchMSIL, Bits: 64}, Address: 0x140001000}
	ir, diagnostics := liftMethod(req, meta, method, body)
	if len(diagnostics) > 0 && diagnostics[0].Code != "il-block-end" {
		t.Fatalf("unexpected diagnostics = %+v", diagnostics)
	}
	if len(ir.Functions) != 1 {
		t.Fatalf("functions = %+v", ir.Functions)
	}
	fn := ir.Functions[0]
	if fn.Name != "Program::Main" || fn.Address != 0x140001000 || len(fn.Blocks) != 3 {
		t.Fatalf("function = %+v", fn)
	}
	if fn.Blocks[0].Address != 0x140001001 {
		t.Fatalf("first block address = 0x%x", fn.Blocks[0].Address)
	}
	if fn.Blocks[0].Instructions[len(fn.Blocks[0].Instructions)-1].Kind != core.OpBranch {
		t.Fatalf("first block = %+v", fn.Blocks[0])
	}
	if len(fn.Blocks[1].Instructions) < 2 || fn.Blocks[1].Instructions[len(fn.Blocks[1].Instructions)-1].Kind != core.OpJump {
		t.Fatalf("fallthrough block = %+v", fn.Blocks[1])
	}
}

func TestParseRequiresMappedMetadata(t *testing.T) {
	parser := Parser{}
	_, err := parser.Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{Architecture: core.ArchMSIL, Bits: 64},
		Address: 0x140001000,
	})
	if err == nil {
		t.Fatal("msil parse accepted a request without mapped CLI data")
	}
	if _, err := parser.Disassemble(context.Background(), core.ParseRequest{
		Target:  core.Target{Architecture: core.ArchMSIL, Bits: 64},
		Address: 0x140001000,
	}); err == nil {
		t.Fatal("msil disassemble accepted a request without mapped CLI data")
	}
}

func writeTestValue(t *testing.T, buffer *bytes.Buffer, value any) {
	t.Helper()
	if err := binary.Write(buffer, binary.LittleEndian, value); err != nil {
		t.Fatal(err)
	}
}

func metadataWithUserString(t *testing.T) []byte {
	t.Helper()
	stringsHeap := []byte("\x00test\x00Program\x00Test\x00")
	blobHeap := []byte{0x00, 0x03, 0x00, 0x00, 0x01}
	userStringHeap := []byte{0x00, 0x05, 'h', 0, 'i', 0, 0x01}

	var tables bytes.Buffer
	writeTestValue(t, &tables, uint32(0))
	tables.Write([]byte{2, 0, 0, 1})
	writeTestValue(t, &tables, uint64(0x45))
	writeTestValue(t, &tables, uint64(0))
	writeTestValue(t, &tables, uint32(1))
	writeTestValue(t, &tables, uint32(1))
	writeTestValue(t, &tables, uint32(1))
	writeTestValue(t, &tables, uint16(0))
	writeTestValue(t, &tables, uint16(1))
	writeTestValue(t, &tables, uint16(0))
	writeTestValue(t, &tables, uint16(0))
	writeTestValue(t, &tables, uint16(0))
	writeTestValue(t, &tables, uint32(0))
	writeTestValue(t, &tables, uint16(6))
	writeTestValue(t, &tables, uint16(0))
	writeTestValue(t, &tables, uint16(0))
	writeTestValue(t, &tables, uint16(1))
	writeTestValue(t, &tables, uint16(1))
	writeTestValue(t, &tables, uint32(0x1000))
	writeTestValue(t, &tables, uint16(0))
	writeTestValue(t, &tables, uint16(0x16))
	writeTestValue(t, &tables, uint16(14))
	writeTestValue(t, &tables, uint16(1))
	writeTestValue(t, &tables, uint16(1))

	const rootHeaderSize = 92
	version := append([]byte("v4.0.30319"), 0, 0)
	var root bytes.Buffer
	root.WriteString("BSJB")
	writeTestValue(t, &root, uint16(1))
	writeTestValue(t, &root, uint16(1))
	writeTestValue(t, &root, uint32(0))
	writeTestValue(t, &root, uint32(len(version)))
	root.Write(version)
	writeTestValue(t, &root, uint16(0))
	writeTestValue(t, &root, uint16(4))
	writeTestValue(t, &root, uint32(rootHeaderSize))
	writeTestValue(t, &root, uint32(tables.Len()))
	root.WriteString("#~")
	root.Write([]byte{0, 0})
	stringsOffset := rootHeaderSize + tables.Len()
	writeTestValue(t, &root, uint32(stringsOffset))
	writeTestValue(t, &root, uint32(len(stringsHeap)))
	root.WriteString("#Strings")
	root.Write([]byte{0, 0, 0, 0})
	blobOffset := stringsOffset + len(stringsHeap)
	writeTestValue(t, &root, uint32(blobOffset))
	writeTestValue(t, &root, uint32(len(blobHeap)))
	root.WriteString("#Blob")
	root.Write([]byte{0, 0, 0})
	usOffset := blobOffset + len(blobHeap)
	writeTestValue(t, &root, uint32(usOffset))
	writeTestValue(t, &root, uint32(len(userStringHeap)))
	root.WriteString("#US")
	root.Write([]byte{0})
	root.Write(tables.Bytes())
	root.Write(stringsHeap)
	root.Write(blobHeap)
	root.Write(userStringHeap)
	if root.Len() != usOffset+len(userStringHeap) {
		t.Fatalf("metadata fixture size = %d, want %d", root.Len(), usOffset+len(userStringHeap))
	}
	return root.Bytes()
}

func fatBodyWithSwitchAndEH() []byte {
	code := []byte{
		0x20, 0x2a, 0x00, 0x00, 0x00, // ldc.i4 42
		0x72, 0x01, 0x00, 0x00, 0x70, // ldstr 0x70000001
		0x45, 0x02, 0x00, 0x00, 0x00, // switch (2)
		0x00, 0x00, 0x00, 0x00, // delta 0 -> IL_0017
		0x01, 0x00, 0x00, 0x00, // delta 1 -> IL_0018
		0x00, // nop at IL_0017
		0x2a, // ret at IL_0018
	}
	if len(code) != 25 {
		panic("unexpected test code size")
	}
	body := make([]byte, 40)                        // 12-byte header + 25 code bytes + 3 alignment bytes
	binary.LittleEndian.PutUint16(body[0:], 0x300b) // fat, 3 dwords, more-sects
	binary.LittleEndian.PutUint16(body[2:], 8)
	binary.LittleEndian.PutUint32(body[4:], uint32(len(code)))
	copy(body[12:], code)
	// One fat exception-handler section: kind EHTable|Fat, 3-byte data size = 4 + 24.
	section := make([]byte, 4+24)
	section[0] = 0x41
	section[1] = 28
	section[2], section[3] = 0, 0
	binary.LittleEndian.PutUint32(section[4:], 0)   // catch
	binary.LittleEndian.PutUint32(section[8:], 0)   // try offset
	binary.LittleEndian.PutUint32(section[12:], 10) // try length
	binary.LittleEndian.PutUint32(section[16:], 10) // handler offset
	binary.LittleEndian.PutUint32(section[20:], 15) // handler length
	binary.LittleEndian.PutUint32(section[24:], 0)  // catch type (any)
	return append(body, section...)
}

func TestDecodeFatBodyWithSwitchUserStringAndEH(t *testing.T) {
	metadata, _, err := dotnetmeta.ParseMetadata(metadataWithUserString(t))
	if err != nil {
		t.Fatal(err)
	}
	method := metadata.MethodByToken(0x06000001)
	if method == nil {
		t.Fatalf("method not parsed: %+v", metadata.Methods)
	}
	full := fatBodyWithSwitchAndEH()
	bodySize := 12 + 25
	reader, err := core.NewByteReader("method", bytes.NewReader(full[:bodySize]), int64(bodySize))
	if err != nil {
		t.Fatal(err)
	}
	const methodAddress = 0x140001000
	req := core.ParseRequest{
		Target:  core.Target{Architecture: core.ArchMSIL, Bits: 64},
		Address: methodAddress,
		Reader:  reader,
		ReadMemory: func(address uint64, size int) ([]byte, bool) {
			if address < methodAddress || address-methodAddress+uint64(size) > uint64(len(full)) {
				return nil, false
			}
			offset := address - methodAddress
			return full[offset : offset+uint64(size)], true
		},
	}
	body, diagnostics, err := decodeBody(req, metadata, method)
	if err != nil {
		t.Fatal(err)
	}
	if len(diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v", diagnostics)
	}
	if body.HeaderSize != 12 || body.CodeSize != 25 || len(body.Instructions) != 5 {
		t.Fatalf("body = %+v", body)
	}
	if body.Instructions[1].Name != "ldstr" || body.Instructions[1].Operand != `"hi"` {
		t.Fatalf("ldstr = %+v", body.Instructions[1])
	}
	switchInstruction := body.Instructions[2]
	if switchInstruction.Name != "switch" || len(switchInstruction.Targets) != 2 ||
		body.Instructions[3].Name != "nop" || body.Instructions[4].Name != "ret" {
		t.Fatalf("switch = %+v", switchInstruction)
	}
	if len(body.ExceptionHandlers) != 1 || body.ExceptionHandlers[0].Kind != "catch" ||
		body.ExceptionHandlers[0].TryOffset != 0 || body.ExceptionHandlers[0].TryLength != 10 {
		t.Fatalf("EH = %+v", body.ExceptionHandlers)
	}
	ir, liftDiagnostics := liftMethod(req, metadata, method, body)
	if len(liftDiagnostics) != 0 {
		t.Fatalf("lift diagnostics = %+v", liftDiagnostics)
	}
	if len(ir.Functions) != 1 || len(ir.Functions[0].Blocks) < 2 {
		t.Fatalf("LowIR = %+v", ir)
	}
}

func TestCachedMetadataLookupSkipsPEHeaderAndFullRead(t *testing.T) {
	metaBytes := metadataWithUserString(t)
	meta, _, err := dotnetmeta.ParseMetadata(metaBytes)
	if err != nil {
		t.Fatal(err)
	}
	header := dotnetmeta.CLIHeader{
		HeaderSize: dotnetmeta.CLIHeaderSize, RuntimeMajor: 2, RuntimeMinor: 5,
		MetadataRVA: 0x2000, MetadataSize: uint32(len(metaBytes)),
	}
	key := dotnetmeta.MetadataKeyFromData(metaBytes)
	entry := &dotnetmeta.CachedMetadata{
		Image: meta, CLIHeader: header, ImageBase: 0x140000000,
	}
	dotnetmeta.StoreMetadata(key, uint64(len(metaBytes)), entry)
	samples := dotnetmeta.MetadataSamples(uint64(len(metaBytes)))
	var readAddresses []uint64
	readMem := func(address uint64, size int) ([]byte, bool) {
		readAddresses = append(readAddresses, address)
		if address < dotnetmeta.MetaBaseAddr {
			return nil, false
		}
		offset := address - dotnetmeta.MetaBaseAddr
		if offset+uint64(size) > uint64(len(metaBytes)) {
			return nil, false
		}
		data := make([]byte, size)
		copy(data, metaBytes[offset:offset+uint64(size)])
		return data, true
	}
	got, err := loadMetadata(readMem, header)
	if err != nil {
		t.Fatal(err)
	}
	if got != entry || got.ImageBase != 0x140000000 || got.CLIHeader != header {
		t.Fatalf("cached metadata = %+v", got)
	}
	if len(readAddresses) != samples.Count {
		t.Fatalf("cached lookup reads = %x, want %d metadata samples", readAddresses, samples.Count)
	}
	for _, address := range readAddresses {
		if address < dotnetmeta.MetaBaseAddr {
			t.Fatalf("cached lookup read outside metadata: 0x%x", address)
		}
	}
}

func TestILDecoderRejectsBranchIntoInstruction(t *testing.T) {
	decoder := decoderFor([]byte{0x2b, 0xff, 0x2a})
	decoder.decode()
	if len(decoder.diagnostics) == 0 || decoder.diagnostics[0].Code != "il-branch-target" {
		t.Fatalf("diagnostics = %+v", decoder.diagnostics)
	}
}

func TestMSILCrossBlockStackLiftsToStandardOpsAndSSA(t *testing.T) {
	meta := &dotnetmeta.Image{Types: []dotnetmeta.Type{{FullName: "Program"}}}
	method := &dotnetmeta.Method{Token: 0x06000001, Name: "BranchValue", DeclaringType: 0, ReturnType: "int32"}
	body := &MethodBody{
		HeaderSize: 1,
		CodeSize:   11,
		Instructions: []Instruction{
			{Offset: 0, Size: 1, Name: "ldarg.0"},
			{Offset: 1, Size: 1, Name: "ldc.i4.5"},
			{Offset: 2, Size: 2, Name: "brtrue.s", Targets: []uint32{8}},
			{Offset: 4, Size: 1, Name: "ldc.i4.1"},
			{Offset: 5, Size: 1, Name: "add"},
			{Offset: 6, Size: 2, Name: "br.s", Targets: []uint32{10}},
			{Offset: 8, Size: 1, Name: "ldc.i4.2"},
			{Offset: 9, Size: 1, Name: "add"},
			{Offset: 10, Size: 1, Name: "ret"},
		},
	}
	req := core.ParseRequest{Target: core.Target{Architecture: core.ArchMSIL, Bits: 64}, Address: 0x140001000}
	ir, diagnostics := liftMethod(req, meta, method, body)
	if len(diagnostics) > 0 {
		t.Fatalf("diagnostics = %+v", diagnostics)
	}
	var readsSlots, writesSlots, adds int
	for _, block := range ir.Functions[0].Blocks {
		for _, ins := range block.Instructions {
			switch ins.Kind {
			case core.OpReadRegister:
				if len(ins.Operands) > 0 && ins.Operands[0].Name == "il_s0" {
					readsSlots++
				}
			case core.OpWriteRegister:
				if len(ins.Operands) > 0 && ins.Operands[0].Name == "il_s0" {
					writesSlots++
				}
			case core.OpAdd:
				adds++
			case core.OpIntrinsic:
				t.Fatalf("unexpected intrinsic: %+v", ins)
			}
		}
	}
	if readsSlots != 3 || writesSlots != 3 || adds != 2 {
		t.Fatalf("slots reads=%d writes=%d adds=%d", readsSlots, writesSlots, adds)
	}
	ssaResult, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("lowir2ssa.Convert: %v", err)
	}
	if _, err := ssa2source.RenderText(context.Background(), ssaResult.Program); err != nil {
		t.Fatalf("ssa2source.RenderText: %v", err)
	}
}

func TestMSILBranchLoopCallLiftsToStandardOps(t *testing.T) {
	meta, _, err := dotnetmeta.ParseMetadata(metadataWithUserString(t))
	if err != nil {
		t.Fatal(err)
	}
	method := meta.MethodByToken(0x06000001)
	if method == nil {
		t.Fatal("method not parsed")
	}
	body := &MethodBody{
		HeaderSize: 1,
		CodeSize:   32,
		Instructions: []Instruction{
			{Offset: 0, Size: 1, Name: "ldc.i4.0"},
			{Offset: 1, Size: 1, Name: "stloc.0"},
			{Offset: 2, Size: 1, Name: "ldc.i4.1"},
			{Offset: 3, Size: 1, Name: "stloc.1"},
			{Offset: 4, Size: 1, Name: "ldloc.1"},
			{Offset: 5, Size: 5, Name: "ldc.i4", Operand: "5"},
			{Offset: 10, Size: 2, Name: "clt"},
			{Offset: 12, Size: 2, Name: "brfalse.s", Targets: []uint32{24}},
			{Offset: 14, Size: 1, Name: "ldloc.0"},
			{Offset: 15, Size: 1, Name: "ldloc.1"},
			{Offset: 16, Size: 1, Name: "add"},
			{Offset: 17, Size: 1, Name: "stloc.0"},
			{Offset: 18, Size: 1, Name: "ldloc.1"},
			{Offset: 19, Size: 1, Name: "ldc.i4.1"},
			{Offset: 20, Size: 1, Name: "add"},
			{Offset: 21, Size: 1, Name: "stloc.1"},
			{Offset: 22, Size: 2, Name: "br.s", Targets: []uint32{4}},
			{Offset: 24, Size: 1, Name: "ldloc.0"},
			{Offset: 25, Size: 1, Name: "pop"},
			{Offset: 26, Size: 5, Name: "call", Token: 0x06000001, Operand: "Program::Main"},
			{Offset: 31, Size: 1, Name: "ret"},
		},
	}
	req := core.ParseRequest{Target: core.Target{Architecture: core.ArchMSIL, Bits: 64}, Address: 0x140001000}
	ir, diagnostics := liftMethod(req, meta, method, body)
	for _, diagnostic := range diagnostics {
		if diagnostic.Code != "il-block-end" {
			t.Fatalf("unexpected diagnostic: %+v", diagnostic)
		}
	}
	counts := map[core.Opcode]int{}
	for _, block := range ir.Functions[0].Blocks {
		for _, ins := range block.Instructions {
			counts[ins.Kind]++
			if ins.Kind == core.OpIntrinsic {
				t.Fatalf("unexpected intrinsic: %+v", ins)
			}
		}
	}
	for _, opcode := range []core.Opcode{core.OpAdd, core.OpSLess, core.OpCall, core.OpConstant, core.OpReadRegister, core.OpWriteRegister} {
		if counts[opcode] == 0 {
			t.Fatalf("missing standard opcode %s in %+v", opcode, counts)
		}
	}
	ssaResult, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("lowir2ssa.Convert: %v", err)
	}
	if _, err := ssa2source.RenderText(context.Background(), ssaResult.Program); err != nil {
		t.Fatalf("ssa2source.RenderText: %v", err)
	}
}
