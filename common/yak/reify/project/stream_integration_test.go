package project

import (
	"bytes"
	"context"
	"os"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
)

func TestProjectReadPayloadRangeExported(t *testing.T) {
	project := newTestProject(t)
	content := bytes.Repeat([]byte("0123456789abcdef"), 40_000) // 640 KiB, crosses chunks

	project.writeMu.Lock()
	tx, err := project.write.Begin()
	if err != nil {
		project.writeMu.Unlock()
		t.Fatalf("begin: %v", err)
	}
	digest, err := putPayload(context.Background(), tx, content)
	if err != nil {
		_ = tx.Rollback()
		project.writeMu.Unlock()
		t.Fatalf("put payload: %v", err)
	}
	if err := tx.Commit(); err != nil {
		project.writeMu.Unlock()
		t.Fatalf("commit: %v", err)
	}
	project.writeMu.Unlock()

	size, err := project.PayloadSize(context.Background(), digest)
	if err != nil || size != int64(len(content)) {
		t.Fatalf("payload size = %d, %v; want %d", size, err, len(content))
	}
	got, total, eof, err := project.ReadPayloadRange(context.Background(), digest, 0, 32)
	if err != nil {
		t.Fatalf("read range: %v", err)
	}
	if total != int64(len(content)) || eof {
		t.Fatalf("total = %d, eof = %v; want %d, false", total, eof, len(content))
	}
	if !bytes.Equal(got, content[:32]) {
		t.Fatalf("range bytes differ: %q", got)
	}
	tailOffset := int64(len(content) - 4)
	tail, _, eof, err := project.ReadPayloadRange(context.Background(), digest, tailOffset, 16)
	if err != nil || !eof || !bytes.Equal(tail, content[tailOffset:]) {
		t.Fatalf("tail = %q, eof = %v, err = %v", tail, eof, err)
	}
}

func TestProjectReusesSourceArtifact(t *testing.T) {
	project := newTestProject(t)
	first, err := project.sourceArtifact(context.Background())
	if err != nil {
		t.Fatalf("first artifact: %v", err)
	}
	second, err := project.sourceArtifact(context.Background())
	if err != nil {
		t.Fatalf("second artifact: %v", err)
	}
	if first != second {
		t.Fatal("source artifact was reopened for the same size/mtime")
	}
}

func TestProjectLiftStreamWithoutDatabase(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("executable: %v", err)
	}
	var out bytes.Buffer
	result, err := LiftStream(context.Background(), executable, &out,
		reify.WithMode(reify.ModeASM), reify.WithBatchSize(8))
	if err != nil {
		t.Fatalf("lift stream: %v", err)
	}
	if result == nil || out.Len() == 0 {
		t.Fatalf("empty stream result: %+v", result)
	}
}
