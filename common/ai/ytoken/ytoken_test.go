package ytoken

import (
	"math"
	"math/rand"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon/promptloader"
)

// ---------------------------------------------------------------------------
// 1. Correctness tests (golden vectors from CharLemAznable/qwen-tokenizer)
// ---------------------------------------------------------------------------

func TestEncodeOrdinary_Chinese(t *testing.T) {
	prompt := "如果现在要你走十万八千里路，需要多长的时间才能到达？ "
	ids := EncodeOrdinary(prompt)
	expect := []int{
		62244, 99601, 30534, 56568, 99314, 110860,
		99568, 107903, 45995, 3837, 85106, 42140,
		45861, 101975, 101901, 104658, 11319, 220,
	}
	if !reflect.DeepEqual(ids, expect) {
		t.Fatalf("EncodeOrdinary mismatch\ngot:    %v\nexpect: %v", ids, expect)
	}
	decoded := Decode(ids)
	if decoded != prompt {
		t.Fatalf("Decode mismatch\ngot:    %q\nexpect: %q", decoded, prompt)
	}
}

func TestEncode_ChatTemplate(t *testing.T) {
	prompt := "<|im_start|>system\nYour are a helpful assistant.<|im_end|>\n<|im_start|>user\nSanFrancisco is a<|im_end|>\n<|im_start|>assistant\n"
	ids := Encode(prompt)
	expect := []int{
		151644, 8948, 198, 7771, 525, 264, 10950,
		17847, 13, 151645, 198, 151644, 872, 198,
		23729, 80328, 9464, 374, 264, 151645, 198,
		151644, 77091, 198,
	}
	if !reflect.DeepEqual(ids, expect) {
		t.Fatalf("Encode mismatch\ngot:    %v\nexpect: %v", ids, expect)
	}
	decoded := Decode(ids)
	if decoded != prompt {
		t.Fatalf("Decode mismatch\ngot:    %q\nexpect: %q", decoded, prompt)
	}
}

func TestCalcTokenCount(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		count int
	}{
		{"chinese", "如果现在要你走十万八千里路，需要多长的时间才能到达？ ", 18},
		{"chat_template", "<|im_start|>system\nYour are a helpful assistant.<|im_end|>\n<|im_start|>user\nSanFrancisco is a<|im_end|>\n<|im_start|>assistant\n", 24},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CalcTokenCount(tc.text)
			if got != tc.count {
				t.Errorf("CalcTokenCount = %d, want %d", got, tc.count)
			}
		})
	}
}

func TestCalcOrdinaryTokenCount(t *testing.T) {
	text := "如果现在要你走十万八千里路，需要多长的时间才能到达？ "
	got := CalcOrdinaryTokenCount(text)
	if got != 18 {
		t.Errorf("CalcOrdinaryTokenCount = %d, want 18", got)
	}
}

func TestCalcTokenCountUpTo(t *testing.T) {
	text := "<|im_start|>user\n请分析 this code<|im_end|>"
	want := CalcTokenCount(text)

	if got, exceeded := CalcTokenCountUpTo(text, want); got != want || exceeded {
		t.Fatalf("limit at exact count: got=(%d, %v), want=(%d, false)", got, exceeded, want)
	}
	if got, exceeded := CalcTokenCountUpTo(text, want-1); got <= want-1 || !exceeded {
		t.Fatalf("limit below count: got=(%d, %v), want count > %d", got, exceeded, want-1)
	}
	if TokenCountExceeds(text, want) {
		t.Fatalf("TokenCountExceeds returned true at exact count %d", want)
	}
	if !TokenCountExceeds(text, want-1) {
		t.Fatalf("TokenCountExceeds returned false below exact count %d", want)
	}
	if TokenCountExceeds("short", len("short")) {
		t.Fatal("byte-length upper bound rejected a text that cannot exceed the limit")
	}
	for _, candidate := range []string{"valid 世界", string([]byte{0xff, 'a', 0xfe})} {
		exact := CalcTokenCount(candidate)
		for limit := 0; limit <= exact+1; limit++ {
			if got, want := TokenCountExceeds(candidate, limit), exact > limit; got != want {
				t.Fatalf("TokenCountExceeds(%q, %d) = %v, want %v", candidate, limit, got, want)
			}
		}
	}
}

func TestOptimizedBPEMatchesReference(t *testing.T) {
	ensureInit()
	pieces := []string{
		"a",
		"hello world",
		strings.Repeat("a", 256),
		strings.Repeat("天地玄黄", 40),
		strings.Repeat(" := function_name(value_123) ", 12),
	}
	rng := rand.New(rand.NewSource(0x59544f4b454e))
	for i := 0; i < 300; i++ {
		raw := make([]byte, 1+rng.Intn(180))
		if _, err := rng.Read(raw); err != nil {
			t.Fatal(err)
		}
		pieces = append(pieces, string(raw))
	}

	for i, piece := range pieces {
		sink := tokenSink{collect: true}
		if !bpeEncodePiece(piece, &sink) {
			t.Fatalf("piece %d unexpectedly stopped", i)
		}
		want := referenceBPEEncode(piece)
		if !reflect.DeepEqual(sink.tokens, want) {
			t.Fatalf("piece %d mismatch\ngot:  %v\nwant: %v", i, sink.tokens, want)
		}
	}
}

func TestPureGoPreTokenizerMatchesPCRE(t *testing.T) {
	ensureInit()
	texts := []string{
		"hello world",
		"Hello's I'M we'd they'll I'VE",
		"你好，世界！１２٣四五",
		"a  b   c    ",
		"a\n b\r\n  c\n\n",
		" \n \n  next",
		"!@#$%^&*() -- symbols\r\n",
		"emoji 👨‍👩‍👧‍👦 flags 🇨🇳 combining e\u0301",
		string([]byte{'a', 0xff, 'b', 0xfe, '\n'}),
	}
	alphabet := []rune("abcXYZ' 0129\t\n\r,.-_:/中文界１２٣🙂\u00a0\u0085\u2028\u2029\u0301")
	rng := rand.New(rand.NewSource(0x505245544f4b454e))
	for i := 0; i < 500; i++ {
		var b strings.Builder
		for j, n := 0, rng.Intn(180); j < n; j++ {
			b.WriteRune(alphabet[rng.Intn(len(alphabet))])
		}
		texts = append(texts, b.String())
	}
	for i := 0; i < 200; i++ {
		var b strings.Builder
		for j := 0; j < 60; j++ {
			r := rune(rng.Intn(utf8.MaxRune + 1))
			if r >= 0xd800 && r <= 0xdfff {
				j--
				continue
			}
			b.WriteRune(r)
		}
		texts = append(texts, b.String())
	}

	unsafeUnicode := 0
	for i, text := range texts {
		if !canUsePureGoPreTokenizer(text) {
			unsafeUnicode++
			continue
		}
		got := pureGoPatternPieces(text)
		want := pcrePatternPieces(text)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("text %d pre-tokenization mismatch for %q\ngot:  %#v\nwant: %#v", i, text, got, want)
		}
	}
	if unsafeUnicode == 0 {
		t.Fatal("full-Unicode corpus did not exercise the PCRE compatibility fallback")
	}
}

func pureGoPatternPieces(text string) []string {
	if !utf8.ValidString(text) {
		text = string([]rune(text))
	}
	var pieces []string
	for start := 0; start < len(text); {
		end := nextPieceEnd(text, start)
		if end <= start {
			_, size := utf8.DecodeRuneInString(text[start:])
			end = start + size
		}
		pieces = append(pieces, text[start:end])
		start = end
	}
	return pieces
}

func pcrePatternPieces(text string) []string {
	ensurePCRE()
	var pieces []string
	match, err := compiledPattern.FindStringMatch(text)
	for err == nil && match != nil {
		pieces = append(pieces, match.String())
		match, err = compiledPattern.FindNextMatch(match)
	}
	return pieces
}

type referenceBPENode struct {
	data string
	rank int
}

// referenceBPEEncode intentionally retains the former allocation-heavy merge
// algorithm so the optimized implementation can be checked against its exact
// token semantics on a bounded deterministic corpus.
func referenceBPEEncode(piece string) []int {
	nodes := make([]referenceBPENode, len(piece))
	for i := 0; i < len(piece); i++ {
		rank, ok := mergeableRanks[piece[i:i+1]]
		if !ok {
			rank = math.MaxInt
		}
		nodes[i] = referenceBPENode{data: piece[i : i+1], rank: rank}
	}
	for len(nodes) >= 2 {
		bestRank := math.MaxInt
		bestPair := ""
		for i := 0; i < len(nodes)-1; i++ {
			pair := nodes[i].data + nodes[i+1].data
			if rank, ok := mergeableRanks[pair]; ok && rank < bestRank {
				bestRank, bestPair = rank, pair
			}
		}
		if bestRank == math.MaxInt {
			break
		}

		out := make([]referenceBPENode, 0, len(nodes))
		for i := 0; i < len(nodes); {
			if i+1 < len(nodes) && nodes[i].data+nodes[i+1].data == bestPair {
				out = append(out, referenceBPENode{data: bestPair, rank: bestRank})
				i += 2
				continue
			}
			out = append(out, nodes[i])
			i++
		}
		nodes = out
	}

	result := make([]int, len(nodes))
	for i := range nodes {
		result[i] = nodes[i].rank
	}
	return result
}

func TestSpecialScannerMatchesLegacySplitting(t *testing.T) {
	tests := []string{
		"plain text",
		"<|im_start|>user<|im_end|>",
		"a<|bad<|im_start|>b",
		"<|extra_1|><|extra_10|><|extra_204|>",
		"x<|extra_020|>y<|im_end|>z",
		"missing <|im_start| and trailing <|bad|>",
	}
	for _, text := range tests {
		got := Encode(text)
		want := referenceEncodeWithLegacySpecialSplit(text)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("special split mismatch for %q\ngot:  %v\nwant: %v", text, got, want)
		}
	}
}

func referenceEncodeWithLegacySpecialSplit(text string) []int {
	keys := []string{endOfText, imStart, imEnd}
	for i := 0; i < 205; i++ {
		keys = append(keys, "<|extra_"+strconv.Itoa(i)+"|>")
	}
	chunks := []string{text}
	for _, sep := range keys {
		var next []string
		for _, chunk := range chunks {
			from := 0
			for {
				rel := strings.Index(chunk[from:], sep)
				if rel < 0 {
					break
				}
				pos := from + rel
				if pos > from {
					next = append(next, chunk[from:pos])
				}
				next = append(next, sep)
				from = pos + len(sep)
			}
			if from < len(chunk) {
				next = append(next, chunk[from:])
			}
		}
		chunks = next
	}

	sink := tokenSink{collect: true}
	for _, chunk := range chunks {
		if id, ok := specialTokens[chunk]; ok {
			sink.addToken(id)
		} else {
			encodeOrdinary(chunk, &sink)
		}
	}
	return sink.tokens
}

func TestEncode_EmptyString(t *testing.T) {
	ids := Encode("")
	if len(ids) != 0 {
		t.Errorf("Encode(\"\") = %v, want empty", ids)
	}
	if c := CalcTokenCount(""); c != 0 {
		t.Errorf("CalcTokenCount(\"\") = %d, want 0", c)
	}
}

func TestDecode_SpecialTokens(t *testing.T) {
	ids := []int{151644, 151645, 151643}
	decoded := Decode(ids)
	expect := "<|im_start|><|im_end|><|endoftext|>"
	if decoded != expect {
		t.Errorf("Decode special tokens\ngot:    %q\nexpect: %q", decoded, expect)
	}
}

// ---------------------------------------------------------------------------
// 2. Roundtrip stability tests
// ---------------------------------------------------------------------------

func TestRoundtrip_PureEnglish(t *testing.T) {
	assertRoundtrip(t, "Hello, how are you?")
}

func TestRoundtrip_MixedContent(t *testing.T) {
	assertRoundtrip(t, "请帮我写一个 Python 函数，实现 quicksort 算法")
}

func TestRoundtrip_CodeSnippet(t *testing.T) {
	assertRoundtrip(t, "func main() {\n\tfmt.Println(\"Hello\")\n}")
}

func TestRoundtrip_SpecialChars(t *testing.T) {
	assertRoundtrip(t, "tab\there\nnewline\r\nCRLF end")
}

func TestRoundtrip_Numbers(t *testing.T) {
	assertRoundtrip(t, "Pi is 3.14159265358979323846, e is 2.71828182845904523536")
}

func TestRoundtrip_Punctuation(t *testing.T) {
	assertRoundtrip(t, `!@#$%^&*()_+-=[]{}|;':",.<>?/~`+"`")
}

func TestRoundtrip_Unicode(t *testing.T) {
	assertRoundtrip(t, "日本語テスト 한국어 العربية")
}

func TestRoundtrip_LongRepeat(t *testing.T) {
	assertRoundtrip(t, strings.Repeat("AAAA ", 200))
}

func assertRoundtrip(t *testing.T, text string) {
	t.Helper()
	ids := Encode(text)
	if len(ids) == 0 && len(text) > 0 {
		t.Fatalf("Encode returned empty for non-empty text")
	}
	decoded := Decode(ids)
	if decoded != text {
		t.Fatalf("roundtrip mismatch\ngot:    %q\nexpect: %q", decoded, text)
	}
}

// ---------------------------------------------------------------------------
// 3. Idempotency / stability tests
// ---------------------------------------------------------------------------

func TestStability_RepeatedEncoding(t *testing.T) {
	texts := []string{
		"Hello, how are you?",
		"如果现在要你走十万八千里路",
		"def foo():\n    return 42\n",
		"<|im_start|>user\ntest<|im_end|>",
	}
	for _, text := range texts {
		first := Encode(text)
		for i := 0; i < 50; i++ {
			again := Encode(text)
			if !reflect.DeepEqual(first, again) {
				t.Fatalf("non-deterministic: iteration %d differs for %q", i, text)
			}
		}
	}
}

func TestRatioBounds_English(t *testing.T) {
	text := "The quick brown fox jumps over the lazy dog. This is a longer sentence to establish a reliable ratio measurement for English language tokenization performance."
	tokens := CalcTokenCount(text)
	ratio := float64(len(text)) / float64(tokens)
	// English typically: 3.0 - 5.5 bytes/token
	if ratio < 2.5 || ratio > 6.0 {
		t.Errorf("English B/T ratio %.2f outside expected range [2.5, 6.0]", ratio)
	}
}

func TestRatioBounds_Chinese(t *testing.T) {
	text := "人工智能是计算机科学的一个分支，它企图了解智能的实质，并生产出一种新的能以人类智能相似的方式做出反应的智能机器。该领域的研究包括机器人、语言识别、图像识别、自然语言处理和专家系统等。"
	tokens := CalcTokenCount(text)
	runeLen := utf8.RuneCountInString(text)
	runesPerToken := float64(runeLen) / float64(tokens)
	// Chinese typically: 1.0 - 2.5 runes/token
	if runesPerToken < 0.8 || runesPerToken > 3.0 {
		t.Errorf("Chinese R/T ratio %.2f outside expected range [0.8, 3.0]", runesPerToken)
	}
}

func TestRatioBounds_Code(t *testing.T) {
	text := `func BinarySearch(arr []int, target int) int {
	lo, hi := 0, len(arr)-1
	for lo <= hi {
		mid := lo + (hi-lo)/2
		if arr[mid] == target {
			return mid
		} else if arr[mid] < target {
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	return -1
}`
	tokens := CalcTokenCount(text)
	ratio := float64(len(text)) / float64(tokens)
	// Code typically: 2.0 - 5.0 bytes/token
	if ratio < 1.5 || ratio > 6.0 {
		t.Errorf("Code B/T ratio %.2f outside expected range [1.5, 6.0]", ratio)
	}
}

const basePromptPath = "ai/aid/aireact/prompts/base/base.txt"

func loadPrompt(tb testing.TB, name string) string {
	tb.Helper()
	text, err := promptloader.Load(name)
	if err != nil {
		tb.Fatal(err)
	}
	if text == "" {
		tb.Fatalf("empty prompt %q", name)
	}
	return text
}

func TestRealPromptRoundtrip(t *testing.T) {
	for _, path := range []string{
		basePromptPath,
		"ai/aid/aireact/prompts/verification/instruction.txt",
		"ai/aid/aireact/prompts/forge-params/dynamic.txt",
		"ai/aid/aireact/prompts/tool/interval-review_instruction.txt",
		"ai/aid/aireact/reactloops/loop_code_security_audit/phase2/prompts/scan_instruction.txt",
	} {
		t.Run(path, func(t *testing.T) {
			assertRoundtrip(t, loadPrompt(t, path))
		})
	}
}

// ---------------------------------------------------------------------------
// 7. Chat message token estimation
// ---------------------------------------------------------------------------

func TestChatMessageOverhead(t *testing.T) {
	type msg struct {
		role, content string
	}
	messages := []msg{
		{"system", "You are a helpful assistant."},
		{"user", "What is quantum computing?"},
		{"assistant", "Quantum computing uses quantum-mechanical phenomena such as superposition and entanglement to perform computation."},
	}

	totalContent := 0
	for _, m := range messages {
		totalContent += CalcTokenCount(m.role) + CalcTokenCount(m.content)
	}

	// Qwen chat format overhead per message:
	// <|im_start|>{role}\n{content}<|im_end|>\n  ~= 4 tokens
	perMsgOverhead := 4
	estimated := totalContent + len(messages)*perMsgOverhead + 2 // +2 for assistant priming

	var fullChat strings.Builder
	for _, m := range messages {
		fullChat.WriteString("<|im_start|>")
		fullChat.WriteString(m.role)
		fullChat.WriteString("\n")
		fullChat.WriteString(m.content)
		fullChat.WriteString("<|im_end|>\n")
	}
	fullChat.WriteString("<|im_start|>assistant\n")
	actual := CalcTokenCount(fullChat.String())

	diff := actual - estimated
	diffPct := float64(diff) / float64(actual) * 100
	t.Logf("Chat estimation: actual=%d, estimated=%d, diff=%d (%.1f%%)", actual, estimated, diff, diffPct)

	// Allow 15% tolerance
	if diffPct > 15 || diffPct < -15 {
		t.Errorf("Chat overhead estimation off by %.1f%%, exceeds 15%% tolerance", diffPct)
	}
}

// ---------------------------------------------------------------------------
// 8. Performance / throughput benchmark
// ---------------------------------------------------------------------------

func BenchmarkCalcTokenCount_ShortEnglish(b *testing.B) {
	text := "Hello, how are you doing today?"
	ensureInit()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		CalcTokenCount(text)
	}
}

func BenchmarkCalcTokenCount_ShortChinese(b *testing.B) {
	text := "如果现在要你走十万八千里路，需要多长的时间才能到达？"
	ensureInit()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		CalcTokenCount(text)
	}
}

func BenchmarkCalcTokenCount_MediumMixed(b *testing.B) {
	text := strings.Repeat("请帮我写一个 Python function，实现 quicksort。", 10)
	ensureInit()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		CalcTokenCount(text)
	}
}

func BenchmarkCalcTokenCount_LargeCode(b *testing.B) {
	text := strings.Repeat(`func handler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "method not allowed", 405)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	fmt.Fprintf(w, "received %d bytes", len(body))
}
`, 20)
	ensureInit()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		CalcTokenCount(text)
	}
}

func BenchmarkCalcTokenCount_RealBasePrompt(b *testing.B) {
	text := loadPrompt(b, basePromptPath)
	ensureInit()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		CalcTokenCount(text)
	}
}
