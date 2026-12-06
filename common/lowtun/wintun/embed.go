//go:build windows

package wintun

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"runtime"
)

//go:embed wintun_amd64.dll.gz
var wintunDLLAMD64 []byte

//go:embed wintun_arm64.dll.gz
var wintunDLLARM64 []byte

// GetWintunDLLData returns the decompressed Wintun DLL. Callers load it lazily;
// keeping decompression here (instead of in a package initializer) avoids
// touching the embedded payload at process startup.
func GetWintunDLLData() []byte {
	var compressed []byte
	switch runtime.GOARCH {
	case "arm64":
		compressed = wintunDLLARM64
	default:
		compressed = wintunDLLAMD64
	}
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil
	}
	return data
}
