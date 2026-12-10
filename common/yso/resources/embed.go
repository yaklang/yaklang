//go:generate gzip-embed -cache --source ./static --gz static.tar.gz --xor-key yaklang-yso-v1 --no-embed --root-path
package resources

import (
	"embed"
	"sync"

	"github.com/yaklang/yaklang/common/log"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/gzip_embed"
)

// ysoXorKey 用于 XOR 编码嵌入的 static.tar.gz，避免杀软直接解压
// 扫描到 Java class 和序列化 payload（RuntimeExec、TcpReverseShell 等）。
const ysoXorKey = "yaklang-yso-v1"

//go:embed static.tar.gz
var resourceFS embed.FS

// YsoResourceFS 是解压后的 yso 资源文件系统（gadget 模板、class 文件、config.yaml）。
// 它在包初始化时通过 XOR 解码 + gzip 解压 static.tar.gz 得到，源码与二进制中
// 都不存在明文序列化模板和 class 字节码。
var YsoResourceFS fi.FileSystem

var embedFSOnce sync.Once

// InitEmbedFS 初始化 YsoResourceFS。多次调用是安全的（sync.Once），
// 因此在任何可能早于包 init 的调用点都可以放心使用。
func InitEmbedFS() {
	embedFSOnce.Do(func() {
		fsys, err := gzip_embed.NewPreprocessingEmbedWithXORKey(&resourceFS, "static.tar.gz", true, []byte(ysoXorKey))
		if err != nil {
			log.Errorf("init yso embed failed: %v", err)
			YsoResourceFS = gzip_embed.NewEmptyPreprocessingEmbed()
			return
		}
		YsoResourceFS = fsys
	})
}

func init() {
	// 保持旧行为：YsoResourceFS 在包初始化后即可用（如 common/facades）。
	InitEmbedFS()
}
