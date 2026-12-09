//go:generate gzip-embed -cache --source ./static --gz static.tar.gz --xor-key yaklang-gadget-php-v1 --no-embed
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
// directive above so the checked-in static.tar.gz can be decoded at runtime.
const resourceXorKey = "yaklang-gadget-php-v1"

//go:embed static.tar.gz
var resourceArchive embed.FS

var resourceFS = func() *gzip_embed.PreprocessingEmbed {
	ins, err := gzip_embed.NewPreprocessingEmbedWithXORKey(&resourceArchive, "static.tar.gz", true, []byte(resourceXorKey))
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

func lookupIdentifier(table map[string]string, kind, key string) string {
	value, ok := table[key]
	if !ok {
		panic(fmt.Sprintf("php %s identifier %q is missing from static resources", kind, key))
	}
	return value
}

// phpClass resolves a semantic class key to the fully-qualified class name
// written into the serialized payload.
func phpClass(key string) string {
	ensureIdentifiers()
	return lookupIdentifier(classIDs, "class", key)
}

// phpProp resolves a semantic property or string-key identifier.
func phpProp(key string) string {
	ensureIdentifiers()
	return lookupIdentifier(propertyIDs, "property", key)
}

// phpFunc resolves a hardcoded callback, method or function name.
func phpFunc(key string) string {
	ensureIdentifiers()
	return lookupIdentifier(functionIDs, "function", key)
}

// phpLiteral resolves any other fixed payload literal (paths, addresses,
// enum cases, sentinel values).
func phpLiteral(key string) string {
	ensureIdentifiers()
	return lookupIdentifier(literalIDs, "literal", key)
}

// renderTemplate expands a PHP/code wrapper template without adding any
// escaping or trailing bytes, preserving phpggc-identical output.
func renderTemplate(name, value string) string {
	raw := mustResource(path.Join("templates", name+".tmpl"))
	return strings.NewReplacer("{{code}}", value).Replace(raw)
}
