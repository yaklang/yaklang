package test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
)

func runSemanticProgram(t *testing.T, binary string) (string, int) {
	t.Helper()
	cmd := exec.Command(binary)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.String(), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return stdout.String(), exitErr.ExitCode()
	}
	t.Fatalf("run %s: %v\nstderr:\n%s", binary, err, stderr.String())
	return "", -1
}

func TestReadableSemanticExecution(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}
	const (
		pointerStores = `#include <stdint.h>
#include <stdio.h>

static uint32_t g_counter;

__attribute__((noinline)) static void store_values(uint8_t *b, int32_t *w, int64_t *d, int32_t v) {
    *b = (uint8_t)(v & 0xff);
    *w = v * 3 + 1;
    *d = (int64_t)v * 1000000007LL - 5;
    g_counter++;
}

int main(void) {
    uint8_t b = 0;
    int32_t w = 0;
    int64_t d = 0;
    for (int i = 0; i < 5; i++) {
        store_values(&b, &w, &d, i + 10);
    }
    printf("%u %d %lld %u\n", (unsigned)b, w, (long long)d, g_counter);
    return 0;
}
`
		stackStructCopy = `#include <stdint.h>
#include <stdio.h>

typedef struct {
    uint32_t a;
    uint32_t b;
    uint32_t c;
    uint32_t d;
} Four;

__attribute__((noinline)) static uint32_t consume_four(const Four *p) {
    return p->a * 3 + p->b * 5 + p->c * 7 + p->d * 11;
}

int main(void) {
    Four src = {1, 2, 3, 4};
    uint32_t total = 0;
    for (int i = 0; i < 4; i++) {
        Four dst = src;
        dst.a += (uint32_t)i;
        dst.c ^= dst.b << 1;
        total += consume_four(&dst);
        src.b += dst.d;
        printf("%u %u %u %u %u\n", dst.a, dst.b, dst.c, dst.d, total);
    }
    return 0;
}
`
		checksumBranch = `#include <stdint.h>
#include <stdio.h>

__attribute__((noinline)) static uint32_t derive(uint8_t *out, const uint8_t *key, int n) {
    uint8_t s[16];
    uint8_t t = 0;
    uint32_t sum = 0;
    for (int i = 0; i < 16; i++) {
        s[i] = (uint8_t)i;
    }
    for (int i = 0; i < n; i++) {
        t = (uint8_t)(t + s[i & 15] + key[i & 7]);
        uint8_t tmp = s[i & 15];
        s[i & 15] = s[t & 15];
        s[t & 15] = tmp;
        uint8_t k = (uint8_t)(s[(s[i & 15] + s[t & 15]) & 15] ^ key[(i + (t >> 1)) & 7]);
        out[i] = k;
        sum = (sum * 33u) ^ k;
        if (sum & 1u) {
            out[i] = (uint8_t)(out[i] ^ 0x5au);
        } else {
            out[i] = (uint8_t)(out[i] + 3u);
        }
    }
    return sum;
}

int main(void) {
    uint8_t key[8] = {0x13, 0x37, 0xc0, 0xde, 0x51, 0x9a, 0x2b, 0x77};
    uint8_t out[32] = {0};
    uint32_t sum = derive(out, key, 32);
    printf("%u", sum);
    for (int i = 0; i < 32; i++) {
        printf(" %02x", out[i]);
    }
    printf("\n");
    return 0;
}
`
	)
	cases := []struct {
		name   string
		source string
		file   string
	}{
		{name: "pointer_stores_global_counter", source: pointerStores},
		{name: "stack_struct_copy", source: stackStructCopy},
		{name: "checksum_loop_branches", source: checksumBranch},
		{name: "example_control_flow", file: filepath.Join("examples", "control_flow.c")},
		{name: "example_linked_list", file: filepath.Join("examples", "linked_list.c")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			sourcePath := tc.file
			if tc.source != "" {
				sourcePath = filepath.Join(dir, "original.c")
				if err := os.WriteFile(sourcePath, []byte(tc.source), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			original := filepath.Join(dir, "original")
			build := exec.Command(clang,
				"-O1", "-fno-stack-protector", "-fno-pie", "-no-pie",
				"-o", original, sourcePath)
			if output, err := build.CombinedOutput(); err != nil {
				t.Fatalf("build original: %v\n%s", err, output)
			}
			wantStdout, wantExit := runSemanticProgram(t, original)

			result, err := reify.Lift(context.Background(), original,
				reify.WithMode(reify.ModeSource),
				reify.WithReadableC(),
			)
			if err != nil {
				t.Fatalf("lift: %v", err)
			}
			defer result.Close()
			if strings.TrimSpace(result.Source) == "" {
				t.Fatal("lift produced no C source")
			}
			if strings.Contains(result.Source, "__reify_missing_arg_") {
				t.Fatalf("recovered C has missing argument marker")
			}
			recovered := filepath.Join(dir, "recovered.c")
			if err := os.WriteFile(recovered, []byte(result.Source), 0o644); err != nil {
				t.Fatal(err)
			}
			strict := exec.Command(clang,
				"-std=c11", "-D_GNU_SOURCE", "-fsyntax-only",
				"-Wno-deprecated-non-prototype",
				"-Werror=implicit-function-declaration",
				"-Werror=implicit-int",
				"-Werror=int-conversion",
				"-Werror=incompatible-pointer-types",
				recovered)
			if output, err := strict.CombinedOutput(); err != nil {
				t.Fatalf("strict clang rejects recovered C: %v\n%s", err, output)
			}
			recoveredBinary := filepath.Join(dir, "recovered")
			buildRecovered := exec.Command(clang,
				"-std=c11", "-D_GNU_SOURCE", "-O1",
				"-fno-pie", "-no-pie", "-Wno-deprecated-non-prototype",
				"-o", recoveredBinary, recovered)
			if output, err := buildRecovered.CombinedOutput(); err != nil {
				t.Fatalf("build recovered C: %v\n%s", err, output)
			}
			gotStdout, gotExit := runSemanticProgram(t, recoveredBinary)
			if gotExit != wantExit {
				t.Errorf("exit code differs: got %d, want %d", gotExit, wantExit)
			}
			if gotStdout != wantStdout {
				t.Errorf("stdout differs:\n got: %q\nwant: %q", gotStdout, wantStdout)
			}
		})
	}
}
