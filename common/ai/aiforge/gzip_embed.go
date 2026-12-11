//go:build gzip_embed

package aiforge

import (
	"embed"

	"github.com/yaklang/yaklang/common/utils/resources_monitor"
)

//go:embed buildinforge.xor
var buildInForge embed.FS

func InitEmbedFS() {
	buildInForgeFS = resources_monitor.NewGzipResourceMonitor(&buildInForge, "buildinforge.xor", "buildinforge")
}

func init() {
	InitEmbedFS()
}
