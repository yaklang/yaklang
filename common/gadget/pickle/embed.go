//go:generate gzip-embed -cache --source ./static --gz static.xor --xor-key yaklang-gadget-pickle-v1 --no-embed
package pickle

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"strings"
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

// chainMetadata adds the declarative plan reference and request bindings to
// the on-disk chain definition. Chain names/aliases/params and the opaque
// plan ID stay in static/chains.json; Go only executes the plan generically.
type chainMetadata struct {
	gadget.ChainSpec
	Plan     string                  `json:"plan"`
	Bindings map[string]paramBinding `json:"bindings"`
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
		doc := loadPlanDocument()
		for i := range file.Chains {
			meta := &file.Chains[i]
			if meta.Plan == "" {
				panic(fmt.Sprintf("chain %q has no plan", meta.Name))
			}
			if _, ok := doc.Plans[meta.Plan]; !ok {
				panic(fmt.Sprintf("chain %q references missing plan %q", meta.Name, meta.Plan))
			}
			for _, param := range meta.Params {
				binding, ok := meta.Bindings[param.Name]
				if !ok {
					panic(fmt.Sprintf("chain %q parameter %q has no binding", meta.Name, param.Name))
				}
				if binding.Multi {
					if binding.Field != "" && !strings.EqualFold(binding.Field, "args") {
						panic(fmt.Sprintf("chain %q parameter %q multi binding field %q is not Args", meta.Name, param.Name, binding.Field))
					}
					continue
				}
				if binding.Field != "" {
					if _, ok := requestStringFields[strings.ToLower(binding.Field)]; !ok {
						panic(fmt.Sprintf("chain %q parameter %q binding field %q is unknown", meta.Name, param.Name, binding.Field))
					}
					continue
				}
				if binding.ArgIndex == nil {
					panic(fmt.Sprintf("chain %q parameter %q binding has no source", meta.Name, param.Name))
				}
			}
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
