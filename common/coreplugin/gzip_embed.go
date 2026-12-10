//go:build gzip_embed

package coreplugin

import (
	"embed"

	"github.com/yaklang/yaklang/common/utils/resources_monitor"
)

//go:embed base-yak-plugin.xor
var basePlugin embed.FS

func InitEmbedFS() {
	basePluginFS = resources_monitor.NewGzipResourceMonitor(&basePlugin, "base-yak-plugin.xor", "base-yak-plugin")
}

func init() {
	InitEmbedFS()
}
