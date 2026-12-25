package memedit

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	regexp2 "github.com/VillanCh/go-pcre2-lite/regexp2"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
)

var (
	ErrorStop = errors.New("stop")
)

// lineMappings 是一份不可变的行号映射快照（startOffsets 与 lens 成对发布）。
// 同一 MemEditor 可能被多个扫描 goroutine 共享（ssadb.irSourceCache 按 hash
// 复用 editor），若直接写两个字段，并发懒构建时读者可能看到两个字段分别来自
// 不同 goroutine 的构建结果，导致 GetEndOffsetByLine 越界 panic。因此构建时
// 先生成本地快照，再通过 atomic.Pointer 一次性发布。
type lineMappings struct {
	startOffsets []int
	lens         []int
	// byteStarts is the byte offset of each line. Nil when it matches
	// startOffsets, which is true for ASCII and invalid UTF-8.
	byteStarts []int
}

type MemEditor struct {
	sourceCodeCtxStack []string

	// hash
	sourceCodeMd5    string
	sourceCodeSha1   string
	sourceCodeSha256 string
	irSourceHash     atomic.Pointer[string]

	// fileUrl and source
	fileUrl string

	programName string
	folderPath  string
	fileName    string

	safeSourceCode *SafeString

	// editor
	lineMappings atomic.Pointer[lineMappings]
	cursor       int // 模拟光标位置（指针功能）

	// runeOffsetMap is the memoized rune→byte-offset map for the current
	// safeSourceCode. FileFilter (sf_prog.go) used to rebuild this per call
	// (NewRuneOffsetMap over the full source each time = ~71GB/20% of alloc on
	// javacms-core). Built lazily by GetRuneOffsetMap; nil'd by
	// invalidateSourceCodeState so a pushed/edited source rebuilds it.
	runeOffsetMap atomic.Pointer[RuneOffsetMap]

	// urlCache and filePathCache memoize the joined paths. getInstructionFilePath
	// asks for the file path once per instruction while rules run; rebuilding it
	// with path.Join and a parts slice cost 5.3 GB of the core scan allocations.
	// Each entry records the inputs it was built from, so changes made by a
	// setter miss the cache instead of returning a stale path.
	urlCache      atomic.Pointer[editorPathCache]
	filePathCache atomic.Pointer[editorPathCache]
}

// editorPathCache is one memoized path and the inputs that produced it.
type editorPathCache struct {
	program string
	folder  string
	name    string
	path    string
}

// NewMemEditorByBytes reuses the provided byte slice without copying it.
// Callers must treat bs as immutable after this call.
func NewMemEditorByBytes(bs []byte) *MemEditor {
	editor := &MemEditor{
		safeSourceCode: NewSafeString(bs),
	}
	return editor
}

// NewMemEditor 基于源代码字符串创建内存编辑器（导出名为 memeditor.New）
// 提供按行/按偏移读取、查找、范围定位等文本操作能力，常用于源码分析与代码切片
//
// 参数:
//   - sourceCode: 待编辑/分析的源代码文本
//
// 返回值:
//   - 内存编辑器对象，可调用 GetLineCount / GetLine / GetSourceCode 等方法
//
// Example:
// ```
// editor = memeditor.New("line1\nline2\nline3")
// println(editor.GetLineCount())   // OUT: 3
// assert editor.GetLineCount() == 3, "editor should report 3 lines"
// line2 = editor.GetLine(2)~
// assert line2 == "line2", "GetLine(2) should return the second line"
// ```
func NewMemEditor(sourceCode string) *MemEditor {
	editor := &MemEditor{
		safeSourceCode: NewSafeString(sourceCode),
	}
	return editor
}

func NewMemEditorWithFileUrl(sourceCode string, fileUrl string) *MemEditor {
	editor := NewMemEditor(sourceCode)
	editor.SetUrl(fileUrl)
	return editor
}

// NewMemEditorFromSafeString builds an editor over an existing immutable body.
// The SafeString is not copied, so each rule can keep its own editor and line
// map while every editor of one file reads the same bytes.
func NewMemEditorFromSafeString(source *SafeString, fileUrl string) *MemEditor {
	if source == nil {
		source = NewSafeString("")
	}
	editor := &MemEditor{safeSourceCode: source}
	if fileUrl != "" {
		editor.SetUrl(fileUrl)
	}
	return editor
}

// SourceBody returns the immutable text this editor reads.
func (ve *MemEditor) SourceBody() *SafeString {
	if ve == nil {
		return nil
	}
	return ve.safeSourceCode
}

// SameSource reports whether both editors reference one immutable body.
func (ve *MemEditor) SameSource(other *MemEditor) bool {
	if ve == nil || other == nil || ve.safeSourceCode == nil {
		return false
	}
	return ve.safeSourceCode == other.safeSourceCode
}

func (ve *MemEditor) ensureLineMappings() {
	ve.getLineMappings()
}

// getLineMappings 返回当前行映射快照，必要时先懒构建。调用方应只使用本次
// 返回的快照，不要跨调用混用多个快照。
func (ve *MemEditor) getLineMappings() *lineMappings {
	if ve == nil {
		return nil
	}
	if lm := ve.lineMappings.Load(); lm != nil {
		return lm
	}
	ve.recalculateLineMappings()
	return ve.lineMappings.Load()
}

func (ve *MemEditor) invalidateLineMappings() {
	if ve == nil {
		return
	}
	ve.lineMappings.Store(nil)
}

func (ve *MemEditor) invalidateSourceCodeState() {
	if ve == nil {
		return
	}
	ve.ResetSourceCodeHash()
	ve.invalidateLineMappings()
	ve.runeOffsetMap.Store(nil)
}

// GetRuneOffsetMap returns the memoized rune→byte-offset map for the current
// source, building it lazily on first call. Use this instead of
// NewRuneOffsetMap(me.GetSourceCode()) in hot paths (e.g. FileFilter) so a
// file scanned N times pays the O(sourceLen) build once, not N times. The map
// is invalidated (nil'd) by invalidateSourceCodeState (which fires on actual
// source edits); PushSourceCodeContext only changes the hash salt, not the
// source bytes, so rune offsets stay valid across a push.
func (ve *MemEditor) GetRuneOffsetMap() *RuneOffsetMap {
	if ve == nil {
		return nil
	}
	if m := ve.runeOffsetMap.Load(); m != nil {
		return m
	}
	// GetSourceCodeUnsafe aliases safeSourceCode.bytes (zero-copy); the map
	// only reads it during build and stores offsets + length, not the string,
	// so we don't retain the alias beyond this call.
	m := NewRuneOffsetMap(ve.GetSourceCodeUnsafe())
	ve.runeOffsetMap.Store(m)
	return m
}

// ByteOffsetToRuneIndex converts a byte offset into the rune offset used by
// positions. ASCII and invalid UTF-8 are identity, so they do not allocate a
// per-rune table. Valid multibyte text uses the line index and scans only the
// target line.
func (ve *MemEditor) ByteOffsetToRuneIndex(byteOff int) (int, bool) {
	if ve == nil || ve.safeSourceCode == nil || byteOff < 0 {
		return 0, false
	}
	raw := ve.safeSourceCode.Bytes()
	n := len(raw)
	if byteOff > n {
		return 0, false
	}
	if ve.safeSourceCode.isASCII() || !ve.safeSourceCode.utf8Valid {
		return byteOff, true
	}
	lm := ve.getLineMappings()
	if lm == nil || len(lm.byteStarts) == 0 || len(lm.byteStarts) != len(lm.startOffsets) {
		return 0, false
	}
	if byteOff == n {
		last := len(lm.startOffsets) - 1
		return lm.startOffsets[last] + lm.lens[last], true
	}
	line := sort.Search(len(lm.byteStarts), func(i int) bool {
		return lm.byteStarts[i] > byteOff
	}) - 1
	if line < 0 {
		return 0, false
	}
	chunk := raw[lm.byteStarts[line]:byteOff]
	return lm.startOffsets[line] + utf8.RuneCount(chunk), true
}

func (ve *MemEditor) CodeLength() int {
	return ve.safeSourceCode.Len()
}

func (ve *MemEditor) GetLineCount() int {
	lm := ve.getLineMappings()
	if lm == nil {
		return 0
	}
	return len(lm.lens)
}

func (ve *MemEditor) SetUrl(url string) {
	ve.ResetSourceCodeHash()
	ve.fileUrl = url
	// Drop overrides so the path getters use the new URL.
	ve.folderPath = ""
	ve.fileName = ""
	ve.urlCache.Store(nil)
	ve.filePathCache.Store(nil)
}

// GetUrl 返回文件的完整URL路径，格式为 /programName/folderPath/fileName
func (ve *MemEditor) GetUrl() string {
	program := ve.GetProgramName()
	folder := ve.GetFolderPath()
	name := ve.GetFilename()
	if cached := ve.urlCache.Load(); cached != nil && cached.program == program && cached.folder == folder && cached.name == name {
		return cached.path
	}
	joined := path.Join("/", program, folder, name)
	ve.urlCache.Store(&editorPathCache{program: program, folder: folder, name: name, path: joined})
	return joined
}

// GetFilePath 返回文件的路径，格式为 /folderPath/fileName
func (v *MemEditor) GetFilePath() string {
	folder := v.GetFolderPath()
	name := v.GetFilename()
	if cached := v.filePathCache.Load(); cached != nil && cached.folder == folder && cached.name == name {
		return cached.path
	}
	joined := path.Join("/", folder, name)
	v.filePathCache.Store(&editorPathCache{folder: folder, name: name, path: joined})
	return joined
}

func (ve *MemEditor) SetProgramName(programName string) {
	ve.ResetSourceCodeHash()
	ve.programName = programName
	// 重新规范化 folderPath，因为 programName 改变可能会影响规范化结果
	if ve.folderPath != "" {
		ve.folderPath = ve.normalizeFolderPath(ve.folderPath)
	}
}

// GetProgramName 返回程序名称
func (ve *MemEditor) GetProgramName() string {
	return ve.programName
}

// GetGlobalFolderPath 返回文件的完整路径，格式为 programName/folderPath/
// 这个方法主要用于数据库查询和存储，确保路径包含 programName 且以斜杠结尾
func (ve *MemEditor) GetGlobalFolderPath() string {
	folderPath := ve.GetFolderPath()
	programName := ve.GetProgramName()

	if programName == "" {
		if folderPath == "" {
			return ""
		}
		// 确保以 / 结尾
		if !strings.HasSuffix(folderPath, "/") {
			return folderPath + "/"
		}
		return folderPath
	}

	// programName 不为空
	ret := path.Join(programName, folderPath)
	// 确保以 / 结尾
	if !strings.HasSuffix(ret, "/") {
		ret = ret + "/"
	}
	return ret
}

// JoinGlobalPath 将路径与全局目录连接
// 用于解析导入路径等需要全局唯一路径的场景
func (ve *MemEditor) JoinGlobalPath(subPath string) string {
	// 如果 subPath 已经是绝对路径或包含 programName（假设），可能需要特殊处理
	// 但通常这里的 subPath 是相对路径或纯文件名

	// 获取全局目录路径（带 programName）
	// 注意：这里不需要结尾的 /，因为 path.Join 会处理
	globalDir := ve.GetGlobalFolderPath()

	// 如果 globalDir 为空，直接返回 subPath
	if globalDir == "" {
		return subPath
	}

	return path.Join(globalDir, subPath)
}

// JoinProgramPath 将路径与 programName 连接
// 用于将相对根目录的路径转换为全局唯一的路径（带 programName 前缀）
func (ve *MemEditor) JoinProgramPath(subPath string) string {
	programName := ve.GetProgramName()
	if programName == "" {
		return subPath
	}
	return path.Join(programName, subPath)
}

// normalizeFolderPath 规范化 folderPath：移除前导斜杠，移除尾部斜杠，移除 programName 前缀
func (ve *MemEditor) normalizeFolderPath(folderPath string) string {
	// 移除前导斜杠
	folderPath = strings.TrimPrefix(folderPath, "/")

	// 移除尾部斜杠
	folderPath = strings.TrimSuffix(folderPath, "/")

	// 如果 folderPath 以 "{programName}/" 开头，移除这个前缀
	if ve.programName != "" {
		prefix := ve.programName + "/"
		if strings.HasPrefix(folderPath, prefix) {
			folderPath = strings.TrimPrefix(folderPath, prefix)
		} else if folderPath == ve.programName {
			// 如果 folderPath 恰好等于 programName，说明是空路径
			folderPath = ""
		}
	}

	return folderPath
}

func (ve *MemEditor) SetFolderPath(folderPath string) {
	ve.ResetSourceCodeHash()
	ve.folderPath = ve.normalizeFolderPath(folderPath)
}

// GetFolderPath 返回纯净的文件夹路径（不包含 programName）
func (ve *MemEditor) GetFolderPath() string {
	if ve.folderPath == "" && ve.fileUrl != "" {
		dir, _ := path.Split(ve.fileUrl)
		return ve.normalizeFolderPath(dir)
	}
	return ve.folderPath
}

func (ve *MemEditor) SetFileName(fileName string) {
	ve.ResetSourceCodeHash()
	ve.fileName = fileName
}

// GetFilename 返回文件名
func (ve *MemEditor) GetFilename() string {
	if ve.fileName == "" && ve.fileUrl != "" {
		_, name := path.Split(ve.fileUrl)
		return name
	}
	return ve.fileName
}

// GetIrSourceHash 使用程序名称、路径和源代码计算哈希值
// 格式: programName + "/" + folderPath + "/" + fileName + "|" + sourceCode
// 注意: folderPath 已经是规范化的，不包含 programName 前缀，无前导/尾部斜杠
func (ve *MemEditor) GetIrSourceHash() string {
	if ve == nil {
		return ""
	}
	if hash := ve.irSourceHash.Load(); hash != nil {
		return *hash
	}
	programName := ve.GetProgramName()
	folderPath := ve.GetFolderPath()
	fileName := ve.GetFilename()

	var sourceBytes []byte
	if ve.safeSourceCode != nil {
		sourceBytes = ve.safeSourceCode.Bytes()
	}
	// 如果源代码为空，也返回空字符串
	if programName == "" && folderPath == "" && fileName == "" && len(sourceBytes) == 0 {
		return ""
	}

	// Compute md5(programName + "/" + folderPath + "/" + fileName + "|" + sourceCode)
	// without allocating the full concatenated string.
	h := md5.New()
	_, _ = h.Write(utils.UnsafeStringToBytes(programName))
	_, _ = h.Write([]byte{'/'})
	if folderPath != "" {
		_, _ = h.Write(utils.UnsafeStringToBytes(folderPath))
		_, _ = h.Write([]byte{'/'})
	}
	_, _ = h.Write(utils.UnsafeStringToBytes(fileName))
	_, _ = h.Write([]byte{'|'})
	if len(sourceBytes) > 0 {
		_, _ = h.Write(sourceBytes)
	}
	hash := hex.EncodeToString(h.Sum(nil))
	ve.irSourceHash.CompareAndSwap(nil, &hash)
	return hash
}

func (ve *MemEditor) GetLength() int {
	return ve.safeSourceCode.Len()
}

func (ve *MemEditor) PushSourceCodeContext(i any) {
	ve.ResetSourceCodeHash()

	ve.sourceCodeCtxStack = append(ve.sourceCodeCtxStack, codec.AnyToString(i))
}

func (ve *MemEditor) GetOffsetByPositionRaw(line, col int) int {
	offset, _ := ve.GetOffsetByPositionWithError(line, col)
	return offset
}

func (ve *MemEditor) GetOffsetByPositionWithError(line, col int) (int, error) {
	lm := ve.getLineMappings()
	if line < 1 || col < 1 {
		return 0, errors.New("line number and column number must be positive")
	}

	// 调整line为内部索引使用，从0开始
	adjustedLine := line - 1
	adjustedCol := col - 1

	// 检查行号是否超出范围
	if lm == nil || adjustedLine >= len(lm.startOffsets) || adjustedLine >= len(lm.lens) {
		return ve.safeSourceCode.Len(), errors.New("line number out of range")
	}

	// 检查列号是否超出当前行的长度
	if adjustedCol > lm.lens[adjustedLine] {
		adjustedCol = lm.lens[adjustedLine] // Clamp the column to the maximum length of the line
	}

	lineStartOffset := lm.startOffsets[adjustedLine]
	if adjustedLine < len(lm.lens)-1 {
		return lineStartOffset + adjustedCol, nil
	} else {
		// For the last line, we need to ensure we do not exceed the length of the source code
		if lineStartOffset+adjustedCol >= ve.safeSourceCode.Len() {
			return ve.safeSourceCode.Len(), nil
		} else {
			return lineStartOffset + adjustedCol, nil
		}
	}
}

func (ve *MemEditor) GetStartOffsetByLine(x int) (int, error) {
	lm := ve.getLineMappings()
	if x < 1 {
		return 0, errors.New("line number should be positive")
	}

	x = x - 1
	if lm == nil || x >= len(lm.startOffsets) {
		return 0, errors.New("line number out of range")
	}

	return lm.startOffsets[x], nil
}

func (ve *MemEditor) GetEndOffsetByLine(x int) (int, error) {
	lm := ve.getLineMappings()
	if x < 1 {
		return 0, errors.New("line number should be positive")
	}

	x = x - 1
	if lm == nil || x >= len(lm.startOffsets) || x >= len(lm.lens) {
		return 0, errors.New("line number out of range")
	}

	return lm.startOffsets[x] + lm.lens[x], nil
}

// 获取指定行的内容
func (ve *MemEditor) GetLine(x int) (string, error) {
	start, err := ve.GetStartOffsetByLine(x)
	if err != nil {
		return "", err
	}
	end, err := ve.GetEndOffsetByLine(x)
	if err != nil {
		return "", err
	}
	// return ve.sourceCode[start:end], nil
	return ve.safeSourceCode.Slice2(start, end), nil
}

// Select 返回指定范围的文本
func (ve *MemEditor) Select(start, end int) (string, error) {
	if start < 0 || end > ve.safeSourceCode.Len() || start > end {
		return "", errors.New("invalid range for select")
	}
	return ve.safeSourceCode.Slice2(start, end), nil
}

// 比较指定范围的文本是否与给定字符串相同
func (ve *MemEditor) CompareRangeWithString(start, end int, compareTo string) (bool, error) {
	selectedText, err := ve.Select(start, end)
	if err != nil {
		return false, err
	}
	return selectedText == compareTo, nil
}

// MoveCursor 移动模拟光标位置
func (ve *MemEditor) MoveCursor(position int) error {
	if position < 0 || position > ve.safeSourceCode.Len() {
		return errors.New("position out of bounds")
	}
	ve.cursor = position
	return nil
}

// GetCurrentLine 返回当前光标所在行的内容
func (ve *MemEditor) GetCurrentLine() (string, error) {
	lm := ve.getLineMappings()
	if lm == nil {
		return "", errors.New("current position is out of the source code range")
	}
	for lineNumber, startOffset := range lm.startOffsets {
		if lineNumber < len(lm.lens) && ve.cursor >= startOffset && ve.cursor <= (startOffset+lm.lens[lineNumber]) {
			return ve.GetLine(lineNumber + 1)
		}
	}
	return "", errors.New("current position is out of the source code range")
}

func (ve *MemEditor) GetPositionByOffset(offset int) *Position {
	result, _ := ve.GetPositionByOffsetWithError(offset)
	return result
}

func (ve *MemEditor) GetPositionByLine(line, column int) *Position {
	return NewPosition(line, column)
}

func (ve *MemEditor) GetPositionByOffsetWithError(offset int) (*Position, error) {
	pos, err := ve.positionByOffset(offset)
	return &pos, err
}

func (ve *MemEditor) positionByOffset(offset int) (Position, error) {
	lm := ve.getLineMappings()
	if lm == nil || len(lm.startOffsets) == 0 || len(lm.lens) == 0 {
		return Position{1, 1}, errors.New("empty source editor")
	}
	if offset < 0 {
		// 偏移量为负，返回最初位置
		return Position{1, 1}, errors.New("offset is negative")
	}
	if offset >= ve.safeSourceCode.Len() {
		// 偏移量超出最大范围，返回最后位置
		lastLine := len(lm.startOffsets) - 1 // 最后一行的索引（从0开始）
		if lastLine < 0 || lastLine >= len(lm.lens) {
			return Position{1, 1}, utils.Errorf("offset %d is out of range", offset)
		}
		lastLineStart := lm.startOffsets[lastLine]
		lastLineLen := lm.lens[lastLine]
		outOfRange := utils.Errorf("offset %d is out of range", offset)
		if offset == ve.safeSourceCode.Len() && lastLineLen == 0 {
			// 特殊情况，最后一行无内容
			return Position{lastLine + 1, 1}, outOfRange
		}
		return Position{lastLine + 1, utils.Min(offset-lastLineStart, lastLineLen) + 1}, outOfRange
	}

	// 使用二分查找定位行
	low, high := 0, len(lm.startOffsets)-1
	for low <= high {
		mid := low + (high-low)/2
		startOffset := lm.startOffsets[mid]

		if startOffset == offset {
			return Position{mid + 1, 1}, nil
		} else if startOffset < offset {
			if mid == high || mid+1 >= len(lm.startOffsets) || lm.startOffsets[mid+1] > offset {
				column := offset - startOffset
				return Position{mid + 1, column + 1}, nil
			}
			low = mid + 1
		} else {
			high = mid - 1
		}
	}

	// 理论上不应该执行到这里
	return Position{1, 1}, errors.New("position not found")
}

func (ve *MemEditor) GetRangeOffset(start, end int) *Range {
	start, end = ClampOffsetPair(ve, start, end)
	return NewRangeFromOffsets(ve, start, end)
}

// GetRangeByByteOffsets builds a half-open range from parser byte offsets.
// MemEditor ranges store rune offsets, so translate both bounds first. Return
// nil when a bound is outside the source.
func (ve *MemEditor) GetRangeByByteOffsets(startByte, endByte int) *Range {
	if ve == nil {
		return nil
	}
	start, ok := ve.ByteOffsetToRuneIndex(startByte)
	if !ok {
		return nil
	}
	end, ok := ve.ByteOffsetToRuneIndex(endByte)
	if !ok {
		return nil
	}
	return ve.GetRangeOffset(start, end)
}

// GetSourceBoundaryPosition resolves an offset for a persisted source range.
// Unlike GetPositionByOffsetWithError, offset == CodeLength() is a valid
// exclusive end boundary (half-open ranges): an empty file has only offset 0,
// and a suite ending at EOF reports the file length. Offsets beyond that stay
// errors so corrupt rows are still diagnosed instead of clamped silently.
func (ve *MemEditor) GetSourceBoundaryPosition(offset int) (*Position, error) {
	if ve == nil {
		return NewPosition(1, 1), errors.New("empty source editor")
	}
	length := ve.CodeLength()
	if offset != length {
		return ve.GetPositionByOffsetWithError(offset)
	}
	lm := ve.getLineMappings()
	if lm == nil || len(lm.startOffsets) == 0 || len(lm.lens) == 0 {
		return ve.GetPositionByOffsetWithError(offset)
	}
	last := len(lm.startOffsets) - 1
	if offset == 0 {
		return NewPosition(1, 1), nil
	}
	return NewPosition(last+1, offset-lm.startOffsets[last]+1), nil
}

func (ve *MemEditor) GetRangeByPosition(start, end *Position) *Range {
	if ve == nil || start == nil || end == nil {
		return NewRange(start, end)
	}
	// Use best-effort offsets even when line/column is slightly out of range.
	// Clients (e.g. Monaco/LSP) may send stale end positions; clamp instead of dropping offsets.
	startOff := ve.GetOffsetByPositionRaw(start.GetLine(), start.GetColumn())
	endOff := ve.GetOffsetByPositionRaw(end.GetLine(), end.GetColumn())
	return NewRangeFromOffsets(ve, startOff, endOff)
}

func (ve *MemEditor) GetFullRange() *Range {
	return ve.GetRangeOffset(0, ve.safeSourceCode.Len())
}

// GetTextFromRangeWithError 根据Range获取文本，优先使用Offset，其次使用Line和Column
func (ve *MemEditor) GetTextFromRangeWithError(r *Range) (string, error) {
	start := r.GetStart()
	end := r.GetEnd()

	var startOffset, endOffset int
	// 使用Line和Column计算Offset
	var err error
	startOffset, err = ve.GetOffsetByPositionWithError(start.GetLine(), start.GetColumn())
	if err != nil {
		return "", err
	}
	endOffset, err = ve.GetOffsetByPositionWithError(end.GetLine(), end.GetColumn())
	if err != nil {
		return "", err
	}

	if startOffset > endOffset {
		return "", errors.New("start position is after end position")
	}
	return ve.Select(startOffset, endOffset)
}

// UpdateTextByRange 根据Range更新文本，优先使用Offset，其次使用Line和Column
func (ve *MemEditor) UpdateTextByRange(r *Range, newText string) error {
	start := r.GetStart()
	end := r.GetEnd()

	var startOffset, endOffset int
	var err error
	// 使用Line和Column计算Offset
	startOffset, err = ve.GetOffsetByPositionWithError(start.GetLine(), start.GetColumn())
	if err != nil {
		return err // 如果计算偏移出错，返回错误
	}
	endOffset, err = ve.GetOffsetByPositionWithError(end.GetLine(), end.GetColumn())
	if err != nil {
		return err // 如果计算偏移出错，返回错误
	}

	// 检查偏移范围是否有效
	if startOffset > endOffset {
		return errors.New("start position is after end position")
	}
	if endOffset > ve.safeSourceCode.Len() {
		return errors.New("end offset is out of bounds")
	}

	// 使用安全的字符串分割方式防止越界
	before := ve.safeSourceCode.SliceBeforeStart(startOffset) // 取起始偏移之前的文本
	after := ""                                               // 默认后续文本为空
	if endOffset < ve.safeSourceCode.Len() {
		after = ve.safeSourceCode.Slice2(endOffset, ve.safeSourceCode.Len()) // 取结束偏移之后的文本
	}

	ve.safeSourceCode = NewSafeString(before + newText + after) // 构造新的源代码

	// 更新行信息映射
	ve.invalidateSourceCodeState()
	return nil
}

func (ve *MemEditor) ResetSourceCodeHash() {
	if ve == nil {
		return
	}
	ve.sourceCodeMd5 = ""
	ve.sourceCodeSha1 = ""
	ve.sourceCodeSha256 = ""
	ve.irSourceHash.Store(nil)
}

// recalculateLineMappings 重新计算行映射
func (ve *MemEditor) recalculateLineMappings() {
	data := ve.safeSourceCode.Bytes()
	lineNums := bytes.Count(data, []byte{'\n'}) + 1

	lm := &lineMappings{
		lens:         make([]int, 0, lineNums),
		startOffsets: make([]int, 1, lineNums),
	}
	currentOffset := 0
	currentLineLen := 0

	if len(data) == 0 {
		lm.lens = append(lm.lens, 0)
		ve.lineMappings.Store(lm)
		return
	}

	if ve.safeSourceCode.isASCII() || !ve.safeSourceCode.utf8Valid {
		for _, b := range data {
			if b == '\n' {
				lm.lens = append(lm.lens, currentLineLen)
				currentOffset++
				lm.startOffsets = append(lm.startOffsets, currentOffset)
				currentLineLen = 0
				continue
			}
			currentLineLen++
			currentOffset++
		}
	} else {
		bytePos := 0
		lm.byteStarts = []int{0}
		for len(data) > 0 {
			r, size := utf8.DecodeRune(data)
			data = data[size:]
			bytePos += size
			if r == '\n' {
				lm.lens = append(lm.lens, currentLineLen)
				currentOffset++
				lm.startOffsets = append(lm.startOffsets, currentOffset)
				lm.byteStarts = append(lm.byteStarts, bytePos)
				currentLineLen = 0
				continue
			}
			currentLineLen++
			currentOffset++
		}
	}
	lm.lens = append(lm.lens, currentLineLen)
	ve.lineMappings.Store(lm)
}

func (ve *MemEditor) GetTextFromOffset(offset1, offset2 int) string {
	return ve.textAtOffsets(offset1, offset2, false)
}

func (ve *MemEditor) textAtOffsets(offset1, offset2 int, share bool) string {
	start, end := utils.Min(offset1, offset2), utils.Max(offset1, offset2)
	if start < 0 {
		start = 0
	}
	if end > ve.safeSourceCode.Len() {
		end = ve.safeSourceCode.Len()
	}
	if start >= end {
		return ""
	}
	if share {
		return ve.safeSourceCode.rangeSlice(start, end)
	}
	return ve.safeSourceCode.Slice2(start, end)
}

func (ve *MemEditor) GetOffsetByPosition(p *Position) int {
	return ve.GetOffsetByPositionRaw(p.GetLine(), p.GetColumn())
}

func (ve *MemEditor) GetTextFromPosition(p1, p2 *Position) string {
	return ve.GetTextFromOffset(ve.GetOffsetByPositionRaw(p1.GetLine(), p1.GetColumn()), ve.GetOffsetByPositionRaw(p2.GetLine(), p2.GetColumn()))
}

func (ve *MemEditor) GetTextFromPositionInt(startLine, startCol, endLine, endCol int) string {
	return ve.GetTextFromOffset(ve.GetOffsetByPositionRaw(startLine, startCol), ve.GetOffsetByPositionRaw(endLine, endCol))
}

func (ve *MemEditor) rangeText(i *Range) string {
	return ve.textAtOffsets(ve.GetOffsetByPosition(i.GetStart()), ve.GetOffsetByPosition(i.GetEnd()), true)
}

func (ve *MemEditor) GetTextFromRange(i *Range) string {
	return ve.GetTextFromPosition(i.GetEnd(), i.GetStart())
}

func (ve *MemEditor) boundary(c rune) bool {
	return !('a' <= c && c <= 'z') && !('A' <= c && c <= 'Z') && !('0' <= c && c <= '9')
}

func (ve *MemEditor) ExpandWordTextOffset(startOffset, endOffset int) (int, int) {
	// 扩展起始偏移到前一个单词边界
	startWordOffset := startOffset
	for startWordOffset > 0 && !ve.boundary(rune(ve.safeSourceCode.Slice1(startWordOffset-1))) {
		startWordOffset--
	}

	// 扩展结束偏移到后一个单词边界
	endWordOffset := endOffset
	for endWordOffset < ve.safeSourceCode.Len() && !ve.boundary(ve.safeSourceCode.Slice1(endWordOffset)) {
		endWordOffset++
	}
	return startWordOffset, endWordOffset
}

func (ve *MemEditor) ExpandWordTextRange(i *Range) *Range {
	startPos := i.GetStart()
	endPos := i.GetEnd()

	startOffset, _ := ve.GetOffsetByPositionWithError(startPos.GetLine(), startPos.GetColumn())
	endOffset, _ := ve.GetOffsetByPositionWithError(endPos.GetLine(), endPos.GetColumn())

	startWordOffset, endWordOffset := ve.ExpandWordTextOffset(startOffset, endOffset)

	return ve.GetRangeByPosition(ve.GetPositionByOffset(startWordOffset), ve.GetPositionByOffset(endWordOffset))
}

func (ve *MemEditor) GetWordTextFromOffset(start, end int) string {
	start, end = ve.ExpandWordTextOffset(start, end)

	return ve.GetTextFromOffset(start, end)
}

func (ve *MemEditor) GetWordTextFromRange(i *Range) string {
	i = ve.ExpandWordTextRange(i)

	return ve.GetTextFromRange(i)
}

// GetWordWithPointAtPosition 获取光标所在的单词，如果光标前面是 . 的话，还会尝试往前找一个单词
// 例如: a.b.c.d 光标在 d 的位置，会返回 (c.d, startPos, endPos)
// 这个方法复刻了 yakit Monaco Editor 中的 getWordWithPointAtPosition 逻辑
func (ve *MemEditor) GetWordWithPointAtPosition(position *Position) (word string, start *Position, end *Position) {
	if position == nil {
		return "", nil, nil
	}

	// 获取当前位置的单词范围
	wordRange := ve.GetRangeByPosition(position, position)
	wordRange = ve.ExpandWordTextRange(wordRange)

	word = wordRange.GetText()
	start = wordRange.GetStart()
	end = wordRange.GetEnd()

	// 如果起始列 > 0，检查前一个字符是否是 '.'
	if start.GetColumn() > 0 {
		prevCharOffset, err := ve.GetOffsetByPositionWithError(start.GetLine(), start.GetColumn()-1)
		if err == nil && prevCharOffset >= 0 && prevCharOffset < ve.safeSourceCode.Len() {
			prevChar := ve.safeSourceCode.Slice1(prevCharOffset)

			if prevChar == '.' {
				// 前一个字符是 '.'，尝试往前找一个单词
				if start.GetColumn() >= 2 {
					prevWordPos := ve.GetPositionByLine(start.GetLine(), start.GetColumn()-2)
					prevWordRange := ve.GetRangeByPosition(prevWordPos, prevWordPos)
					prevWordRange = ve.ExpandWordTextRange(prevWordRange)
					prevWord := prevWordRange.GetText()

					if prevWord != "" {
						// 连接前一个单词 + "." + 当前单词
						word = prevWord + "." + word
						start = prevWordRange.GetStart()
					} else {
						// 只有 "." + 当前单词
						word = "." + word
						start = ve.GetPositionByLine(start.GetLine(), start.GetColumn()-1)
					}
				} else {
					// 只有 "." + 当前单词
					word = "." + word
					start = ve.GetPositionByLine(start.GetLine(), start.GetColumn()-1)
				}
			}
		}
	}

	return word, start, end
}

func (ve *MemEditor) IsOffsetValid(offset int) bool {
	return offset >= 0 && offset <= ve.safeSourceCode.Len()
}

func (ve *MemEditor) IsValidPosition(line, col int) bool {
	lm := ve.getLineMappings()
	if line < 1 || col < 0 {
		return false
	}
	adjustedLine := line - 1
	if lm == nil || adjustedLine >= len(lm.startOffsets) || adjustedLine >= len(lm.lens) {
		return false
	}
	return col <= lm.lens[adjustedLine]
}

func (ve *MemEditor) FindStringRange(feature string, callback func(*Range) error) error {
	startIndex := 0
	for {
		featureRunes := []rune(feature)
		featureLen := len(featureRunes)
		index := ve.safeSourceCode.SafeSliceToEnd(startIndex).Index(featureRunes)
		if index == -1 {
			break // No more matches found
		}

		absoluteIndex := startIndex + index
		startPos, _ := ve.GetPositionByOffsetWithError(absoluteIndex)
		endPos, _ := ve.GetPositionByOffsetWithError(absoluteIndex + featureLen)
		err := callback(ve.GetRangeByPosition(startPos, endPos))
		if err != nil {
			return err // Return error if callback fails
		}

		startIndex = absoluteIndex + featureLen // Move past this feature occurrence
	}
	return nil
}

func (ve *MemEditor) FindStringRangeIndexFirst(startIndex int, feature string, callback func(*Range)) (end int, ok bool) {
	var r *Range
	ve.FindStringRange(feature, func(ri *Range) error {
		r = ri
		ok = true
		callback(ri)
		return ErrorStop
	})
	if !ok {
		return -1, false
	}
	return r.GetEndOffset(), true
}

func (ve *MemEditor) FindRegexpRange(patternStr string, callback func(*Range) error) error {
	pattern, err := regexp2.Compile(patternStr, regexp2.None)
	if err != nil {
		return err // 处理正则表达式编译错误
	}
	match, err := pattern.FindRunesMatch(ve.safeSourceCode.Runes())
	if err != nil {
		return err
	}

	for {
		if match == nil {
			break
		}
		matchStart := match.Index
		matchEnd := matchStart + match.Length

		startPos, _ := ve.GetPositionByOffsetWithError(matchStart)
		endPos, _ := ve.GetPositionByOffsetWithError(matchEnd)
		err = callback(ve.GetRangeByPosition(startPos, endPos))
		if err != nil {
			return err // 如果回调函数出错，提前退出
		}
		match, err = pattern.FindNextMatch(match)
		if err != nil {
			return err
		}
	}

	return nil
}

func (ve *MemEditor) GetMinAndMaxOffset(pos ...*Position) (int, int) {
	minOffset := ve.safeSourceCode.Len()
	maxOffset := 0
	for _, p := range pos {
		offset := ve.GetOffsetByPosition(p)
		minOffset = utils.Min(minOffset, offset)
		maxOffset = utils.Max(maxOffset, offset)
	}
	return minOffset, maxOffset
}

func (ve *MemEditor) GetContextAroundRange(startPos, endPos *Position, n int, prefix ...func(i int) string) (string, error) {
	var prefixFunc func(i int) string
	if len(prefix) > 0 && prefix[0] != nil {
		prefixFunc = prefix[0]
	}
	return ve.GetContextAroundRangeEx(startPos, endPos, n, prefixFunc, nil)
}

func (ve *MemEditor) GetContextAroundRangeEx(startPos, endPos *Position, n int, prefix func(i int) string, suffix func(i int) string) (string, error) {
	lm := ve.getLineMappings()
	if lm == nil {
		return "", errors.New("empty source editor")
	}
	start, end := ve.GetMinAndMaxOffset(startPos, endPos)
	if start < 0 || end > ve.safeSourceCode.Len() || start > end {
		return "", errors.New("invalid range")
	}

	startLine, _ := ve.GetPositionByOffsetWithError(start)
	endLine, _ := ve.GetPositionByOffsetWithError(end)

	startContextLine := utils.Max(startLine.GetLine()-n, 1)
	endContextLine := utils.Min(endLine.GetLine()+n, len(lm.startOffsets))

	var contextBuilder strings.Builder
	for i := startContextLine; i <= endContextLine; i++ {
		lineText, _ := ve.GetLine(i)
		if prefix != nil {
			contextBuilder.WriteString(prefix(i))
		}
		contextBuilder.WriteString(lineText)
		if suffix != nil {
			contextBuilder.WriteString(suffix(i))
		}
		contextBuilder.WriteString("\n")
	}

	return contextBuilder.String(), nil
}

func (ve *MemEditor) GetTextFromRangeContext(i *Range, lineNum int) string {
	startPos := i.GetStart()
	endPos := i.GetEnd()
	context, _ := ve.GetContextAroundRange(startPos, endPos, lineNum)
	return context
}

func (ve *MemEditor) getCurrentSourceCodeContextText() string {
	salt := ve.safeSourceCode.String()
	if len(ve.sourceCodeCtxStack) > 0 {
		salt += strings.Join(ve.sourceCodeCtxStack, "\n")
	}
	return salt
}

func (ve *MemEditor) SourceCodeMd5() string {
	if ve.sourceCodeMd5 == "" {
		ve.sourceCodeMd5 = utils.CalcMd5(ve.getCurrentSourceCodeContextText())
	}
	return ve.sourceCodeMd5
}

func (ve *MemEditor) GetPureSourceHash() string {
	return codec.Sha256(ve.safeSourceCode.String())
}

func (ve *MemEditor) SourceCodeSha1() string {
	if ve.sourceCodeSha1 == "" {
		ve.sourceCodeSha1 = utils.CalcSha1(ve.getCurrentSourceCodeContextText())
	}
	return ve.sourceCodeSha1
}

func (ve *MemEditor) SourceCodeSha256() string {
	if ve.sourceCodeSha256 == "" {
		ve.sourceCodeSha256 = utils.CalcSha256(ve.getCurrentSourceCodeContextText())
	}
	return ve.sourceCodeSha256
}

func (ve *MemEditor) GetSourceCode(index ...int) string {
	if len(index) == 0 {
		return ve.safeSourceCode.String()
	} else if len(index) == 1 {
		return ve.safeSourceCode.SliceBeforeStart(index[0])
	} else if len(index) >= 2 {
		return ve.safeSourceCode.Slice2(index[0], index[1])
	} else {
		log.Warnf("GetSourceCode: invalid index: %v", index)
		return ""
	}
}

// GetSourceCodeUnsafe returns the full source code without allocating a new string.
//
// WARNING: The returned string aliases internal buffers. It is intended for
// read-only, performance-sensitive paths (e.g. scanning/matching). Do not use it
// if the underlying editor may be mutated concurrently.
func (ve *MemEditor) GetSourceCodeUnsafe() string {
	if ve == nil || ve.safeSourceCode == nil {
		return ""
	}
	return utils.UnsafeBytesToString(ve.safeSourceCode.Bytes())
}

func (e *MemEditor) GetTextContextWithPrompt(p *Range, n int, msg ...string) string {
	start := p.GetStart()
	end := p.GetEnd()

	const prefixTemplate = "%4d | "
	const prefixHitTemplate = "%4d > "
	const suffixTemplate = "       "

	endMessage := strings.Join(msg, " ")
	endMessage = strings.ReplaceAll(endMessage, "\n", " ")

	raw, err := e.GetContextAroundRangeEx(start, end, n, func(i int) string {
		if i >= start.GetLine() && i <= end.GetLine() {
			return fmt.Sprintf(prefixHitTemplate, i)
		} else {
			return fmt.Sprintf(prefixTemplate, i)
		}
	}, func(i int) string {
		if i > end.GetLine() || i < start.GetLine() {
			return ""
		}

		var buf bytes.Buffer
		buf.WriteByte('\n')
		buf.WriteString(suffixTemplate)

		if start.GetLine() == end.GetLine() {
			line, _ := e.GetLine(i)
			for j := 0; j < len(line); j++ {
				if j < start.GetColumn() {
					buf.WriteByte(' ')
				} else if j == start.GetColumn() {
					buf.WriteByte('^')
				} else if j > start.GetColumn() && j <= end.GetColumn() {
					buf.WriteByte('~')
				} else {
					buf.WriteByte(' ')
				}
			}
			if strings.TrimSpace(endMessage) != "" {
				buf.WriteString(" -- " + endMessage)
			}
			return buf.String()
		}

		if start.GetLine() > end.GetLine() {
			return ""
		}

		if i < end.GetLine() && i > start.GetLine() {
			line, _ := e.GetLine(i)
			for j := 0; j < len(line); j++ {
				buf.WriteByte('~')
			}
			return buf.String()
		}

		if i == start.GetLine() {
			line, _ := e.GetLine(i)
			for j := 0; j < len(line); j++ {
				if j < start.GetColumn() {
					buf.WriteByte(' ')
				} else if j == start.GetColumn() {
					buf.WriteByte('^')
				} else {
					buf.WriteByte('~')
				}
			}
			return buf.String()
		}

		if i == end.GetLine() {
			for j := 0; j < end.GetColumn()+1; j++ {
				if j == end.GetColumn() {
					buf.WriteByte('^')
				} else if j < end.GetColumn() {
					buf.WriteByte('~')
				} else {
					buf.WriteByte(' ')
				}
			}
			if strings.TrimSpace(endMessage) != "" {
				buf.WriteString(" -- " + endMessage)
			}
			return buf.String()
		}

		return ""
	})
	if err != nil {
		return ""
	}
	return raw
}

// =============================================================================
// 编辑功能 - Edit Functions
// =============================================================================

// InsertAtPosition 在指定位置插入文本
func (ve *MemEditor) InsertAtPosition(pos *Position, text string) error {
	if pos == nil {
		return errors.New("position cannot be nil")
	}

	offset, err := ve.GetOffsetByPositionWithError(pos.GetLine(), pos.GetColumn())
	if err != nil {
		return err
	}

	return ve.InsertAtOffset(offset, text)
}

// InsertAtOffset 在指定偏移量处插入文本
func (ve *MemEditor) InsertAtOffset(offset int, text string) error {
	if offset < 0 || offset > ve.safeSourceCode.Len() {
		return errors.New("offset out of bounds")
	}

	before := ve.safeSourceCode.SliceBeforeStart(offset)
	after := ""
	if offset < ve.safeSourceCode.Len() {
		after = ve.safeSourceCode.Slice2(offset, ve.safeSourceCode.Len())
	}

	ve.safeSourceCode = NewSafeString(before + text + after)
	ve.invalidateSourceCodeState()

	return nil
}

// InsertAtLine 在指定行号的开头插入文本（行号从1开始）
func (ve *MemEditor) InsertAtLine(lineNumber int, text string) error {
	lm := ve.getLineMappings()
	if lineNumber < 1 {
		return errors.New("line number must be positive")
	}
	if lm == nil {
		return errors.New("empty source editor")
	}

	// 如果行号超出范围，在最后添加新行
	if lineNumber > len(lm.startOffsets) {
		// 添加到文件末尾，确保以换行符结尾
		sourceCode := ve.safeSourceCode.String()
		if !strings.HasSuffix(sourceCode, "\n") {
			sourceCode += "\n"
		}
		// 添加空行直到目标行号
		for i := len(lm.startOffsets); i < lineNumber-1; i++ {
			sourceCode += "\n"
		}
		sourceCode += text
		ve.safeSourceCode = NewSafeString(sourceCode)
		ve.invalidateSourceCodeState()
		return nil
	}

	offset, err := ve.GetStartOffsetByLine(lineNumber)
	if err != nil {
		return err
	}

	return ve.InsertAtOffset(offset, text)
}

// ReplaceLine 替换指定行的内容（行号从1开始）
func (ve *MemEditor) ReplaceLine(lineNumber int, text string) error {
	lm := ve.getLineMappings()
	if lineNumber < 1 {
		return errors.New("line number must be positive")
	}
	if lm == nil {
		return errors.New("empty source editor")
	}

	if lineNumber > len(lm.startOffsets) {
		return errors.New("line number out of range")
	}

	startOffset, err := ve.GetStartOffsetByLine(lineNumber)
	if err != nil {
		return err
	}

	endOffset, err := ve.GetEndOffsetByLine(lineNumber)
	if err != nil {
		return err
	}

	before := ve.safeSourceCode.SliceBeforeStart(startOffset)
	after := ""
	if endOffset < ve.safeSourceCode.Len() {
		after = ve.safeSourceCode.Slice2(endOffset, ve.safeSourceCode.Len())
	}

	ve.safeSourceCode = NewSafeString(before + text + after)
	ve.invalidateSourceCodeState()

	return nil
}

// ReplaceLineRange 替换指定行范围的内容（行号从1开始，包含起始和结束行）
func (ve *MemEditor) ReplaceLineRange(startLine, endLine int, text string) error {
	lm := ve.getLineMappings()
	if startLine < 1 || endLine < 1 {
		return errors.New("line numbers must be positive")
	}
	if lm == nil {
		return errors.New("empty source editor")
	}

	if startLine > endLine {
		return errors.New("start line must be less than or equal to end line")
	}

	if startLine > len(lm.startOffsets) || endLine > len(lm.startOffsets) {
		return errors.New("line number out of range")
	}

	startOffset, err := ve.GetStartOffsetByLine(startLine)
	if err != nil {
		return err
	}

	endOffset, err := ve.GetEndOffsetByLine(endLine)
	if err != nil {
		return err
	}

	before := ve.safeSourceCode.SliceBeforeStart(startOffset)
	after := ""
	if endOffset < ve.safeSourceCode.Len() {
		after = ve.safeSourceCode.Slice2(endOffset, ve.safeSourceCode.Len())
	}

	ve.safeSourceCode = NewSafeString(before + text + after)
	ve.invalidateSourceCodeState()

	return nil
}

// DeleteLine 删除指定行（行号从1开始）
func (ve *MemEditor) DeleteLine(lineNumber int) error {
	lm := ve.getLineMappings()
	if lineNumber < 1 {
		return errors.New("line number must be positive")
	}
	if lm == nil {
		return errors.New("empty source editor")
	}

	if lineNumber > len(lm.startOffsets) {
		return errors.New("line number out of range")
	}

	startOffset, err := ve.GetStartOffsetByLine(lineNumber)
	if err != nil {
		return err
	}

	// 对于最后一行，需要特殊处理
	if lineNumber == len(lm.startOffsets) {
		// 如果是最后一行，删除到文件末尾
		before := ve.safeSourceCode.SliceBeforeStart(startOffset)
		// 如果前面有内容且不以换行符结尾，移除前面的换行符
		if len(before) > 0 && strings.HasSuffix(before, "\n") {
			before = before[:len(before)-1]
		}
		ve.safeSourceCode = NewSafeString(before)
	} else {
		// 不是最后一行，删除包括换行符
		endOffset, err := ve.GetEndOffsetByLine(lineNumber)
		if err != nil {
			return err
		}
		// 包括行末的换行符
		if endOffset < ve.safeSourceCode.Len() {
			endOffset++
		}

		before := ve.safeSourceCode.SliceBeforeStart(startOffset)
		after := ""
		if endOffset < ve.safeSourceCode.Len() {
			after = ve.safeSourceCode.Slice2(endOffset, ve.safeSourceCode.Len())
		}

		ve.safeSourceCode = NewSafeString(before + after)
	}

	ve.invalidateSourceCodeState()
	return nil
}

// DeleteLineRange 删除指定行范围（行号从1开始，包含起始和结束行）
func (ve *MemEditor) DeleteLineRange(startLine, endLine int) error {
	lm := ve.getLineMappings()
	if startLine < 1 || endLine < 1 {
		return errors.New("line numbers must be positive")
	}
	if lm == nil {
		return errors.New("empty source editor")
	}

	if startLine > endLine {
		return errors.New("start line must be less than or equal to end line")
	}

	if startLine > len(lm.startOffsets) || endLine > len(lm.startOffsets) {
		return errors.New("line number out of range")
	}

	startOffset, err := ve.GetStartOffsetByLine(startLine)
	if err != nil {
		return err
	}

	var endOffset int
	// 对于最后一行，需要特殊处理
	if endLine == len(lm.startOffsets) {
		endOffset = ve.safeSourceCode.Len()
		// 如果删除包含最后一行，需要删除前面的换行符
		if startLine > 1 && startOffset > 0 {
			startOffset--
		}
	} else {
		endOffset, err = ve.GetEndOffsetByLine(endLine)
		if err != nil {
			return err
		}
		// 包括行末的换行符
		endOffset++
	}

	before := ve.safeSourceCode.SliceBeforeStart(startOffset)
	after := ""
	if endOffset < ve.safeSourceCode.Len() {
		after = ve.safeSourceCode.Slice2(endOffset, ve.safeSourceCode.Len())
	}

	ve.safeSourceCode = NewSafeString(before + after)
	ve.invalidateSourceCodeState()

	return nil
}

// AppendLine 在文件末尾添加新行
func (ve *MemEditor) AppendLine(text string) error {
	sourceCode := ve.safeSourceCode.String()
	if !strings.HasSuffix(sourceCode, "\n") && sourceCode != "" {
		sourceCode += "\n"
	}
	sourceCode += text

	ve.safeSourceCode = NewSafeString(sourceCode)
	ve.invalidateSourceCodeState()

	return nil
}

// PrependLine 在文件开头添加新行
func (ve *MemEditor) PrependLine(text string) error {
	sourceCode := text + "\n" + ve.safeSourceCode.String()
	ve.safeSourceCode = NewSafeString(sourceCode)
	ve.invalidateSourceCodeState()

	return nil
}
