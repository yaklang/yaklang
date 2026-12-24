package csource

// A generated translation unit needs the header that declares what it spells,
// and no other. The preamble is written before the functions, so the choice is
// made on the finished text: a header stays when one of its names appears.
type headerUse struct {
	header    string
	names     []string
	functions bool
}

var headerUses = []headerUse{
	{header: "stdalign.h", names: []string{"alignas", "alignof"}},
	{header: "stdbool.h", names: []string{"bool", "true", "false"}},
	{header: "stddef.h", names: []string{"size_t", "ptrdiff_t", "max_align_t", "NULL", "wchar_t"}},
	// The extension functions below can be hidden by feature macros.
	// Keep their existing fallback declarations when a header is retained.
	{header: "stdio.h", names: []string{"FILE", "stdin", "stdout", "stderr", "fdopen", "fileno"}},
	{header: "stdio.h", functions: true, names: []string{
		"printf", "fprintf", "sprintf", "snprintf", "vprintf", "vfprintf",
		"scanf", "fscanf", "sscanf",
		"vsnprintf", "puts", "fputs", "fputc", "putc", "putchar", "getc", "getchar",
		"fopen", "freopen", "fclose", "fread", "fwrite", "fflush",
		"perror", "fseek", "ftell", "setbuf", "setvbuf",
	}},
	{header: "string.h", names: []string{"memrchr", "strdup", "strndup"}},
	{header: "string.h", functions: true, names: []string{
		"memcpy", "memmove", "memset", "memcmp", "memchr",
		"strlen", "strcmp", "strncmp", "strcpy", "strncpy", "strcat", "strncat",
		"strchr", "strrchr", "strstr", "strerror", "strtok",
		"strspn", "strcspn", "strpbrk", "strcoll", "strxfrm",
	}},
}

// identifierAppears reports the name as a whole word, so that `strlen` is not
// found inside `my_strlen_helper` and `bool` is not found inside `boolean`.
func identifierAppears(text, name string) bool {
	for cursor := 0; cursor+len(name) <= len(text); cursor++ {
		if text[cursor:cursor+len(name)] != name {
			continue
		}
		if cursor > 0 && isIdentifierByte(text[cursor-1]) {
			continue
		}
		if end := cursor + len(name); end < len(text) && isIdentifierByte(text[end]) {
			continue
		}
		return true
	}
	return false
}

func isIdentifierByte(ch byte) bool {
	return ch == '_' || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')
}
