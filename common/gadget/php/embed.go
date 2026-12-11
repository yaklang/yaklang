//go:generate gzip-embed -cache --source ./static --gz static.xor --xor-key yaklang-gadget-php-v1 --no-embed
package php

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/utils/gzip_embed"
)

// resourceXorKey matches the key passed to gzip-embed in the go:generate
// directive above so the checked-in static.xor can be decoded at runtime.
const resourceXorKey = "yaklang-gadget-php-v1"

//go:embed static.xor
var resourceArchive embed.FS

var resourceFS = func() *gzip_embed.PreprocessingEmbed {
	ins, err := gzip_embed.NewPreprocessingEmbedWithXORKey(&resourceArchive, "static.xor", true, []byte(resourceXorKey))
	if err != nil {
		panic(fmt.Sprintf("init php resources failed: %v", err))
	}
	return ins
}()

func mustResource(name string) string {
	raw, err := resourceFS.ReadFile(path.Join(name))
	if err != nil {
		panic(fmt.Sprintf("read php resource %s failed: %v", name, err))
	}
	return string(raw)
}

var (
	identifierOnce sync.Once
	classIDs       map[string]string
	propertyIDs    map[string]string
	functionIDs    map[string]string
	literalIDs     map[string]string
)

func loadIdentifierTable(name string, dst *map[string]string) {
	if err := json.Unmarshal([]byte(mustResource(name)), dst); err != nil {
		panic(fmt.Sprintf("parse php resource %s failed: %v", name, err))
	}
}

func ensureIdentifiers() {
	identifierOnce.Do(func() {
		loadIdentifierTable("identifiers/classes.json", &classIDs)
		loadIdentifierTable("identifiers/properties.json", &propertyIDs)
		loadIdentifierTable("identifiers/functions.json", &functionIDs)
		loadIdentifierTable("identifiers/literals.json", &literalIDs)
	})
}

// Identifier tables are resolved by the generic assembler through
// resolvePlanIdentifier (see assemble.go); no chain code indexes them directly.

// renderTemplate expands a PHP/code wrapper template without adding any
// escaping or trailing bytes, preserving phpggc-identical output.
func renderTemplate(name, value string) (string, error) {
	raw, err := resourceFS.ReadFile(path.Join("templates", name+".tmpl"))
	if err != nil {
		return "", fmt.Errorf("php: read template %q failed: %w", name, err)
	}
	return strings.NewReplacer("{{code}}", value).Replace(string(raw)), nil
}
