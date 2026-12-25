package test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCppIfndefKeepsAlternateValues(t *testing.T) {
	progs := compileCppProject(t, map[string]string{
		"choose.cpp": `
int choose() {
    int result = 7;
#ifndef OTHER
    result = 12;
#endif
    return result;
}`,
	})
	fn := funcBySymbol(t, progs[0], "choose")
	phi := findPhi(t, fn, "result")
	require.ElementsMatch(t, []int64{7, 12}, phiEdgeInts(t, fn, phi))
}
