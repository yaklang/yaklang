package fstools

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/yaklang/yaklang/common/ai/aid/aimedia"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

func newReadImageTool() (*aitool.Tool, error) {
	return aitool.New("read_image",
		aitool.WithDescription("Read one local image file for visual inspection. To scan a directory, call find_file with type=f, pattern=* and include-ext, paginate via offset/next_offset, then call read_image for relevant files; in the answer state what was actually inspected plus failed or unchecked items."),
		aitool.WithVerboseName("Read Image"),
		aitool.WithVerboseNameZh("读取图片"),
		aitool.WithKeywords([]string{"image", "picture", "screenshot", "vision", "OCR", "PNG", "JPEG", "WebP", "图片", "识图", "截图"}),
		aitool.WithStringParam("file", aitool.WithParam_Required(true),
			aitool.WithParam_Description("Absolute path to an image file on the engine host.")),
		aitool.WithNoRuntimeCallback(func(ctx context.Context, params aitool.InvokeParams, _, _ io.Writer) (any, error) {
			path := params.GetString("file")
			if !filepath.IsAbs(path) {
				return nil, fmt.Errorf("read_image requires an absolute file path")
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			info, err := os.Stat(path)
			if err != nil {
				return nil, fmt.Errorf("stat image: %w", err)
			}
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("image path is not a regular file: %q", path)
			}
			img, err := aimedia.FromFile(ctx, path)
			if err != nil {
				return nil, fmt.Errorf("read image %q: %w", path, err)
			}
			img.Source.OriginalName = filepath.Base(path)
			return &aitool.MediaResult{
				Result: map[string]any{
					"file": path, "image_id": img.ID, "mime_type": img.MIMEType,
					"width": img.Width, "height": img.Height,
				},
				Images: []*aimedia.Image{img},
			}, nil
		}),
	)
}
