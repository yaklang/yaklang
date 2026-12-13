package csource

import (
	"regexp"
	"strconv"
	"strings"
)

var bufferEnd = regexp.MustCompile(`(?m)^ +\(\*\(\(uint8_t \*\)\(\((v[0-9]+) \+ ([vp][0-9]+)\)\)\)\) = 0;\n +return (v[0-9]+);\n`)
var bufferCopy = regexp.MustCompile(`^(v[0-9]+) = (memcpy|memmove|__memcpy_chk|__memmove_chk)\((v[0-9]+), [^;]+\);$`)
var bufferByte = regexp.MustCompile(`^\(\*\(\(uint8_t \*\)\((v[0-9]+)\)\)\) = (0|0x[0-9a-f]+ULL);$`)

// A copied buffer with an explicit trailing zero and a return can be
// declared as char *. Only change private buffers whose other accesses
// are stores of values representable by both signed and unsigned char.
func (e *ssaEmitter) recoverStringBuffer(firstRange int) {
	body := e.body.String()
	if e.model == nil || e.model.HasDWARF || !strings.Contains(body, " = 0;\n") ||
		(!strings.Contains(body, "memcpy") && !strings.Contains(body, "memmove")) {
		return
	}
	m := bufferEnd.FindStringSubmatchIndex(body)
	if m == nil {
		return
	}
	name, index := body[m[2]:m[3]], body[m[4]:m[5]]
	if name != body[m[6]:m[7]] || !integerCType(e.declNameTypes[index]) {
		return
	}
	types, uses := e.copyTemporaries(strings.SplitAfter(body, "\n"))
	if types[name] != "void *" {
		return
	}
	statement := func(at int) string {
		start := strings.LastIndexByte(body[:at], '\n') + 1
		end, _, _ := strings.Cut(body[at:], "\n")
		return strings.TrimSpace(body[start : at+len(end)])
	}
	var edits []textEdit
	var buffers []string
	for _, at := range uses[name] {
		if at == m[2] || at == m[6] {
			continue
		}
		if at >= m[0] {
			return
		}
		stmt := statement(at)
		if store := bufferByte.FindStringSubmatch(stmt); store != nil && store[1] == name {
			n, err := strconv.ParseUint(strings.TrimSuffix(store[2], "ULL"), 0, 8)
			if err != nil || n > 127 {
				return
			}
			edits = append(edits, textEdit{at - len("(*((uint8_t *)("), at + len(name) + len(")))"), name + "[0]"})
			continue
		}
		if !strings.HasPrefix(body[at:], name+" = ") {
			return
		}
		call := bufferCopy.FindStringSubmatch(stmt)
		if call == nil || call[1] != name || e.selected[call[2]] || e.selected["malloc"] {
			return
		}
		dst := call[3]
		sites := uses[dst]
		if types[dst] != "void *" || len(sites) != 3 ||
			!strings.HasPrefix(statement(sites[0]), dst+" = malloc(") ||
			statement(sites[1]) != "if ("+dst+" == 0) return 0;" || statement(sites[2]) != stmt {
			return
		}
		buffers = append(buffers, dst)
	}
	if len(buffers) == 0 {
		return
	}
	for _, v := range append(buffers, name) {
		e.declNameTypes[v] = e.bytePointerType()
	}
	edits = append(edits, textEdit{m[2] - len("(*((uint8_t *)(("), m[5] + len("))))"), name + "[" + index + "]"})
	e.editBody(firstRange, edits)
}
