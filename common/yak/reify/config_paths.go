package reify

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/xref"
)

// ConfigPath is one configuration file the binary reads. Rank is the order of
// the first code reference, which is not a proof of precedence: the binary may
// compare the sources in any order. Env lists the environment variables the
// same function reads; a variable that overrides a file is the practical
// precedence evidence.
type ConfigPath struct {
	Rank         int      `json:"rank"`
	Path         string   `json:"path"`
	Address      uint64   `json:"address"`
	Section      string   `json:"section,omitempty"`
	Function     uint64   `json:"function,omitempty"`
	FunctionName string   `json:"function_name,omitempty"`
	Env          []string `json:"env,omitempty"`
	References   int      `json:"references"`
	// Scope describes the path shape: system for a fixed absolute path,
	// user for a home path, runtime for a path composed at run time, and
	// local for a relative path.
	Scope string `json:"scope,omitempty"`
	// Template marks a path with a printf directive, such as a per-user
	// directory the binary formats at run time.
	Template bool `json:"template,omitempty"`
}

// configExtensions are the suffixes that make a string a configuration file.
var configExtensions = map[string]bool{
	".conf": true, ".cfg": true, ".cnf": true, ".config": true, ".ini": true,
	".toml": true, ".yaml": true, ".yml": true, ".json": true, ".rc": true,
	".properties": true, ".env": true,
}

// sourceCodeExtensions excludes compiler __FILE__ and build-tree source paths
// whose filename happens to contain "config" (e.g. log_producer_config.c).
var sourceCodeExtensions = map[string]bool{
	".c": true, ".cc": true, ".cpp": true, ".cxx": true, ".c++": true,
	".h": true, ".hh": true, ".hpp": true, ".hxx": true, ".h++": true,
	".m": true, ".mm": true, ".s": true, ".asm": true,
	".go": true, ".rs": true, ".py": true, ".java": true, ".kt": true,
	".js": true, ".jsx": true, ".ts": true, ".tsx": true, ".mjs": true, ".cjs": true,
	".cs": true, ".rb": true, ".php": true, ".swift": true, ".scala": true,
	".o": true, ".obj": true, ".a": true, ".so": true, ".dll": true, ".dylib": true,
}

// ConfigPaths lists the configuration files a binary references and the
// environment variables the reading function checks.
func ConfigPaths(ctx context.Context, artifact *core.Artifact) ([]ConfigPath, error) {
	if artifact == nil {
		return nil, fmt.Errorf("config paths: nil artifact")
	}
	if artifact.Image == nil || artifact.Reader == nil {
		return nil, fmt.Errorf("config paths: no image")
	}
	stringsFound := StringsFromArtifact(artifact, StringOptions{MinLen: 4})
	if len(stringsFound) == 0 {
		return nil, nil
	}
	var candidates []StringInfo
	var targets []uint64
	for _, found := range stringsFound {
		if !found.Mapped || found.Address == 0 || !isConfigPath(found.Value) {
			continue
		}
		candidates = append(candidates, found)
		targets = append(targets, found.Address)
	}
	if len(targets) == 0 {
		return nil, nil
	}
	// Scan only the candidate addresses: a whole-image reference scan is
	// bounded by MaxRefs and can stop before the table reaches a later address.
	scan, err := xref.Scan(ctx, artifact, xref.Options{Targets: targets, Discover: true})
	if err != nil {
		return nil, err
	}
	references := make(map[uint64][]xref.Ref, len(scan.Refs))
	byFunction := make(map[uint64]map[uint64]bool)
	for _, ref := range scan.Refs {
		references[ref.To] = append(references[ref.To], ref)
		if ref.FuncAddress == 0 {
			continue
		}
		if byFunction[ref.FuncAddress] == nil {
			byFunction[ref.FuncAddress] = make(map[uint64]bool)
		}
		byFunction[ref.FuncAddress][ref.To] = true
	}
	byAddress := make(map[uint64]StringInfo, len(stringsFound))
	for _, found := range stringsFound {
		byAddress[found.Address] = found
	}
	type ranked struct {
		entry ConfigPath
		first uint64
	}
	var collected []ranked
	seen := make(map[string]bool)
	for _, found := range candidates {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		refs := codeReferences(artifact, references[found.Address])
		if len(refs) == 0 {
			continue
		}
		first := refs[0]
		key := fmt.Sprintf("%x:%s", first.FuncAddress, found.Value)
		if seen[key] {
			continue
		}
		seen[key] = true
		entry := ConfigPath{
			Path: found.Value, Address: found.Address, Section: found.Section,
			Function: first.FuncAddress, FunctionName: first.FuncName, References: len(refs),
			Template: strings.Contains(found.Value, "%"), Scope: configScope(found.Value),
		}
		if entry.FunctionName == "" && entry.Function != 0 {
			entry.FunctionName = fmt.Sprintf("sub_0x%x", entry.Function)
		}
		entry.Env = functionEnvNames(ctx, artifact, entry.FunctionName, byFunction[entry.Function], byAddress)
		collected = append(collected, ranked{entry: entry, first: first.From})
	}
	sort.SliceStable(collected, func(i, j int) bool {
		if collected[i].first == collected[j].first {
			return collected[i].entry.Address < collected[j].entry.Address
		}
		return collected[i].first < collected[j].first
	})
	result := make([]ConfigPath, 0, len(collected))
	for index, item := range collected {
		entry := item.entry
		entry.Rank = index + 1
		result = append(result, entry)
	}
	return result, nil
}

// codeReferences keeps the references that start in an executable region,
// sorted by address, so the first one names the function that reads the file.
func codeReferences(artifact *core.Artifact, refs []xref.Ref) []xref.Ref {
	kept := make([]xref.Ref, 0, len(refs))
	for _, ref := range refs {
		if ref.From == 0 {
			continue
		}
		if _, err := artifact.ExecutableRegionAt(ref.From, 1); err != nil {
			continue
		}
		kept = append(kept, ref)
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].From < kept[j].From })
	return kept
}

// configScope classifies the path shape. It does not claim precedence.
func configScope(value string) string {
	switch {
	case strings.HasPrefix(value, "~") || strings.HasPrefix(value, "$HOME") ||
		strings.HasPrefix(value, "$XDG") || strings.Contains(value, "${HOME}"):
		return "user"
	case strings.HasPrefix(value, "%"):
		return "runtime"
	case strings.HasPrefix(value, "/etc/") || strings.HasPrefix(value, "/usr/") ||
		strings.HasPrefix(value, "/var/") || strings.HasPrefix(value, "/lib/"):
		return "system"
	case strings.HasPrefix(value, "/"):
		return "absolute"
	}
	return "local"
}

// isConfigPath accepts a file path with a configuration suffix and rejects a
// bare variable name, a format directive or a message.
func isConfigPath(value string) bool {
	if len(value) < 5 || len(value) > 256 {
		return false
	}
	if strings.ContainsAny(value, " \t\n=,;:()<>|*?\"") {
		return false
	}
	// A path composed at run time keeps a directive at the front, such as the
	// "%s/config" a program appends to XDG_CONFIG_HOME.
	if !strings.HasPrefix(value, "/") && !strings.HasPrefix(value, "~") &&
		!strings.HasPrefix(value, ".") && !strings.HasPrefix(value, "$") &&
		!strings.HasPrefix(value, "%") {
		return false
	}
	lower := strings.ToLower(value)
	if extension := path.Ext(lower); extension != "" {
		if configExtensions[extension] {
			return true
		}
		if sourceCodeExtensions[extension] {
			return false
		}
	}
	base := path.Base(lower)
	if base == "config" || base == "conf" {
		return true
	}
	return strings.HasSuffix(base, "rc") || strings.Contains(base, "config")
}

// functionEnvNames returns the environment variables the function reads. A
// getenv call supplies the name directly; when the call goes through the GOT
// the name is recovered from an upper-case constant the function references.
func functionEnvNames(ctx context.Context, artifact *core.Artifact, functionName string, targets map[uint64]bool, byAddress map[uint64]StringInfo) []string {
	if functionName == "" {
		return nil
	}
	seen := make(map[string]bool)
	var names []string
	collect := func(name string) {
		if name == "" || seen[name] || !isEnvName(name) {
			return
		}
		seen[name] = true
		names = append(names, name)
	}
	functions, registers, err := lowIRFunctions(ctx, artifact, []string{functionName})
	if err == nil && len(functions) > 0 && len(registers.Arguments) > 0 {
		index := indexLowIRWithArtifact(artifact, registers, functions[0])
		for _, block := range functions[0].Blocks {
			for position, instruction := range block.Instructions {
				if instruction.Kind != core.OpCall || len(instruction.Operands) == 0 {
					continue
				}
				_, callee, ok := directCallTarget(artifact, instruction)
				if !ok || !strings.Contains(callee, "getenv") {
					continue
				}
				value, found := index.registerAt(block.ID, position, registers.Arguments[0], 0)
				if !found {
					continue
				}
				address, found := index.constant(value, 0)
				if !found {
					continue
				}
				if text, isString := artifact.StringAt(address, 128); isString {
					collect(text)
				}
			}
		}
	}
	if len(names) > 0 {
		return names
	}
	for address := range targets {
		found, ok := byAddress[address]
		if !ok || !isEnvName(found.Value) {
			continue
		}
		if !strings.Contains(found.Value, "CONFIG") && !strings.HasPrefix(found.Value, "XDG_") &&
			!strings.HasSuffix(found.Value, "_HOME") && !strings.HasSuffix(found.Value, "_DIR") {
			continue
		}
		collect(found.Value)
	}
	sort.Strings(names)
	return names
}

// isEnvName accepts an environment variable name: upper case, digits and
// underscores, starting with a letter.
func isEnvName(value string) bool {
	if len(value) < 3 || len(value) > 64 {
		return false
	}
	for index, char := range value {
		if char >= 'A' && char <= 'Z' {
			continue
		}
		if char == '_' || (char >= '0' && char <= '9' && index > 0) {
			continue
		}
		return false
	}
	return true
}
