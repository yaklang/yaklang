package yso

import (
	"fmt"
	"github.com/yaklang/javajive/classparser"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yserx"
	"testing"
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
		// C3P0 系列的 writeObject 数据里带 TC_BLOCKDATA，yserx 暂不支持对象级解析，
		// 生成时走 common/yso/raw_template.go 的字节级替换路径，因此跳过这里的一致性校验。
		switch string(name) {
		case "C3P0", "C3P0_LowVer":
			continue
		}
		if gadgetInfo.IsTemplateImpl {
			_, err := yserx.ParseJavaSerialized(gadgetInfo.Template)
			if err != nil {
				t.Fatal(utils.Errorf("parse class %s failed: %s", name, err))
			}
		} else {
			for k, templ := range gadgetInfo.ChainTemplate {
				if len(templ) == 0 {
					continue
				}
				_, err := yserx.ParseJavaSerialized(templ)
				if err != nil {
					t.Fatal(utils.Errorf("parse class %s failed: %s", k, err))
				}
			}
		}
	}
}
