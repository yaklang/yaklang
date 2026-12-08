package yso

import (
	"fmt"
	"testing"

	"github.com/yaklang/javajive/classparser"
	"github.com/yaklang/yaklang/common/utils"
)

// TestGetConfig assert config is valid, test load serialized payload and class payload
func TestGetConfig(t *testing.T) {
	for name, classInfo := range YsoConfigInstance.Classes {
		classIns, err := javaclassparser.Parse(classInfo.Template)
		if err != nil {
			t.Fatal(utils.Errorf("parse class %s failed: %s", name, err))
		}
		for _, param := range classInfo.Params {
			constant := classIns.FindConstStringFromPool(fmt.Sprintf("{{%s}}", param.Name))
			if constant == nil {
				t.Fatalf("param %s not found in class %s", param.Name, name)
			}
		}
	}
	for name, gadgetInfo := range YsoConfigInstance.Gadgets {
		if len(gadgetInfo.Template) > 0 {
			if _, err := parseKnownTemplate(gadgetInfo.Template); err != nil {
				t.Fatal(utils.Errorf("parse gadget %s failed: %s", name, err))
			}
		}
		for k, templ := range gadgetInfo.ChainTemplate {
			if len(templ) == 0 {
				continue
			}
			if _, err := parseKnownTemplate(templ); err != nil {
				t.Fatal(utils.Errorf("parse gadget %s/%s failed: %s", name, k, err))
			}
		}
	}
}
