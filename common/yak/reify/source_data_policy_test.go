package reify_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify"
)

// Use an image with a known object size and sentinel bytes. Looking only at C
// text would miss a report with extern declarations but no recoverable data.
func TestSourceAutoExternalData(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	for _, size := range []int{64 << 10, (64 << 10) + 1} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			dir := t.TempDir()
			src, bin := filepath.Join(dir, "data.c"), filepath.Join(dir, "data")
			input := fmt.Sprintf(`const unsigned char payload[%d] = {[0] = 42, [%d] = 127};
const void *get_payload(void) { return payload; }
int main(void) { return get_payload() == 0; }
`, size, size-1)
			require.NoError(t, os.WriteFile(src, []byte(input), 0600))
			out, err := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", src, "-o", bin).CombinedOutput()
			require.NoError(t, err, "%s", out)
			lift := func(opts ...reify.Option) *reify.Result {
				r, err := reify.Lift(context.Background(), bin, append([]reify.Option{reify.WithMode(reify.ModeSource), reify.WithFunction("get_payload")}, opts...)...)
				require.NoError(t, err)
				t.Cleanup(func() { _ = r.Close() })
				return r
			}
			auto := lift()
			if size == 64<<10 {
				require.Empty(t, auto.Data, "the threshold itself stays inline")
				require.Contains(t, auto.Source, "static uint8_t __reify_data_")
				return
			}
			require.Len(t, auto.Data, 1)
			blob := auto.Data[0]
			require.Len(t, blob.Bytes, size)
			require.Equal(t, byte(42), blob.Bytes[0])
			require.Equal(t, byte(127), blob.Bytes[size-1])
			require.Contains(t, auto.Source, "extern uint8_t "+blob.Name+"[];")
			require.NotContains(t, auto.Source, "static uint8_t __reify_data_")
			require.Contains(t, auto.Source, "--data external")
			require.False(t, auto.Partial)
			var notices int
			for _, diag := range auto.Diagnostics {
				if diag.Code == "source-data-external" {
					notices++
				}
			}
			require.Equal(t, 1, notices)
			explicitInline := lift(reify.WithInlineData())
			require.Empty(t, explicitInline.Data)
			require.Contains(t, explicitInline.Source, "static uint8_t __reify_data_")
			explicit := lift(reify.WithExternalData())
			require.Equal(t, explicit.Data, auto.Data)
			compact := lift(reify.WithExternalData(), reify.WithCodeOnly())
			require.Empty(t, compact.Data)
			require.NotContains(t, compact.Source, "extern uint8_t __reify_data_")
		})
	}
}
