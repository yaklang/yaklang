package php

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/gadget"
)

// sampleRequest builds a Request containing every declared parameter
// with a value suitable for exercising the chain.
func sampleRequest(spec gadget.ChainSpec) *gadget.Request {
	req := &gadget.Request{}
	for _, p := range spec.Params {
		switch p.Name {
		case paramFunction:
			req.Func = "system"
		case paramParameter:
			req.Param = "id; echo pwned"
		case paramCommand:
			req.Cmd = "id"
		case paramCode:
			req.Code = "echo 'pwned';"
		case paramRemotePath:
			req.RemotePath = "/tmp/phpggc-test"
		case paramData:
			req.Data = []byte("line one\nline two")
		case paramTimestamp:
			req.Timestamp = 1700000000
		}
	}
	return req
}

func TestProviderListCountAndFamilies(t *testing.T) {
	p := NewProvider()
	specs := p.List()
	if got := len(specs); got != 56 {
		t.Fatalf("len(NewProvider().List()) = %d, want 56", got)
	}

	wantFamilies := map[string]int{
		"Laravel":   22,
		"Symfony":   16,
		"Monolog":   10, // RCE1-9 plus FW1
		"WordPress": 2,
		"Magento2":  2,
		"Doctrine":  2,
		"Guzzle":    2,
	}
	gotFamilies := make(map[string]int)
	seen := make(map[string]bool)
	for _, spec := range specs {
		if spec.Name == "" {
			t.Fatal("registered chain has empty name")
		}
		if seen[spec.Name] {
			t.Fatalf("duplicate chain name %q", spec.Name)
		}
		seen[spec.Name] = true
		if spec.Family == "" {
			t.Errorf("chain %q has empty family", spec.Name)
		}
		if spec.Desc == "" {
			t.Errorf("chain %q has empty description", spec.Name)
		}
		if len(spec.Aliases) == 0 {
			t.Errorf("chain %q has no alias", spec.Name)
		}
		gotFamilies[spec.Family]++
	}
	for family, want := range wantFamilies {
		if got := gotFamilies[family]; got != want {
			t.Errorf("family %s has %d chains, want %d", family, got, want)
		}
	}

	if p.Lang() != "php" {
		t.Errorf("Lang() = %q, want php", p.Lang())
	}
	if aliases := p.Aliases(); len(aliases) == 0 {
		t.Error("Aliases() is empty")
	}
}

func TestProviderGeneratesAllChains(t *testing.T) {
	p := NewProvider()
	for _, spec := range p.List() {
		spec := spec
		t.Run(spec.Name, func(t *testing.T) {
			got, err := p.Generate(spec.Name, sampleRequest(spec))
			if err != nil {
				t.Fatalf("Generate(%s) error: %v", spec.Name, err)
			}
			if len(got) == 0 {
				t.Fatalf("Generate(%s) returned empty payload", spec.Name)
			}
			if err := validatePHP(got); err != nil {
				t.Fatalf("Generate(%s) returned invalid PHP serialization: %v\npayload: %q", spec.Name, err, got)
			}
			// Every phpggc chain is either an object or a top-level array.
			if got[0] != 'O' && got[0] != 'a' && got[0] != 'C' {
				t.Fatalf("Generate(%s) starts with %q, want O/a/C", spec.Name, got[:1])
			}
		})
	}
}

func TestProviderAliasesResolve(t *testing.T) {
	p := NewProvider()
	for _, spec := range p.List() {
		spec := spec
		t.Run(spec.Name, func(t *testing.T) {
			req := sampleRequest(spec)
			want, err := p.Generate(spec.Name, req)
			if err != nil {
				t.Fatalf("Generate(%s): %v", spec.Name, err)
			}
			for _, alias := range spec.Aliases {
				if _, ok := p.Get(alias); !ok {
					t.Errorf("Get(%q) did not resolve alias of %s", alias, spec.Name)
				}
				got, err := p.Generate(alias, req)
				if err != nil {
					t.Fatalf("Generate(alias %q): %v", alias, err)
				}
				if !bytes.Equal(got, want) {
					t.Errorf("alias %q generated different bytes than %s", alias, spec.Name)
				}
			}
		})
	}
}

func TestProviderForgivingNameMatching(t *testing.T) {
	p := NewProvider()
	req := &gadget.Request{Func: "system", Param: "id"}
	want, err := p.Generate("LaravelRCE1", req)
	if err != nil {
		t.Fatalf("baseline Generate: %v", err)
	}

	names := []string{
		"LaravelRCE1",
		"Laravel/RCE1",
		"laravel_rce1",
		"laravel-rce1",
		"laravel.rce1",
		"  LARAVEL/RCE1  ",
		"LaravelRCE01", // unknown, checked separately below
	}
	for _, name := range names[:len(names)-1] {
		got, err := p.Generate(name, req)
		if err != nil {
			t.Errorf("Generate(%q) error: %v", name, err)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("Generate(%q) differs from canonical LaravelRCE1", name)
		}
		if _, ok := p.Get(name); !ok {
			t.Errorf("Get(%q) did not resolve", name)
		}
	}
	if _, ok := p.Get(names[len(names)-1]); ok {
		t.Errorf("Get(%q) unexpectedly resolved", names[len(names)-1])
	}
}

func TestProviderTimestampReproducible(t *testing.T) {
	p := NewProvider()
	when := int64(1700000000) // 2023-11-14 22:13:20 UTC
	wantDate := "2023-11-14 22:13:20.000000"

	cases := []struct {
		name string
		req  *gadget.Request
	}{
		{
			name: "MonologFW1",
			req:  &gadget.Request{RemotePath: "/tmp/x", Data: []byte("hello"), Timestamp: when},
		},
		{
			name: "SymfonyRCE14",
			req:  &gadget.Request{Func: "system", Param: "id", Timestamp: when},
		},
	}
	for _, tc := range cases {
		first, err := p.Generate(tc.name, tc.req)
		if err != nil {
			t.Fatalf("%s fixed timestamp Generate: %v", tc.name, err)
		}
		second, err := p.Generate(tc.name, tc.req)
		if err != nil {
			t.Fatalf("%s repeat Generate: %v", tc.name, err)
		}
		if !bytes.Equal(first, second) {
			t.Errorf("%s output is not reproducible with a fixed timestamp", tc.name)
		}
		if !bytes.Contains(first, []byte(wantDate)) {
			t.Errorf("%s output does not contain formatted timestamp %q: %q", tc.name, wantDate, first)
		}

		other := *tc.req
		other.Timestamp = when + 1
		third, err := p.Generate(tc.name, &other)
		if err != nil {
			t.Fatalf("%s alternate timestamp Generate: %v", tc.name, err)
		}
		if bytes.Equal(first, third) {
			t.Errorf("%s output ignored a changed timestamp", tc.name)
		}
	}
}

func TestProviderPositionalFallback(t *testing.T) {
	p := NewProvider()

	named, err := p.Generate("LaravelRCE1", &gadget.Request{Func: "system", Param: "id"})
	if err != nil {
		t.Fatalf("named Generate: %v", err)
	}
	cases := []struct {
		name string
		req  *gadget.Request
	}{
		{"all positional", &gadget.Request{Args: []string{"system", "id"}}},
		{"mixed positional", &gadget.Request{Func: "system", Args: []string{"id"}}},
	}
	for _, tc := range cases {
		got, err := p.Generate("LaravelRCE1", tc.req)
		if err != nil {
			t.Fatalf("%s Generate: %v", tc.name, err)
		}
		if !bytes.Equal(got, named) {
			t.Errorf("%s output differs from named-argument output", tc.name)
		}
	}

	cmdNamed, err := p.Generate("LaravelRCE19", &gadget.Request{Cmd: "id"})
	if err != nil {
		t.Fatalf("named command Generate: %v", err)
	}
	cmdPos, err := p.Generate("LaravelRCE19", &gadget.Request{Args: []string{"id"}})
	if err != nil {
		t.Fatalf("positional command Generate: %v", err)
	}
	if !bytes.Equal(cmdNamed, cmdPos) {
		t.Error("positional command output differs from named command output")
	}

	remoteNamed, err := p.Generate("Magento2FD1", &gadget.Request{RemotePath: "/tmp/a"})
	if err != nil {
		t.Fatalf("named remote-path Generate: %v", err)
	}
	remotePos, err := p.Generate("Magento2FD1", &gadget.Request{Args: []string{"/tmp/a"}})
	if err != nil {
		t.Fatalf("positional remote-path Generate: %v", err)
	}
	if !bytes.Equal(remoteNamed, remotePos) {
		t.Error("positional remote-path output differs from named remote-path output")
	}

	fwNamed, err := p.Generate("MonologFW1", &gadget.Request{
		RemotePath: "/tmp/fw", Data: []byte("data"), Timestamp: 1700000000,
	})
	if err != nil {
		t.Fatalf("named FW1 Generate: %v", err)
	}
	fwPos, err := p.Generate("MonologFW1", &gadget.Request{
		Args: []string{"/tmp/fw", "data", "1700000000"},
	})
	if err != nil {
		t.Fatalf("positional FW1 Generate: %v", err)
	}
	if !bytes.Equal(fwNamed, fwPos) {
		t.Error("positional FW1 output differs from named FW1 output")
	}
}

func TestProviderZeroParamChain(t *testing.T) {
	p := NewProvider()
	got, err := p.Generate("GuzzleINFO1", nil)
	if err != nil {
		t.Fatalf("Generate(GuzzleINFO1, nil) error: %v", err)
	}
	if err := validatePHP(got); err != nil {
		t.Fatalf("GuzzleINFO1 invalid payload: %v", err)
	}
	for _, alias := range []string{"Guzzle/INFO1", "guzzle_info1", "guzzle.info1"} {
		if _, err := p.Generate(alias, &gadget.Request{}); err != nil {
			t.Errorf("Generate(%q) error: %v", alias, err)
		}
	}
}

func TestProviderErrors(t *testing.T) {
	p := NewProvider()

	if _, err := p.Generate("NoSuchChain", &gadget.Request{}); err == nil {
		t.Fatal("unknown chain did not return an error")
	} else if !strings.Contains(err.Error(), "unknown gadget chain") || !strings.Contains(err.Error(), "56") {
		t.Errorf("unknown chain error is not informative: %v", err)
	}

	if _, err := p.Generate("LaravelRCE1", &gadget.Request{}); err == nil {
		t.Fatal("missing parameters did not return an error")
	} else {
		msg := err.Error()
		for _, want := range []string{"function", "parameter", "expected parameters", "required"} {
			if !strings.Contains(msg, want) {
				t.Errorf("missing-parameter error %q does not mention %q", msg, want)
			}
		}
	}

	if _, err := p.Generate("LaravelRCE1", &gadget.Request{Func: "system"}); err == nil {
		t.Fatal("missing parameter did not return an error")
	} else if !strings.Contains(err.Error(), "parameter") {
		t.Errorf("missing parameter error is not informative: %v", err)
	}

	if _, err := p.Generate("SymfonyRCE14", &gadget.Request{
		Args: []string{"system", "id", "not-a-timestamp"},
	}); err == nil {
		t.Fatal("invalid timestamp argument did not return an error")
	} else if !strings.Contains(err.Error(), "Unix timestamp") {
		t.Errorf("invalid timestamp error is not informative: %v", err)
	}

	if _, ok := p.Get("NoSuchChain"); ok {
		t.Fatal("Get(unknown) returned ok")
	}
}

func TestProviderParamKinds(t *testing.T) {
	p := NewProvider()
	cases := []struct {
		chain    string
		expected map[string]gadget.ParamKind
		required map[string]bool
	}{
		{
			chain:    "LaravelRCE1",
			expected: map[string]gadget.ParamKind{paramFunction: gadget.ParamString, paramParameter: gadget.ParamString},
			required: map[string]bool{paramFunction: true, paramParameter: true},
		},
		{
			chain:    "MonologFW1",
			expected: map[string]gadget.ParamKind{paramRemotePath: gadget.ParamString, paramData: gadget.ParamBytes, paramTimestamp: gadget.ParamInt64},
			required: map[string]bool{paramRemotePath: true, paramData: true, paramTimestamp: false},
		},
		{
			chain:    "SymfonyRCE14",
			expected: map[string]gadget.ParamKind{paramFunction: gadget.ParamString, paramParameter: gadget.ParamString, paramTimestamp: gadget.ParamInt64},
			required: map[string]bool{paramFunction: true, paramParameter: true, paramTimestamp: false},
		},
		{
			chain:    "GuzzleINFO1",
			expected: map[string]gadget.ParamKind{},
			required: map[string]bool{},
		},
	}
	for _, tc := range cases {
		spec, ok := p.Get(tc.chain)
		if !ok {
			t.Fatalf("Get(%s) failed", tc.chain)
		}
		if len(spec.Params) != len(tc.expected) {
			t.Errorf("%s has %d params, want %d", tc.chain, len(spec.Params), len(tc.expected))
			continue
		}
		for _, ps := range spec.Params {
			kind, ok := tc.expected[ps.Name]
			if !ok {
				t.Errorf("%s has unexpected param %q", tc.chain, ps.Name)
				continue
			}
			if ps.Kind != kind {
				t.Errorf("%s param %s kind = %s, want %s", tc.chain, ps.Name, ps.Kind, kind)
			}
			if ps.Required != tc.required[ps.Name] {
				t.Errorf("%s param %s required = %v, want %v", tc.chain, ps.Name, ps.Required, tc.required[ps.Name])
			}
		}
	}
}

// validatePHP parses a complete PHP serialized stream, enforcing the
// declared byte lengths and object/array counts. It rejects trailing
// bytes and unsupported tokens.
func validatePHP(data []byte) error {
	end, err := parsePHPValue(data, 0, 0)
	if err != nil {
		return err
	}
	if end != len(data) {
		return fmt.Errorf("trailing %d byte(s) after token ending at %d", len(data)-end, end)
	}
	return nil
}

func parsePHPValue(b []byte, i, depth int) (int, error) {
	if depth > 100 {
		return 0, fmt.Errorf("nesting too deep at offset %d", i)
	}
	if i >= len(b) {
		return 0, fmt.Errorf("unexpected end of input at offset %d", i)
	}

	switch b[i] {
	case 'N':
		if !bytes.HasPrefix(b[i:], []byte("N;")) {
			return 0, fmt.Errorf("invalid null token at offset %d", i)
		}
		return i + 2, nil
	case 'b':
		val, next, err := readUntil(b, i+2, ';')
		if err != nil {
			return 0, fmt.Errorf("bool at offset %d: %w", i, err)
		}
		if val != "0" && val != "1" {
			return 0, fmt.Errorf("invalid bool %q at offset %d", val, i)
		}
		return next, nil
	case 'i':
		val, next, err := readUntil(b, i+2, ';')
		if err != nil {
			return 0, fmt.Errorf("int at offset %d: %w", i, err)
		}
		if _, err := strconv.ParseInt(val, 10, 64); err != nil {
			return 0, fmt.Errorf("invalid int %q at offset %d: %w", val, i, err)
		}
		return next, nil
	case 'd':
		val, next, err := readUntil(b, i+2, ';')
		if err != nil {
			return 0, fmt.Errorf("float at offset %d: %w", i, err)
		}
		if _, err := strconv.ParseFloat(val, 64); err != nil {
			return 0, fmt.Errorf("invalid float %q at offset %d: %w", val, i, err)
		}
		return next, nil
	case 's', 'E':
		return parsePHPString(b, i, 2)
	case 'r', 'R':
		if i+1 >= len(b) || b[i+1] != ':' {
			return 0, fmt.Errorf("invalid reference token at offset %d", i)
		}
		val, next, err := readUntil(b, i+2, ';')
		if err != nil {
			return 0, fmt.Errorf("reference at offset %d: %w", i, err)
		}
		if _, err := strconv.Atoi(val); err != nil {
			return 0, fmt.Errorf("invalid reference index %q at offset %d", val, i)
		}
		return next, nil
	case 'a':
		count, next, err := readIntUntil(b, i+2, ':')
		if err != nil {
			return 0, fmt.Errorf("array at offset %d: %w", i, err)
		}
		if count < 0 {
			return 0, fmt.Errorf("negative array count at offset %d", i)
		}
		if next >= len(b) || b[next] != '{' {
			return 0, fmt.Errorf("array at offset %d: missing '{'", i)
		}
		pos := next + 1
		for n := 0; n < count; n++ {
			pos, err = parsePHPValue(b, pos, depth+1)
			if err != nil {
				return 0, err
			}
			pos, err = parsePHPValue(b, pos, depth+1)
			if err != nil {
				return 0, err
			}
		}
		if pos >= len(b) || b[pos] != '}' {
			return 0, fmt.Errorf("array at offset %d: missing '}'", i)
		}
		return pos + 1, nil
	case 'O':
		classLen, next, err := readIntUntil(b, i+2, ':')
		if err != nil {
			return 0, fmt.Errorf("object at offset %d: %w", i, err)
		}
		class, pos, err := readLengthPrefixedQuoted(b, next, classLen)
		if err != nil {
			return 0, fmt.Errorf("object class at offset %d: %w", i, err)
		}
		if class == "" {
			return 0, fmt.Errorf("empty object class at offset %d", i)
		}
		propCount, next, err := readIntUntil(b, pos+2, ':')
		if err != nil {
			return 0, fmt.Errorf("object property count at offset %d: %w", i, err)
		}
		if propCount < 0 {
			return 0, fmt.Errorf("negative property count at offset %d", i)
		}
		if next >= len(b) || b[next] != '{' {
			return 0, fmt.Errorf("object at offset %d: missing '{'", i)
		}
		pos = next + 1
		for n := 0; n < propCount; n++ {
			pos, err = parsePHPValue(b, pos, depth+1)
			if err != nil {
				return 0, err
			}
			pos, err = parsePHPValue(b, pos, depth+1)
			if err != nil {
				return 0, err
			}
		}
		if pos >= len(b) || b[pos] != '}' {
			return 0, fmt.Errorf("object at offset %d: missing '}'", i)
		}
		return pos + 1, nil
	case 'C':
		classLen, next, err := readIntUntil(b, i+2, ':')
		if err != nil {
			return 0, fmt.Errorf("custom object at offset %d: %w", i, err)
		}
		class, pos, err := readLengthPrefixedQuoted(b, next, classLen)
		if err != nil {
			return 0, fmt.Errorf("custom object class at offset %d: %w", i, err)
		}
		if class == "" {
			return 0, fmt.Errorf("empty custom object class at offset %d", i)
		}
		payloadLen, next, err := readIntUntil(b, pos+2, ':')
		if err != nil {
			return 0, fmt.Errorf("custom object payload length at offset %d: %w", i, err)
		}
		if next >= len(b) || b[next] != '{' {
			return 0, fmt.Errorf("custom object at offset %d: missing '{'", i)
		}
		start := next + 1
		if payloadLen < 0 || start+payloadLen >= len(b) {
			return 0, fmt.Errorf("custom object payload overruns input at offset %d", i)
		}
		if b[start+payloadLen] != '}' {
			return 0, fmt.Errorf("custom object at offset %d: missing '}'", i)
		}
		return start + payloadLen + 1, nil
	default:
		return 0, fmt.Errorf("unsupported token %q at offset %d", b[i], i)
	}
}

func parsePHPString(b []byte, i, prefixLen int) (int, error) {
	length, next, err := readIntUntil(b, i+prefixLen, ':')
	if err != nil {
		return 0, fmt.Errorf("string at offset %d: %w", i, err)
	}
	if next >= len(b) || b[next] != '"' {
		return 0, fmt.Errorf("string at offset %d: missing opening quote", i)
	}
	start := next + 1
	if length < 0 || start+length+1 >= len(b) {
		return 0, fmt.Errorf("string at offset %d: length %d overruns input", i, length)
	}
	if b[start+length] != '"' || b[start+length+1] != ';' {
		return 0, fmt.Errorf("string at offset %d: length %d does not match closing quote/semicolon", i, length)
	}
	return start + length + 2, nil
}

func readLengthPrefixedQuoted(b []byte, quotePos, length int) (string, int, error) {
	if quotePos >= len(b) || b[quotePos] != '"' {
		return "", 0, fmt.Errorf("missing opening quote at offset %d", quotePos)
	}
	start := quotePos + 1
	if length < 0 || start+length >= len(b) {
		return "", 0, fmt.Errorf("length %d overruns input at offset %d", length, quotePos)
	}
	if b[start+length] != '"' {
		return "", 0, fmt.Errorf("length %d does not match closing quote at offset %d", length, quotePos)
	}
	return string(b[start : start+length]), start + length, nil
}

func readIntUntil(b []byte, start int, delim byte) (int, int, error) {
	s, next, err := readUntil(b, start, delim)
	if err != nil {
		return 0, 0, err
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid integer %q: %w", s, err)
	}
	return n, next, nil
}

func readUntil(b []byte, start int, delim byte) (string, int, error) {
	if start > len(b) {
		return "", 0, fmt.Errorf("start %d beyond input length %d", start, len(b))
	}
	idx := bytes.IndexByte(b[start:], delim)
	if idx < 0 {
		return "", 0, fmt.Errorf("missing %q at/after offset %d", delim, start)
	}
	return string(b[start : start+idx]), start + idx + 1, nil
}

func TestProviderListGetDeepCopy(t *testing.T) {
	p := NewProvider()

	specs := p.List()
	if len(specs) == 0 || len(specs[0].Params) == 0 {
		t.Fatal("provider returned no specs/params")
	}
	specs[0].Params[0].Name = "MUTATED"
	specs[0].Aliases = append(specs[0].Aliases, "MUTATED")

	got, ok := p.Get(specs[0].Name)
	if !ok {
		t.Fatalf("Get(%q) failed", specs[0].Name)
	}
	if got.Params[0].Name == "MUTATED" {
		t.Fatal("List returned slices share provider state")
	}

	got.Params[0].Name = "MUTATED"
	again, _ := p.Get(got.Name)
	if again.Params[0].Name == "MUTATED" {
		t.Fatal("Get returned slices share provider state")
	}
}
