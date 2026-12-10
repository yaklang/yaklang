package yso

import (
	"path"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/log"
	yaml "github.com/yaklang/yaklang/common/openapi/openapiyaml"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yso/resources"
)

type ParamConfig struct {
	Name                           ClassParamType
	NameZh                         string
	Desc                           string
	DefaultValue, TestDefaultValue string
	Type                           string
}
type ClassConfig struct {
	FileName string
	Name     string
	Template []byte
	Desc     string
	Params   []*ParamConfig
}
type GadgetConfig struct {
	Name           string
	IsTemplateImpl bool
	// RawTemplate 为 true 时使用 raw_template.go 的结构化模板生成流程
	// （parseKnownTemplate、对象树值遍历替换、UTF-8 与 u2 编码长度校验），
	// 而不是通用 ParseJavaSerialized 加 ReplaceStringInJavaSerilizable 路径。
	// 字段保留用于 config.yaml 兼容；当前 GWT / Jython 使用该路径。
	RawTemplate bool
	// RandomizeName 指定模板中一个「无意义但会出现在字节流里」的 TC_STRING 值，
	// 生成时替换为等长随机字母（调用方传 name 参数时用指定值）。
	// 典型用途：GWT 的 TemplatesImpl._name，固定值会成为静态特征。
	RandomizeName string
	Template      []byte
	ChainTemplate map[string][]byte
	Desc          string
	ReferenceFun  string
}

type ReflectChainFunctionConfig struct {
	Name string
	Desc string
	Args []*ParamConfig
}
type YsoConfig struct {
	Classes              map[ClassType]*ClassConfig
	Gadgets              map[GadgetType]*GadgetConfig
	ReflectChainFunction map[string]*ReflectChainFunctionConfig
}

var YsoConfigInstance *YsoConfig

func init() {
	resources.InitEmbedFS()
	var err error
	YsoConfigInstance, err = getConfig()
	if err != nil {
		log.Error(err)
	}
}
func getConfig() (*YsoConfig, error) {
	config := &YsoConfig{
		Classes:              map[ClassType]*ClassConfig{},
		Gadgets:              map[GadgetType]*GadgetConfig{},
		ReflectChainFunction: map[string]*ReflectChainFunctionConfig{},
	}
	content, err := resources.YsoResourceFS.ReadFile("static/config.yaml")
	if err != nil {
		return nil, utils.Errorf("read config.yaml failed: %v", err)
	}
	configMap := make(map[string]any)
	err = yaml.Unmarshal(content, &configMap)
	if err != nil {
		return nil, utils.Errorf("unmarshal config.yaml failed: %v", err)
	}
	parseReflectChainFounction := getMapOrEmptyTask([]string{}, configMap, "ReflectChainFunction", func(currentKey []string, dict map[string]any) error {
		for k, value := range dict {
			reflectFunc := &ReflectChainFunctionConfig{Name: k}
			err := runWorkFlow(getStringOrEmptyTask(currentKey, value, "desc", func(currentKey []string, v string) error {
				reflectFunc.Desc = v
				return nil
			}), getListOrEmptyTask(currentKey, value, "params", func(currentKey []string, args []any) error {
				for _, arg := range args {
					p := &ParamConfig{}
					err := runWorkFlow(getStringTask(currentKey, arg, "name", func(currentKey []string, v string) error {
						p.Name = ClassParamType(v)
						return nil
					}), getStringTask(currentKey, arg, "name_zh", func(currentKey []string, v string) error {
						p.NameZh = v
						return nil
					}), getStringOrEmptyTask(currentKey, arg, "desc", func(currentKey []string, v string) error {
						p.Desc = v
						return nil
					}), getStringOrEmptyTask(currentKey, arg, "type", func(currentKey []string, v string) error {
						p.Type = v
						return nil
					}), getStringOrEmptyTask(currentKey, arg, "default", func(currentKey []string, v string) error {
						p.DefaultValue = v
						return nil
					}),
						getStringOrEmptyTask(currentKey, arg, "test-default", func(currentKey []string, v string) error {
							p.TestDefaultValue = v
							return nil
						}),
					)
					if err != nil {
						return err
					}
					reflectFunc.Args = append(reflectFunc.Args, p)
				}
				return nil
			}),
			)
			if err != nil {
				return err
			}
			config.ReflectChainFunction[reflectFunc.Name] = reflectFunc
		}
		return nil
	})
	parseClassesTask := getMapOrEmptyTask([]string{}, configMap, "Classes", func(currentKey []string, classesInfo map[string]any) error {
		for name, attr := range classesInfo {
			cfg := &ClassConfig{}
			templateBytes, err := resources.YsoResourceFS.ReadFile(path.Join("static", "classes", name+".class"))
			if err != nil {
				return utils.Errorf("read class %s failed: %v", name, err)
			}
			cfg.Template = templateBytes
			cfg.FileName = name + ".class"
			cfg.Name = name
			config.Classes[ClassType(name)] = cfg
			currentKey := append(currentKey, name)
			err = runWorkFlow(
				getStringOrEmptyTask(currentKey, attr, "desc", func(currentKey []string, v string) error {
					cfg.Desc = v
					return nil
				}),
				getListOrEmptyTask(currentKey, attr, "params", func(currentKey []string, params []any) error {
					var tasks []func() error // parse class attr tasks
					for index, param := range params {
						currentKey := append(currentKey, "["+strconv.Itoa(index)+"]")
						paramConfig := &ParamConfig{}
						cfg.Params = append(cfg.Params, paramConfig)
						tasks = append(
							tasks,
							getStringTask(currentKey, param, "name", func(currentKey []string, v string) error {
								paramConfig.Name = ClassParamType(v)
								return nil
							}),
							getStringTask(currentKey, param, "name_zh", func(currentKey []string, v string) error {
								paramConfig.NameZh = v
								return nil
							}),
							getStringOrEmptyTask(currentKey, param, "desc", func(currentKey []string, v string) error {
								paramConfig.Desc = v
								return nil
							}),
							getStringOrEmptyTask(currentKey, param, "default", func(currentKey []string, v string) error {
								paramConfig.DefaultValue = v
								return nil
							}),
							getStringOrEmptyTask(currentKey, param, "test-default", func(currentKey []string, v string) error {
								paramConfig.TestDefaultValue = v
								return nil
							}),
							getStringOrEmptyTask(currentKey, param, "type", func(currentKey []string, v string) error {
								paramConfig.Type = v
								return nil
							}),
						)
					}
					err = runWorkFlow(tasks...)
					if err != nil {
						return err
					}
					return nil
				}),
			)
			if err != nil {
				return err
			}
		}
		return nil
	})
	parseGadgetTask := getMapOrEmptyTask([]string{}, configMap, "Gadgets", func(currentKey []string, gadgetsMap map[string]any) error {
		for name, attr := range gadgetsMap {
			gadgetConfig := &GadgetConfig{
				Name:          name,
				ChainTemplate: map[string][]byte{},
			}
			currentKey := append(currentKey, name)
			err = runWorkFlow(
				getStringOrEmptyTask(currentKey, attr, "desc", func(currentKey []string, v string) error {
					if v == "<nil>" {
						println()
					}
					gadgetConfig.Desc = v
					return nil
				}),
				getStringOrEmptyTask(currentKey, attr, "template", func(currentKey []string, v string) error {
					gadgetConfig.IsTemplateImpl = v == "true"
					return nil
				}),
				getStringOrEmptyTask(currentKey, attr, "raw-template", func(currentKey []string, v string) error {
					gadgetConfig.RawTemplate = v == "true"
					return nil
				}),
				getStringOrEmptyTask(currentKey, attr, "randomize-name", func(currentKey []string, v string) error {
					gadgetConfig.RandomizeName = v
					return nil
				}),
			)
			if err != nil {
				return err
			}
			fileName := name
			if gadgetConfig.IsTemplateImpl {
				fileName = "template_" + name
				templateBytes, err := resources.YsoResourceFS.ReadFile(path.Join("static", "gadgets", fileName+".ser"))
				if err != nil {
					return utils.Errorf("read gadget %s template failed: %v", fileName, err)
				}
				gadgetConfig.Template = templateBytes
			} else {
				var isTransformChain bool
				for _, chainInfo := range config.ReflectChainFunction {
					fileName = "transform_" + chainInfo.Name + "_" + name
					templateBytes, err := resources.YsoResourceFS.ReadFile(path.Join("static", "gadgets", fileName+".ser"))
					if err != nil {
						if strings.Contains(err.Error(), "file does not exist") {
							continue
						}
						return utils.Errorf("read gadget %s template failed: %v", fileName, err)
					}
					gadgetConfig.ChainTemplate[chainInfo.Name] = templateBytes
					isTransformChain = true
				}
				if !isTransformChain {
					fileName = name
					templateBytes, err := resources.YsoResourceFS.ReadFile(path.Join("static", "gadgets", fileName+".ser"))
					if err != nil {
						return utils.Errorf("read gadget %s template failed: %v", fileName, err)
					}
					gadgetConfig.Template = templateBytes
					err = runWorkFlow(
						getStringOrEmptyTask(currentKey, attr, "ref-fun", func(currentKey []string, v string) error {
							gadgetConfig.ReferenceFun = v
							return nil
						}),
					)
					if err != nil {
						return err
					}
					if err != nil {
						return err
					}
				}
			}
			config.Gadgets[GadgetType(name)] = gadgetConfig
		}
		return nil
	})
	err = runWorkFlow(parseReflectChainFounction, parseClassesTask, parseGadgetTask)
	if err != nil {
		return nil, utils.Errorf("load yso config failed: %v", err)
	}

	return config, nil
}
