package dotnet

import (
	"bytes"
	"testing"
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

func TestTextFormattingRunPropertiesBinaryFormatter(t *testing.T) {
	got, err := TextFormattingRunPropertiesBinaryFormatter("cmd.exe /c whoami")
	if err != nil {
		t.Fatalf("TextFormattingRunPropertiesBinaryFormatter: %v", err)
	}
	if !bytes.Contains([]byte(got), []byte("cmd.exe /c whoami")) {
		t.Fatal("command was not embedded in the payload")
	}
	if !bytes.Contains([]byte(got), []byte("mspaint.exe")) && !bytes.Contains([]byte(got), []byte("ObjectDataProvider")) {
		t.Fatal("payload does not look like a TextFormattingRunProperties gadget")
	}
}
