package dotnet

import (
	"bytes"
	"testing"

	"github.com/yaklang/yaklang/common/gadget"
)

func TestReadGadget(t *testing.T) {
	data, err := ReadGadget("TextFormattingRunProperties", BinaryFormatter)
	if err != nil {
		t.Fatalf("ReadGadget embedded data: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("ReadGadget returned empty data")
	}

	if _, err := ReadGadget("does-not-exist", BinaryFormatter); err == nil {
		t.Fatal("expected missing gadget error")
	}
}

func TestPlanTextFormattingTemplateEmbedsCommand(t *testing.T) {
	payload, err := NewProvider().Generate("CreateTextFormattingRunProperties", &gadget.Request{
		Program:    "cmd.exe",
		ProgramArg: "/c whoami",
		Formatter:  BinaryFormatter,
	})
	if err != nil {
		t.Fatalf("Generate TextFormattingRunProperties: %v", err)
	}
	if !bytes.Contains(payload, []byte("cmd.exe")) || !bytes.Contains(payload, []byte("/c whoami")) {
		t.Fatal("command was not embedded in the payload")
	}
	if !bytes.Contains(payload, []byte("ObjectDataProvider")) {
		t.Fatal("payload does not look like a TextFormattingRunProperties gadget")
	}
}
