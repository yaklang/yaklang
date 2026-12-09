//go:generate gzip-embed -cache --source ./static --gz static.tar.gz --xor-key yaklang-gadget-dotnet-v1 --no-embed
package dotnet

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"sync"

	"github.com/yaklang/yaklang/common/utils/gzip_embed"
)

// resourceXorKey obfuscates the embedded archive so plaintext .NET gadget
// class names, templates and binary templates are not visible to static
// scanners. XOR is resource obfuscation, not encryption.
const resourceXorKey = "yaklang-gadget-dotnet-v1"

//go:embed static.tar.gz
var resourceArchive embed.FS

var resourceFS = func() *gzip_embed.PreprocessingEmbed {
	ins, err := gzip_embed.NewPreprocessingEmbedWithXORKey(&resourceArchive, "static.tar.gz", true, []byte(resourceXorKey))
	if err != nil {
		panic(fmt.Sprintf("init dotnet resources failed: %v", err))
	}
	return ins
}()

// readResource reads a file from the decoded static archive. Always use
// path.Join (never filepath.Join): archive names use forward slashes on all
// platforms.
func readResource(name string) ([]byte, error) {
	return resourceFS.ReadFile(path.Join(name))
}

func mustResource(name string) string {
	raw, err := readResource(name)
	if err != nil {
		panic(fmt.Sprintf("read resource %s failed: %v", name, err))
	}
	return string(raw)
}

type resourceTables struct {
	classes     map[string]string
	libraries   map[string]string
	members     map[string]string
	typeFormats map[string]string
	values      map[string]string
	templates   map[string]string
}

var (
	resourceTablesOnce sync.Once
	resources          resourceTables
)

var resourceTemplateNames = []string{
	"dataset_xml_schema.tmpl",
	"dataset_xml_diffgram.tmpl",
	"text_formatting_run_properties.xaml.tmpl",
	"return_message.xml",
}

func mustLoadJSONResource(name string, out any) {
	raw, err := readResource(name)
	if err != nil {
		panic(fmt.Sprintf("read resource %s failed: %v", name, err))
	}
	if err := json.Unmarshal(raw, out); err != nil {
		panic(fmt.Sprintf("parse resource %s failed: %v", name, err))
	}
}

func loadResourceTables() {
	resourceTablesOnce.Do(func() {
		resources.classes = map[string]string{}
		resources.libraries = map[string]string{}
		resources.members = map[string]string{}
		resources.typeFormats = map[string]string{}
		resources.values = map[string]string{}
		resources.templates = map[string]string{}

		mustLoadJSONResource("identifiers/classes.json", &resources.classes)
		mustLoadJSONResource("identifiers/libraries.json", &resources.libraries)
		mustLoadJSONResource("identifiers/members.json", &resources.members)
		mustLoadJSONResource("identifiers/type_formats.json", &resources.typeFormats)
		mustLoadJSONResource("identifiers/values.json", &resources.values)
		for _, name := range resourceTemplateNames {
			resources.templates[name] = mustResource(path.Join("templates", name))
		}
	})
}

func lookupResource(table map[string]string, kind, key string) string {
	loadResourceTables()
	value, ok := table[key]
	if !ok {
		panic(fmt.Sprintf("dotnet: missing %s identifier %q", kind, key))
	}
	return value
}

func lookupClass(key string) string   { return lookupResource(resources.classes, "class", key) }
func lookupLibrary(key string) string { return lookupResource(resources.libraries, "library", key) }
func lookupMember(key string) string  { return lookupResource(resources.members, "member", key) }
func lookupTypeFormat(key string) string {
	return lookupResource(resources.typeFormats, "type format", key)
}
func lookupValue(key string) string     { return lookupResource(resources.values, "value", key) }
func lookupTemplate(name string) string { return lookupResource(resources.templates, "template", name) }

func init() {
	loadResourceTables()

	mscorlibAssembly = lookupLibrary("mscorlib")
	systemDataAssembly = lookupLibrary("system_data")
	delegateEntryClass = lookupClass("delegate_entry_class")
	memberInfoHolderClass = lookupClass("member_info_holder_class")
	serializationFormatClass = lookupClass("serialization_format")
	memberAssemblyName = lookupMember("assembly_name")
	memberClassName = lookupMember("class_name")
	memberValueField = lookupMember("value_field")
	memberTypeField = lookupMember("type")
	jsonTypeField = lookupMember("json_type")
}
