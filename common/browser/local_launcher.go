package browser

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/launcher/flags"
)

// Build the command without starting a process. Only the local launcher may use
// a caller-owned directory. A managed Rod launcher may clean it up on exit.
func newLocalLauncher(c *BrowserConfig, goos string) (*launcher.Launcher, error) {
	l := launcher.New()
	if c.exePath != "" {
		l.Bin(c.exePath)
	}
	if c.proxyAddress != "" {
		l.Proxy(c.proxyAddress)
	}

	l.Set("disable-features", "HttpsUpgrades")
	if goos == "windows" {
		l.Set("no-first-run", "")
		l.Set("no-default-browser-check", "")
		l.Set("disable-default-apps", "")
		bin := filepath.Base(strings.ReplaceAll(l.Get(flags.Bin), "\\", "/"))
		if strings.EqualFold(bin, "msedge.exe") || strings.EqualFold(bin, "msedge") {
			// A compatibility-layer relaunch can disconnect Rod from Edge's stderr.
			l.Set("edge-skip-compat-layer-relaunch")
		}
	}
	l.NoSandbox(c.noSandBox).Headless(c.headless).Leakless(c.leakless)

	if c.userDataDir != "" {
		if strings.TrimSpace(c.userDataDir) == "" || strings.ContainsRune(c.userDataDir, 0) {
			return nil, fmt.Errorf("invalid browser.userDataDir")
		}
		dir, err := filepath.Abs(c.userDataDir)
		if err != nil {
			return nil, fmt.Errorf("resolve browser.userDataDir: %w", err)
		}
		// A fixed port can make Rod attach to a different running browser.
		l.UserDataDir(dir).RemoteDebuggingPort(0)
	}
	if name := c.profileDirectory; name != "" {
		if strings.TrimSpace(name) != name || strings.HasSuffix(name, ".") ||
			strings.ContainsAny(name, "/\\:\x00") || !filepath.IsLocal(name) {
			return nil, fmt.Errorf("browser.profileDirectory must be a single directory name, e.g. Default or Profile 1")
		}
		l.ProfileDir(name)
	}

	// Remove defaults first so explicit arguments win regardless of option order.
	for _, arg := range c.ignoreDefaultArgs {
		name, err := browserFlagName(arg)
		if err != nil {
			return nil, fmt.Errorf("browser.ignoreDefaultArgs: %w", err)
		}
		l.Delete(name)
	}
	for _, arg := range c.args {
		key, value, hasValue := strings.Cut(arg, "=")
		name, err := browserFlagName(key)
		if err != nil {
			return nil, fmt.Errorf("browser.args: %w", err)
		}
		if strings.ContainsRune(value, 0) {
			return nil, fmt.Errorf("browser.args: invalid value for --%s", name)
		}
		if hasValue {
			l.Set(name, value)
		} else {
			l.Set(name)
		}
	}
	return l, nil
}

var browserFlagPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)

func browserFlagName(arg string) (flags.Flag, error) {
	name := strings.TrimPrefix(arg, "--")
	// Rod treats an empty flag as positional arguments and panics on '=' in names.
	if !browserFlagPattern.MatchString(name) {
		return "", fmt.Errorf("expected a browser flag name with optional -- prefix")
	}
	key := strings.ToLower(name)
	if key == "user-data-dir" || key == "profile-directory" ||
		strings.HasPrefix(key, "remote-debugging-") || strings.HasPrefix(key, "rod-") {
		return "", fmt.Errorf("--%s is managed by the browser launcher", name)
	}
	return flags.Flag(name), nil
}
