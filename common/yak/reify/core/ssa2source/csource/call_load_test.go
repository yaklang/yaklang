package csource

import (
	"strings"
	"testing"
)

func TestSingleLoadArgument(t *testing.T) {
	const load = "  0x1001  v2:i32 = load v1 [read_memory]\n"
	const use = "  0x1004  call @consume, v2 [call]\n  0x1005  return\n"
	body := renderCallOrder(t, load+use)
	if !strings.Contains(body, "consume(((uint64_t)((*((int32_t *)(") || strings.Count(body, "produce(") != 1 {
		t.Fatalf("expected a single full register argument:\n%s", body)
	}
	for _, op := range []string{
		"  0x1002  call @observe [call]\n",
		"  0x1002  store v1, v2 [write_memory]\n",
		"  0x1002  v3:i32 = constant 0x1\n  0x1003  store v1, v3 [write_memory]\n",
	} {
		body := renderCallOrder(t, load+op+use)
		if !strings.Contains(body, "consume(v") {
			t.Fatalf("load was moved into a later call:\n%s", body)
		}
	}
}

func TestLoadArgumentWithAnotherArgument(t *testing.T) {
	body := renderCallOrder(t, `  0x1001  v2:i32 = load v1 [read_memory]
  0x1002  v3:i64 = call @observe [call]
  0x1003  v4:i64 = call @consume, v2, v3 [call]
  0x1004  return v4
`)
	first, second := strings.Index(body, "*((int32_t *)("), strings.Index(body, "observe(")
	if first < 0 || second <= first || !strings.Contains(body, "consume(v") {
		t.Fatalf("expected materialized first argument before observer:\n%s", body)
	}
}
