package service

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// ParseAddressInputs parses address strings from --address/--addresses and an
// optional address file. Entries may be comma-separated and a leading @ names
// an address file. The CLI and MCP share this parser so batch address syntax
// stays identical.
func ParseAddressInputs(primary, extra, file string, readFile func(string) ([]byte, error)) ([]uint64, error) {
	if readFile == nil {
		readFile = os.ReadFile
	}
	raw := make([]string, 0)
	for _, field := range []string{primary, extra} {
		for _, part := range strings.Split(field, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if strings.HasPrefix(part, "@") {
				data, err := readFile(strings.TrimPrefix(part, "@"))
				if err != nil {
					return nil, fmt.Errorf("read address file %q: %w", part, err)
				}
				raw = append(raw, addressLines(string(data))...)
				continue
			}
			raw = append(raw, part)
		}
	}
	if strings.TrimSpace(file) != "" {
		data, err := readFile(file)
		if err != nil {
			return nil, fmt.Errorf("read --addrs-file %q: %w", file, err)
		}
		raw = append(raw, addressLines(string(data))...)
	}
	if len(raw) == 0 {
		return nil, nil
	}
	result := make([]uint64, 0, len(raw))
	for _, part := range raw {
		value, err := strconv.ParseUint(part, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid address %q: use a decimal or 0x-prefixed value", part)
		}
		result = append(result, value)
	}
	return result, nil
}

func addressLines(raw string) []string {
	result := make([]string, 0)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if index := strings.IndexAny(line, "#; \t"); index >= 0 {
			line = strings.TrimSpace(line[:index])
		}
		if line != "" {
			result = append(result, line)
		}
	}
	return result
}

// ParseAddressRange parses START:END or START-END (end exclusive).
func ParseAddressRange(value string) (uint64, uint64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, 0, nil
	}
	separator := ":"
	if !strings.Contains(value, ":") {
		separator = "-"
	}
	parts := strings.SplitN(value, separator, 2)
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("range must be START:END or START-END")
	}
	start, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 0, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid range start %q: %w", parts[0], err)
	}
	end, err := strconv.ParseUint(strings.TrimSpace(parts[1]), 0, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid range end %q: %w", parts[1], err)
	}
	if end <= start {
		return 0, 0, fmt.Errorf("range end 0x%x must be greater than start 0x%x", end, start)
	}
	return start, end, nil
}
