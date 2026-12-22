package yaklib

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFuzzRandomJA3Exports(t *testing.T) {
	_, ok := FuzzExports["randomJA3"]
	assert.True(t, ok, "fuzz.randomJA3 should be exported")
	_, ok = FuzzxExports["randomJA3"]
	assert.True(t, ok, "fuzzx.randomJA3 should be exported")
}
