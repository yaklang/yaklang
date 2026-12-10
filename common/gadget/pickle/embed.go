//go:generate gzip-embed -cache --source ./static --gz static.xor --xor-key yaklang-gadget-pickle-v1 --no-embed
package pickle

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"sync"

	"github.com/yaklang/yaklang/common/gadget"
	"github.com/yaklang/yaklang/common/utils/gzip_embed"
)

const resourceXorKey = "yaklang-gadget-pickle-v1"

//go:embed static.xor
var resourceArchive embed.FS

var resourceFS = func() *gzip_embed.PreprocessingEmbed {
	ins, err := gzip_embed.NewPreprocessingEmbedWithXORKey(&resourceArchive, "static.xor", true, []byte(resourceXorKey))
	if err != nil {
		panic(fmt.Sprintf("init pickle resources failed: %v", err))
	}

	return ins
}()

// mustResource reads a JSON resource from the XOR+gzip archive. The
// archive packs ./static without a root prefix, so paths are relative
// to the archive root.
func mustResource(name string) string {
	raw, err := resourceFS.ReadFile(path.Join(".", name))
	if err != nil {
		panic(fmt.Sprintf("read pickle resource %s failed: %v", name, err))
	}

	return string(raw)
}

// gadgetPreset is the GLOBAL module/attr and argument kind for one
// built-in pickle preset. The concrete payload bytes remain in Go.
type gadgetPreset struct {
	Module string `json:"module"`
	Attr   string `json:"attr"`
	Kind   string `json:"kind"`
}

var (
	gadgetPresetsOnce sync.Once
	gadgetPresets     map[string]gadgetPreset
)

// presetKeyAliases maps canonical chain names to shorter gadgets.json
// keys where the resource definition uses one.
var presetKeyAliases = map[string]string{
	gadgetPopen: "popen",
}

// loadGadgetPresets lazily loads static/gadgets.json. Adding or
// changing a built-in GLOBAL no longer requires a Go source edit.
func loadGadgetPresets() map[string]gadgetPreset {
	gadgetPresetsOnce.Do(func() {
		presets := map[string]gadgetPreset{}
		if err := json.Unmarshal([]byte(mustResource("gadgets.json")), &presets); err != nil {
			panic(fmt.Sprintf("unmarshal gadgets.json failed: %v", err))
		}
		for key, preset := range presets {
			if preset.Module == "" || preset.Attr == "" {
				panic(fmt.Sprintf("gadgets.json preset %q is missing module/attr", key))
			}
		}
		gadgetPresets = presets
	})

	return gadgetPresets
}

// presetModuleAttr resolves the GLOBAL module and attribute for key.
func presetModuleAttr(key string) (string, string) {
	if alias, ok := presetKeyAliases[key]; ok {
		key = alias
	}
	preset, ok := loadGadgetPresets()[key]
	if !ok {
		panic(fmt.Sprintf("pickle preset %q is missing from gadgets.json", key))
	}

	return preset.Module, preset.Attr
}

// chainMetadata adds the generator kind to the on-disk chain definition.
// Chain names/aliases/params stay in static/chains.json; Generator is a
// generic operation kind, not a public chain name.
type chainMetadata struct {
	gadget.ChainSpec
	Generator string `json:"generator"`
}

// chainFile mirrors the static/chains.json document. ChainSpec field
// names are matched case-insensitively by encoding/json.
type chainFile struct {
	Chains []chainMetadata `json:"chains"`
}

var (
	providerSpecsOnce sync.Once
	providerMetadata  []chainMetadata
	providerSpecs     []gadget.ChainSpec
)

// loadChainMetadata lazily loads static/chains.json in declaration order.
func loadChainMetadata() []chainMetadata {
	providerSpecsOnce.Do(func() {
		var file chainFile
		if err := json.Unmarshal([]byte(mustResource("chains.json")), &file); err != nil {
			panic(fmt.Sprintf("unmarshal chains.json failed: %v", err))
		}
		if len(file.Chains) == 0 {
			panic("chains.json contains no provider chains")
		}
		providerMetadata = file.Chains
		providerSpecs = make([]gadget.ChainSpec, len(file.Chains))
		for i, meta := range file.Chains {
			providerSpecs[i] = meta.ChainSpec
		}
	})

	return providerMetadata
}

// loadChainSpecs is kept for callers that only need metadata.
func loadChainSpecs() []gadget.ChainSpec {
	loadChainMetadata()
	return providerSpecs
}
