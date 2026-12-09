package project

import (
	"context"
	"testing"
)

func TestLowIRUsesCompactPayload(t *testing.T) {
	project := newTestProject(t)
	fn := pickTestFunction(t, project, "TestLowIRUsesCompactPayload")
	result, err := project.Lift(context.Background(), FunctionUnitID(fn), LiftLowIR)
	if err != nil {
		t.Fatalf("lift: %v", err)
	}
	var (
		artifactID int64
		digest     string
		size       int64
		encoding   string
		legacyRows int
	)
	err = project.read.QueryRow(`SELECT id, payload_sha256, payload_size, payload_encoding, legacy_rows FROM lowir_artifacts WHERE function_id = ?`, fn.ID).
		Scan(&artifactID, &digest, &size, &encoding, &legacyRows)
	if err != nil {
		t.Fatalf("read artifact: %v", err)
	}
	if digest == "" || size <= 0 || encoding != "gob" || legacyRows != 0 {
		t.Fatalf("artifact is not compact: digest=%q size=%d encoding=%q legacy=%d", digest, size, encoding, legacyRows)
	}
	if result.ResultDigest != "sha256:"+digest || result.ResultSize != size {
		t.Fatalf("result digest = %q/%d, payload = %q/%d", result.ResultDigest, result.ResultSize, digest, size)
	}
	var instructionRows int
	if err := project.read.QueryRow(`SELECT COUNT(*) FROM lowir_instructions WHERE artifact_id = ?`, artifactID).Scan(&instructionRows); err != nil {
		t.Fatalf("count instruction rows: %v", err)
	}
	if instructionRows != 0 {
		t.Fatalf("compact artifact still has %d instruction rows", instructionRows)
	}
	view, err := readLowIR(context.Background(), project.read, fn, project.AnalyzerVersion(), LoaderVersion)
	if err != nil {
		t.Fatalf("read compact lowir: %v", err)
	}
	if len(view.Instructions) != result.LowIR.InstructionCount {
		t.Fatalf("decoded instructions = %d, artifact = %d", len(view.Instructions), result.LowIR.InstructionCount)
	}
}
