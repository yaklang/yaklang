// Command pack compresses common/utils/shellmeta/meta.json into the gzip asset
// that is embedded in yak. Run it from common/utils/shellmeta:
//
//	go generate ./common/utils/shellmeta
package main

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

const (
	sourceFile = "meta.json"
	assetFile  = "../../../embed/data/mcp_shell_meta.json.gz"
)

func main() {
	raw, err := os.ReadFile(sourceFile)
	if err != nil {
		fail("read %s: %v", sourceFile, err)
	}
	if !json.Valid(raw) {
		fail("%s is not valid JSON", sourceFile)
	}

	file, err := os.Create(assetFile)
	if err != nil {
		fail("create %s: %v", assetFile, err)
	}
	writer, err := gzip.NewWriterLevel(file, gzip.BestCompression)
	if err != nil {
		file.Close()
		fail("create gzip writer: %v", err)
	}
	// Keep the output reproducible so regeneration only changes when the
	// metadata changes.
	writer.Header.ModTime = time.Unix(0, 0)
	writer.Header.OS = 255
	if _, err := writer.Write(raw); err != nil {
		writer.Close()
		file.Close()
		fail("write gzip asset: %v", err)
	}
	if err := writer.Close(); err != nil {
		file.Close()
		fail("close gzip writer: %v", err)
	}
	if err := file.Close(); err != nil {
		fail("close %s: %v", assetFile, err)
	}
	fmt.Printf("wrote %s\n", assetFile)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
