package browser

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-rod/rod/lib/launcher/flags"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/antlr4yak"
)

func TestLocalLauncherDefaults(t *testing.T) {
	one, err := newLocalLauncher(newDefaultConfig(), "linux")
	require.NoError(t, err)
	two, err := newLocalLauncher(newDefaultConfig(), "linux")
	require.NoError(t, err)
	require.NotEmpty(t, one.Get(flags.UserDataDir))
	require.NotEqual(t, one.Get(flags.UserDataDir), two.Get(flags.UserDataDir))
	require.False(t, one.Has(flags.ProfileDir))
	require.True(t, one.Has(flags.Headless))
	require.True(t, one.Has(flags.NoSandbox))
	require.False(t, one.Has(flags.Leakless))
	require.True(t, one.Has("disable-popup-blocking"))
	require.Equal(t, "HttpsUpgrades", one.Get("disable-features"))
}

func TestLocalLauncherYakOptions(t *testing.T) {
	engine := antlr4yak.New()
	dir := filepath.Join(t.TempDir(), "User Data")
	engine.ImportLibs(map[string]any{"browser": Exports, "dir": dir, "parse": parseBrowserOptions})
	require.NoError(t, engine.SafeEval(context.Background(), `
		cfg = parse(
			browser.userDataDir(dir), browser.profileDirectory("Profile 1"),
			browser.args("--start-maximized", "--lang=en", "--custom=a=b c"),
			browser.args("--lang=zh-CN", "--disable-features=A,B"),
			browser.ignoreDefaultArgs("--disable-popup-blocking", "disable-features"),
			browser.ignoreDefaultArgs("disable-sync"),
			browser.headless(false), browser.proxy("http://localhost:8080"),
		)
	`))
	c, ok := engine.Var("cfg").(*BrowserConfig)
	require.True(t, ok)
	l, err := newLocalLauncher(c, "windows")
	require.NoError(t, err)
	require.Equal(t, dir, l.Get(flags.UserDataDir))
	require.Equal(t, "Profile 1", l.Get(flags.ProfileDir))
	require.Equal(t, "0", l.Get(flags.RemoteDebuggingPort))
	require.False(t, l.Has(flags.NoSandbox))
	require.False(t, l.Has(flags.Headless))
	require.False(t, l.Has("disable-popup-blocking"))
	require.False(t, l.Has("disable-sync"))
	require.Equal(t, "http://localhost:8080", l.Get(flags.ProxyServer))
	require.Contains(t, l.FormatArgs(), "--start-maximized")
	require.Contains(t, l.FormatArgs(), "--custom=a=b c")
	require.Contains(t, l.FormatArgs(), "--lang=zh-CN")
	require.Contains(t, l.FormatArgs(), "--disable-features=A,B")
	require.True(t, parseBrowserOptions(WithNoSandBox(true), WithUserDataDir(dir)).noSandBox)
}

func TestLocalLauncherEdgeCompatibility(t *testing.T) {
	const flag = "edge-skip-compat-layer-relaunch"
	for _, tc := range []struct {
		os, bin string
		want    bool
	}{
		{"windows", `C:\Program Files (x86)\Microsoft\Edge\Application\MSEDGE.EXE`, true},
		{"windows", "msedge", true},
		{"windows", "C:/msedge.exe/chrome.exe", false},
		{"windows", "my-msedge.exe", false},
		{"linux", "msedge.exe", false},
	} {
		l, err := newLocalLauncher(parseBrowserOptions(WithExePath(tc.bin)), tc.os)
		require.NoError(t, err)
		require.Equal(t, tc.want, l.Has(flag), tc.bin)
	}
	l, err := newLocalLauncher(parseBrowserOptions(WithExePath("msedge.exe"), WithIgnoreDefaultArgs(flag)), "windows")
	require.NoError(t, err)
	require.False(t, l.Has(flag))
}

func TestLocalLauncherRejectsUnsafeOptions(t *testing.T) {
	for _, name := range []string{"user-data-dir", "--profile-directory", "--Remote-Debugging-Port",
		"remote-debugging-pipe", "--remote-debugging-address", "rod-bin", "--rod-preferences", "--rod-env"} {
		for _, opt := range []BrowserOption{WithArgs(name + "=private-value"), WithIgnoreDefaultArgs(name)} {
			_, err := newLocalLauncher(parseBrowserOptions(opt), "windows")
			require.ErrorContains(t, err, "managed", name)
			require.NotContains(t, err.Error(), "private-value")
		}
	}
	for _, opt := range []BrowserOption{
		WithArgs(""), WithArgs("--"), WithArgs("--=x"), WithArgs("---rod-bin=x"),
		WithArgs("--flag --second"), WithArgs("--flag=x\x00y"), WithIgnoreDefaultArgs("--flag=value"),
		WithProfileDirectory(".."), WithProfileDirectory("../outside"), WithProfileDirectory(`..\outside`),
		WithProfileDirectory("..\t"), WithProfileDirectory("Profile 1."),
		WithProfileDirectory("C:profile"), WithProfileDirectory("."), WithUserDataDir("  "), WithUserDataDir("dir\x00"),
	} {
		_, err := newLocalLauncher(parseBrowserOptions(opt), "linux")
		require.Error(t, err)
	}
	for _, remote := range []BrowserOption{WithControlURL("ws://localhost"), WithWsAddress("ws://localhost")} {
		for _, opt := range []BrowserOption{WithUserDataDir("data"), WithProfileDirectory("Default"), WithArgs("--test"), WithIgnoreDefaultArgs("test")} {
			_, err := newBrowserInstance("remote", parseBrowserOptions(remote, opt))
			require.ErrorContains(t, err, "require local launch")
		}
	}
}

func TestLocalLauncherPreservesDataOnFailure(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "Local State")
	require.NoError(t, os.WriteFile(file, []byte("keep"), 0600))
	_, err := newBrowserInstance("missing", parseBrowserOptions(
		WithUserDataDir(dir), WithExePath(filepath.Join(dir, "missing-browser")),
	))
	require.Error(t, err)
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Equal(t, "keep", string(data))
}

func TestLocalLauncherReuse(t *testing.T) {
	legacy := &BrowserInstance{config: newDefaultConfig()}
	_, err := reuseBrowser(legacy, parseBrowserOptions(WithHeadless(false)))
	require.NoError(t, err)
	opts := []BrowserOption{WithUserDataDir("data"), WithProfileDirectory("Profile 1")}
	active := &BrowserInstance{config: parseBrowserOptions(opts...)}
	got, err := reuseBrowser(active, parseBrowserOptions(opts...))
	require.NoError(t, err)
	require.Same(t, active, got)
	for _, c := range []*BrowserConfig{newDefaultConfig(), parseBrowserOptions(WithUserDataDir("other")),
		parseBrowserOptions(WithUserDataDir("data"), WithProfileDirectory("Profile 2")),
		parseBrowserOptions(WithUserDataDir("data"), WithProfileDirectory("Profile 1"), WithNoSandBox(true)),
		parseBrowserOptions(WithUserDataDir("data"), WithProfileDirectory("Profile 1"), WithArgs("--test"))} {
		_, err = reuseBrowser(active, c)
		require.ErrorContains(t, err, "different launch options")
	}
}
