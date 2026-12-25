package browser

import (
	"slices"
	"time"
)

const defaultBrowserID = "default"

type BrowserConfig struct {
	id string

	controlURL   string
	wsAddress    string
	exePath      string
	proxyAddress string

	userDataDir       string
	profileDirectory  string
	args              []string
	ignoreDefaultArgs []string

	noSandBox    bool
	noSandBoxSet bool
	headless     bool
	leakless     bool

	timeout time.Duration
}

type BrowserOption func(*BrowserConfig)

func newDefaultConfig() *BrowserConfig {
	return &BrowserConfig{
		id:        defaultBrowserID,
		noSandBox: true,
		headless:  true,
		leakless:  false,
		timeout:   30 * time.Second,
	}
}

func parseBrowserOptions(opts ...BrowserOption) *BrowserConfig {
	config := newDefaultConfig()
	for _, opt := range opts {
		opt(config)
	}
	if config.userDataDir != "" && !config.noSandBoxSet {
		config.noSandBox = false
	}
	return config
}

func (c *BrowserConfig) hasLocalLaunchOptions() bool {
	return c.userDataDir != "" || c.profileDirectory != "" || len(c.args) != 0 || len(c.ignoreDefaultArgs) != 0
}

func (c *BrowserConfig) canReuse(other *BrowserConfig) bool {
	// Existing scripts have always reused healthy instances by ID alone.
	if !c.hasLocalLaunchOptions() && !other.hasLocalLaunchOptions() {
		return true
	}
	return c.userDataDir == other.userDataDir && c.profileDirectory == other.profileDirectory &&
		c.exePath == other.exePath && c.proxyAddress == other.proxyAddress &&
		c.noSandBox == other.noSandBox && c.headless == other.headless && c.leakless == other.leakless &&
		c.controlURL == other.controlURL && c.wsAddress == other.wsAddress &&
		slices.Equal(c.args, other.args) && slices.Equal(c.ignoreDefaultArgs, other.ignoreDefaultArgs)
}

// WithID 指定浏览器实例 ID（导出名为 browser.id）
// 参数:
//   - id: 浏览器实例 ID
//
// 返回值:
//   - 浏览器可选项
//
// Example:
// ```
// opt = browser.id("main")
// println(opt)
// ```
func WithID(id string) BrowserOption {
	return func(c *BrowserConfig) {
		c.id = id
	}
}

// WithWsAddress 指定通过 WebSocket 地址连接已有浏览器（导出名为 browser.wsAddress）
// 参数:
//   - wsAddress: 浏览器调试 WebSocket 地址
//
// 返回值:
//   - 浏览器可选项
//
// Example:
// ```
// opt = browser.wsAddress("ws://127.0.0.1:9222/devtools/browser/xxx")
// println(opt)
// ```
func WithWsAddress(wsAddress string) BrowserOption {
	return func(c *BrowserConfig) {
		c.wsAddress = wsAddress
	}
}

// WithExePath 指定浏览器可执行文件路径（导出名为 browser.exePath）
// 参数:
//   - exePath: 浏览器可执行文件路径
//
// 返回值:
//   - 浏览器可选项
//
// Example:
// ```
// opt = browser.exePath("/usr/bin/google-chrome")
// println(opt)
// ```
func WithExePath(exePath string) BrowserOption {
	return func(c *BrowserConfig) {
		c.exePath = exePath
	}
}

// WithUserDataDir 指定本地浏览器的持久化用户数据根目录（导出名为 browser.userDataDir）
// 参数:
//   - dir: 用户数据目录，建议使用独立且未被占用的目录，关闭浏览器后保留
//
// 返回值:
//   - 浏览器可选项
//
// Example:
// ```
// opt = browser.userDataDir("D:/Yakit/EdgeData")
// ```
func WithUserDataDir(dir string) BrowserOption {
	return func(c *BrowserConfig) {
		c.userDataDir = dir
	}
}

// WithProfileDirectory 选择本地浏览器用户数据根目录下的配置文件夹（导出名为 browser.profileDirectory）
// 参数:
//   - name: 单层文件夹名，如 Default 或 Profile 1
//
// 返回值:
//   - 浏览器可选项
//
// Example:
// ```
// opt = browser.profileDirectory("Profile 1")
// ```
func WithProfileDirectory(name string) BrowserOption {
	return func(c *BrowserConfig) {
		c.profileDirectory = name
	}
}

// WithArgs 添加本地浏览器启动参数，同名参数以后者为准（导出名为 browser.args）
// 参数:
//   - args: 每个字符串为一个 --name 或 --name=value 参数
//
// 返回值:
//   - 浏览器可选项
//
// Example:
// ```
// opt = browser.args("--start-maximized", "--lang=zh-CN")
// ```
func WithArgs(args ...string) BrowserOption {
	args = slices.Clone(args)
	return func(c *BrowserConfig) {
		c.args = append(c.args, args...)
	}
}

// WithIgnoreDefaultArgs 按名称移除本地浏览器的默认启动参数（导出名为 browser.ignoreDefaultArgs）
// 参数:
//   - names: 参数名，可带 -- 前缀，不带参数值
//
// 返回值:
//   - 浏览器可选项
//
// Example:
// ```
// opt = browser.ignoreDefaultArgs("--disable-popup-blocking")
// ```
func WithIgnoreDefaultArgs(names ...string) BrowserOption {
	names = slices.Clone(names)
	return func(c *BrowserConfig) {
		c.ignoreDefaultArgs = append(c.ignoreDefaultArgs, names...)
	}
}

// WithProxy 指定浏览器使用的代理地址（导出名为 browser.proxy）
// 参数:
//   - proxyAddress: 代理地址
//
// 返回值:
//   - 浏览器可选项
//
// Example:
// ```
// opt = browser.proxy("http://127.0.0.1:8080")
// println(opt)
// ```
func WithProxy(proxyAddress string) BrowserOption {
	return func(c *BrowserConfig) {
		c.proxyAddress = proxyAddress
	}
}

// WithNoSandBox 设置浏览器是否以 no-sandbox 模式启动（导出名为 browser.noSandBox）
// 参数:
//   - noSandBox: 是否禁用沙箱
//
// 返回值:
//   - 浏览器可选项
//
// Example:
// ```
// opt = browser.noSandBox(true)
// println(opt)
// ```
func WithNoSandBox(noSandBox bool) BrowserOption {
	return func(c *BrowserConfig) {
		c.noSandBox = noSandBox
		c.noSandBoxSet = true
	}
}

// WithHeadless 设置浏览器是否以无头模式启动（导出名为 browser.headless）
// 参数:
//   - headless: 是否无头模式
//
// 返回值:
//   - 浏览器可选项
//
// Example:
// ```
// opt = browser.headless(true)
// println(opt)
// ```
func WithHeadless(headless bool) BrowserOption {
	return func(c *BrowserConfig) {
		c.headless = headless
	}
}

// WithLeakless 设置是否启用 leakless 守护进程以确保浏览器进程被清理（导出名为 browser.leakless）
// 参数:
//   - leakless: 是否启用 leakless
//
// 返回值:
//   - 浏览器可选项
//
// Example:
// ```
// opt = browser.leakless(true)
// println(opt)
// ```
func WithLeakless(leakless bool) BrowserOption {
	return func(c *BrowserConfig) {
		c.leakless = leakless
	}
}

// WithTimeout 设置浏览器操作的超时时间（导出名为 browser.timeout）
// 参数:
//   - timeout: 超时时间（秒）
//
// 返回值:
//   - 浏览器可选项
//
// Example:
// ```
// opt = browser.timeout(30)
// println(opt)
// ```
func WithTimeout(timeout float64) BrowserOption {
	return func(c *BrowserConfig) {
		c.timeout = time.Duration(timeout * float64(time.Second))
	}
}

// WithControlURL 指定通过 control URL 连接已有浏览器（导出名为 browser.controlURL）
// 参数:
//   - controlURL: 浏览器的控制地址
//
// 返回值:
//   - 浏览器可选项
//
// Example:
// ```
// opt = browser.controlURL("http://127.0.0.1:9222")
// println(opt)
// ```
func WithControlURL(controlURL string) BrowserOption {
	return func(c *BrowserConfig) {
		c.controlURL = controlURL
	}
}
