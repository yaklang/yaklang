package base

import (
	"errors"
	"fmt"
	"github.com/yaklang/yaklang/common/utils"
	yaml "github.com/yaklang/yaklang/common/utils/orderedyaml"
	"strconv"
	"strings"
	"unicode"
)

const (
	CfgIsTerminal = "isTerminal"
	CfgIsList     = "isList"
	CfgLength     = "length"
	CfgType       = "type"
	CfgGetResult  = "get result"
	CfgRawResult  = "raw result"
	CfgRootMap    = "rootNodeMap"
	CfgEndian     = "endian"
	CfgOperator   = "operator"
	CfgInList     = "inList"
	CfgParent     = "parent"
	CfgDel        = "del"
	CfgDelimiter  = "delimiter"
	CfgImport     = "import"
	CfgNodeResult = "node result"
	CfgLastNode   = "last node"
	CfgOptionFuns = "options functions"
	// CtxInputConfig carries only explicit caller settings through rule imports.
	// Internal parser state and a rule's temporary setCtx values stay local.
	CtxInputConfig = "__bin_parser_input_config"
)

// NodeValue is the decoded value a dissector script receives from
// ProcessSubNode/getNodeResult; scripts read Value and call Child/Children on
// it through the Yak VM's native-struct reflection.
//
//yak:reflect-keep
type NodeValue struct {
	Origin    *Node
	Name      string
	Value     any
	ListValue bool
	AppendSub func(value *NodeValue) error
}

func (n *NodeValue) IsList() bool {
	return n.ListValue
}
func (n *NodeValue) IsStruct() bool {
	_, ok := n.Value.([]*NodeValue)
	return !n.ListValue && ok
}
func (n *NodeValue) IsValue() bool {
	return !n.ListValue && !n.IsStruct()
}
func (n *NodeValue) Child(name string) *NodeValue {
	for _, child := range n.Children() {
		if child.Name == name {
			return child
		}
	}
	return nil
}
func (n *NodeValue) Children() []*NodeValue {
	v, ok := n.Value.([]*NodeValue)
	if ok {
		return v
	}
	return nil
}

// BaseKV is the key/value store embedded by Config and NodeContext. Scripts
// reach it as `node.Cfg.GetItem(...)` from embedded dissector operators, so its
// exported methods are reflectively dispatched by the Yak VM.
//
//yak:reflect-keep
type BaseKV struct {
	data *configStore
}

func (c *BaseKV) DeleteItem(k string) {
	c.data.Delete(k)
}

func (c *BaseKV) SetItem(k string, v any) {
	c.data.Set(k, v)
}
func (c *BaseKV) GetString(k string) string {
	v, ok := c.data.Get(k)
	if ok {
		if v1, ok := v.(string); ok {
			return v1
		}
	}
	return ""
}
func (c *BaseKV) GetItem(k string) any {
	v, _ := c.data.Get(k)
	return v
}

// LookupItem returns the value and whether the key exists in one lookup. A
// present nil value remains distinguishable from an absent configuration key.
func (c *BaseKV) LookupItem(k string) (any, bool) {
	return c.data.Get(k)
}
func (c *BaseKV) Has(k string) bool {
	return c.data.Has(k)
}
func (c *BaseKV) ConvertUint64(k string) uint64 {
	v, ok := c.data.Get(k)
	if ok {
		v, err := strconv.ParseUint(utils.InterfaceToString(v), 10, 64)
		if err != nil {
			return 0
		}
		return v
	}
	return 0
}
func (c *BaseKV) GetUint64(k string) uint64 {
	v, ok := c.data.Get(k)
	if ok {
		v1, ok := InterfaceToUint64(v)
		if ok {
			return v1
		}
	}
	return 0
}
func (c *BaseKV) GetBool(k string) bool {
	v, ok := c.data.Get(k)
	if ok {
		if v1, ok := v.(bool); ok {
			return v1
		}
	}
	return false
}

// Config is the per-node configuration handed to dissector operators and
// exposed to scripts as `node.Cfg`; its method set is read reflectively.
//
//yak:reflect-keep
type Config struct {
	BaseKV
}

func NewEmptyConfig() *Config {
	allocation := &struct {
		config Config
		store  configStore
	}{}
	allocation.config.data = &allocation.store
	return &allocation.config
}

func (c *Config) SetItem(k string, v any) {
	c.data.setConfigItem(k, v)
}

// ReplayHistoryLen inspects assignment history without exposing its mutable
// function slice. A missing history is well formed; an explicitly installed
// value of any other public type is not. It does not execute replay callbacks.
func (c *Config) ReplayHistoryLen() (count int, present, wellFormed bool) {
	return c.data.replayHistoryLen()
}

func AppendConfig(parent, config *Config) *Config {
	res := CopyConfig(parent)
	config.data.replay(res)
	return res
}
func CopyConfig(config *Config) *Config {
	res := NewEmptyConfig()
	config.data.copyInto(res.data)
	return res
}
func NewConfig(config *Config) *Config {
	return NewConfigWithItems(config)
}

// NodeContext is the per-node context exposed to dissector scripts as
// `node.Ctx`; its promoted key/value methods are resolved reflectively.
//
//yak:reflect-keep
type NodeContext struct {
	BaseKV
}

// Node is the parse-tree node behind operatorNode and the Origin of every
// NodeValue, so dissector scripts reach its exported methods reflectively.
//
//yak:reflect-keep
type Node struct {
	Name     string
	Origin   any
	Children []*Node
	Cfg      *Config
	Ctx      *NodeContext
}

func (n *Node) Result() (*NodeValue, error) {
	parser, err := n.getParser()
	if err != nil {
		return nil, err
	}
	return parser.Result(n)
}

// ValidateResult performs Result's validation and observable callbacks when
// the caller will discard its value. Parsers may omit private result wrappers;
// implementations without this optional capability still run Result normally.
func (n *Node) ValidateResult() error {
	parser, err := n.getParser()
	if err != nil {
		return err
	}
	if validator, ok := parser.(interface{ ValidateResult(*Node) error }); ok {
		return validator.ValidateResult(n)
	}
	_, err = parser.Result(n)
	return err
}

func (n *Node) Copy() *Node {
	res := &Node{
		Name:     n.Name,
		Origin:   n.Origin,
		Children: make([]*Node, 0),
		Cfg:      CopyConfig(n.Cfg),
		Ctx:      n.Ctx,
	}
	for _, child := range n.Children {
		copiedChild := child.Copy()
		copiedChild.Cfg.SetItem(CfgParent, res)
		res.Children = append(res.Children, copiedChild)
	}
	return res
}

func (n *Node) getParser() (Parser, error) {
	parserName := n.Cfg.GetItem("parser")
	if parserName == nil {
		return nil, errors.New("not set parser")
	}
	name := utils.InterfaceToString(parserName)
	parser, ok := parseMap[name]
	if !ok {
		return nil, fmt.Errorf("parser %s not found", parserName)
	}
	registration, perTree := parser.(*parserFactoryRegistration)
	if !perTree {
		return parser, nil
	}
	localRuntimes := n.ensureParserRuntimeMap(n.Ctx)
	if runtime := localRuntimes.load(name, registration); runtime != nil {
		return runtime, nil
	}
	runtimeContext := n.parserRuntimeContext()
	if runtimeContext == nil {
		return nil, fmt.Errorf("parser %s node has no runtime context", parserName)
	}
	runtimes := n.ensureParserRuntimeMap(runtimeContext)
	runtime, err := runtimes.parser(name, registration)
	if err != nil {
		return nil, err
	}
	if localRuntimes != runtimes {
		localRuntimes.bind(name, registration, runtime)
	}
	return runtime, nil
}

func (n *Node) ensureParserRuntimeMap(ctx *NodeContext) *parserRuntimeMap {
	if ctx != nil {
		if runtimes, ok := ctx.GetItem(ctxParserRuntimeMap).(*parserRuntimeMap); ok && runtimes != nil {
			return runtimes
		}
	}
	runtimes := newParserRuntimeMap()
	if ctx != nil {
		ctx.SetItem(ctxParserRuntimeMap, runtimes)
	}
	return runtimes
}

func (n *Node) parserRuntimeContext() *NodeContext {
	current := n
	seen := make(map[*Node]struct{})
	for current != nil {
		if _, duplicate := seen[current]; duplicate {
			break
		}
		seen[current] = struct{}{}
		parent, ok := current.Cfg.GetItem(CfgParent).(*Node)
		if !ok || parent == nil {
			break
		}
		current = parent
	}
	if current != nil && current.Ctx != nil {
		return current.Ctx
	}
	return n.Ctx
}
func (n *Node) GenerateSubNode(data any, path string) error {
	parser, err := n.getParser()
	if err != nil {
		return err
	}
	if n.Cfg.GetItem("isRoot") != nil {
		err := parser.OnRoot(n)
		if err != nil {
			return fmt.Errorf("on root error: %w", err)
		}
	}
	irootNodeMap := n.Ctx.GetItem(CfgRootMap)
	if irootNodeMap == nil {
		return errors.New("not set rootNodeMap")
	}
	rootNodeMap, ok := irootNodeMap.(map[string]*Node)
	if !ok {
		return errors.New("rootNodeMap type error")
	}
	if packageNode, ok := rootNodeMap["Package"]; !ok {
		return errors.New("package node not found")
	} else {
		node := GetNodeByPath(packageNode, path)
		if node == nil {
			return fmt.Errorf("node %s not found", path)
		}
		node.Cfg.SetItem("temp root", true)
		return node.Generate(data)
	}
}
func (n *Node) Generate(data any) error {
	parser, err := n.getParser()
	if err != nil {
		return err
	}
	if n.Cfg.GetItem("isRoot") != nil {
		err := parser.OnRoot(n)
		if err != nil {
			return fmt.Errorf("on root error: %w", err)
		}
	}
	err = parser.Generate(data, n)
	if err != nil {
		return fmt.Errorf("parse node %s error: %w", n.Name, err)
	}
	return nil
}
func (n *Node) ParseSubNode(data *BitReader, path string) error {
	parser, err := n.getParser()
	if err != nil {
		return err
	}
	if n.Cfg.GetItem("isRoot") != nil {
		err := parser.OnRoot(n)
		if err != nil {
			return fmt.Errorf("on root error: %w", err)
		}
	} else {
		return errors.New("not root node")
	}

	irootNodeMap := n.Ctx.GetItem(CfgRootMap)
	if irootNodeMap == nil {
		return errors.New("not set rootNodeMap")
	}
	rootNodeMap, ok := irootNodeMap.(map[string]*Node)
	if !ok {
		return errors.New("rootNodeMap type error")
	}
	if packageNode, ok := rootNodeMap["Package"]; !ok {
		return errors.New("package node not found")
	} else {
		node := GetNodeByPath(packageNode, path)
		if node == nil {
			return fmt.Errorf("node %s not found", path)
		}
		return node.Parse(data)
	}
}
func (n *Node) Parse(reader *BitReader) error {
	parser, err := n.getParser()
	if err != nil {
		return err
	}
	if n.Cfg.GetItem("isRoot") != nil {
		err := parser.OnRoot(n)
		if err != nil {
			return fmt.Errorf("on root error: %w", err)
		}
	}
	err = parser.Parse(reader, n)
	if err != nil {
		return fmt.Errorf("parse node %s error: %w", n.Name, err)
	}
	return nil
}

// NewEmptyNode 默认初始化一个空节点
func NewEmptyNode(name string, d any, cfg *Config, ctx *NodeContext) *Node {
	node := &Node{
		Cfg:    cfg,
		Name:   name,
		Origin: d,
		Ctx:    ctx,
	}
	return node
}

//	func (n *Node) SetParentResultWriterByNode(node *Node) {
//		nodeRes := node.Cfg.GetItem("resultWriter").(*NodeResult)
//		n.Cfg.SetItem("parentResultWriter", func(d []byte, length uint64) error {
//			return nodeRes.Write(d, length)
//		})
//	}
func (n *Node) AppendNode(node *Node) error {
	newNode, err := newNodeTree(n.Cfg, node.Name, node.Origin, n.Ctx)
	if err != nil {
		return err
	}
	n.Children = append(n.Children, newNode)
	var setParent func(parent, node *Node)
	setParent = func(parent, node *Node) {
		node.Cfg.SetItem(CfgParent, parent)
		for _, child := range node.Children {
			setParent(node, child)
		}
	}
	setParent(n, newNode)
	return nil
}
func NewNodeTree(d yaml.MapSlice) (*Node, error) {
	defaultConfig := &Config{
		BaseKV: BaseKV{
			&configStore{},
		},
	}
	defaultConfig.SetItem("endian", "big")
	defaultConfig.SetItem("parser", "default")
	ctx := &NodeContext{
		BaseKV: BaseKV{
			&configStore{},
		},
	}
	ctx.SetItem(ctxParserRuntimeMap, newParserRuntimeMap())
	root, err := newNodeTree(defaultConfig, "root", d, ctx)
	if err != nil {
		return nil, err
	}
	ctx.SetItem("root", root)
	root.Cfg.SetItem("isRoot", true)
	return root, nil
}
func NewNodeTreeWithConfig(parentCfg *Config, name string, data any, ctx *NodeContext) (*Node, error) {
	return newNodeTree(parentCfg, name, data, ctx)
}
func NewChildNodeTree(parent *Node, name string, data any, ctx *NodeContext) (*Node, error) {
	return newNodeTree(parent.Cfg, name, data, ctx)
}
func newNodeTree(parentCfg *Config, name string, data any, ctx *NodeContext) (*Node, error) {
	cfg := NewConfig(parentCfg)
	switch ret := data.(type) {
	case yaml.MapSlice:
		node := NewEmptyNode(name, data, cfg, ctx)
		for _, item := range ret {
			keyStr := utils.InterfaceToString(item.Key)
			if len(keyStr) > 0 && unicode.IsLower(rune(keyStr[0])) { // 小写开头是 config字段
				cfg.SetItem(keyStr, item.Value) // eg : operator, length
				continue
			}
			childNode, err := newNodeTree(cfg, keyStr, item.Value, ctx)
			if err != nil {
				return nil, err
			}
			node.Children = append(node.Children, childNode)
			if name == "Package" {
				childNode.Cfg.SetItem("package-child", true)
			}
		}
		if len(node.Children) == 0 {
			node.Cfg.SetItem(CfgIsTerminal, true)
		}
		return node, nil
	case string:
		node := NewEmptyNode(name, data, cfg, ctx)
		node.Cfg = cfg
		node.Cfg.SetItem(CfgIsTerminal, true)
		// Most field descriptions are a bare type. Avoid allocating three
		// split slices for that common case; retain the option parser below
		// for lengths, delimiters and custom attributes.
		if !strings.ContainsAny(ret, ",;:") {
			typeName := ret
			if strings.HasSuffix(typeName, "...") {
				typeName = strings.TrimSuffix(typeName, "...")
				node.Cfg.SetItem(CfgIsList, true)
			}
			node.Cfg.SetItem(CfgType, typeName)
			return node, nil
		}
		nodeData := utils.InterfaceToString(node.Origin)
		options := strings.Split(nodeData, ";")
		for _, option := range options {
			kvs := strings.Split(option, ":")
			if len(kvs) == 1 {
				splits := strings.Split(nodeData, ",")
				var typeName string
				if len(splits) == 0 {
					return nil, utils.Errorf("terminal node %s has no type", node.Name)
				} else if len(splits) == 1 {
					typeName = splits[0]
				} else if len(splits) >= 2 {
					typeName = splits[0] // get node type
					splits[1] = strings.Join(splits[1:], ",")
					lstr := ""
					isBit := false
					if strings.HasSuffix(splits[1], "bit") {
						lstr = splits[1][:len(splits[1])-3]
						isBit = true
					} else {
						lstr = splits[1]
					}
					l, err := strconv.ParseUint(lstr, 10, 64)
					if err != nil {
						return nil, fmt.Errorf("terminal node %s parse length error: %w", node.Name, err)
					}
					if isBit {
						node.Cfg.SetItem(CfgLength, l)
					} else {
						node.Cfg.SetItem(CfgLength, l*8)
					}
				}
				cfgTypeName := ""
				if strings.HasSuffix(typeName, "...") {
					cfgTypeName = strings.TrimSuffix(typeName, "...")
					node.Cfg.SetItem(CfgIsList, true)
				} else {
					cfgTypeName = typeName
				}
				node.Cfg.SetItem(CfgType, cfgTypeName)

			} else {
				kvs[1] = strings.Join(kvs[1:], ":")
				switch kvs[0] {
				case CfgDel:
					node.Cfg.SetItem(CfgDelimiter, kvs[1])
				default:
					node.Cfg.SetItem(kvs[0], kvs[1])
				}
			}
		}
		return node, nil
	default:
		return nil, fmt.Errorf("unknown type %T", data)
	}
}
