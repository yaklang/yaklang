package browser

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/cdp"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
	"github.com/shirou/gopsutil/v4/process"
	"github.com/yaklang/yaklang/common/log"
)

type BrowserInstance struct {
	mu         sync.Mutex
	id         string
	browser    *rod.Browser
	pages      []*BrowserPage
	config     *BrowserConfig
	closed     bool
	controlURL string
	profilePID int32
}

func newBrowserInstance(id string, config *BrowserConfig) (*BrowserInstance, error) {
	inst := &BrowserInstance{
		id:     id,
		config: config,
	}
	err := inst.launch()
	if err != nil {
		return nil, err
	}
	return inst, nil
}

func (inst *BrowserInstance) launch() error {
	inst.browser = rod.New()

	if inst.config.hasLocalLaunchOptions() && (inst.config.controlURL != "" || inst.config.wsAddress != "") {
		return fmt.Errorf("browser.userDataDir, profileDirectory, args and ignoreDefaultArgs require local launch without controlURL or wsAddress")
	}
	if inst.config.controlURL != "" {
		return inst.connectDirect()
	}
	if inst.config.wsAddress != "" {
		return inst.connectRemote()
	}
	return inst.launchLocal()
}

func (inst *BrowserInstance) launchLocal() error {
	l, err := newLocalLauncher(inst.config, runtime.GOOS)
	if err != nil {
		return err
	}
	persistent := inst.config.userDataDir != ""
	if persistent || l.Has("user-agent") || l.Has("window-size") {
		// Rod otherwise overrides the browser's user agent and viewport on every tab.
		inst.browser.NoDefaultDevice()
	}
	if persistent && inst.config.timeout > 0 {
		// A browser that refuses remote debugging can stay open without a CDP URL.
		ctx, cancel := context.WithTimeout(context.Background(), inst.config.timeout)
		defer cancel()
		l.Context(ctx)
	}

	// Never call l.Cleanup() on a caller-owned directory. Rod removes the entire tree.
	controlURL, err := l.Launch()
	if err != nil {
		if persistent {
			return fmt.Errorf("launch browser: %w (check that browser.userDataDir is not in use and remote debugging is allowed for this directory)", err)
		}
		return fmt.Errorf("launch browser: %w", err)
	}

	inst.controlURL = controlURL
	inst.browser = inst.browser.ControlURL(controlURL)
	err = inst.browser.Connect()
	if err != nil {
		return fmt.Errorf("connect to browser: %w", err)
	}

	if persistent {
		inst.profilePID = int32(l.PID())
		log.Infof("browser instance %q launched (local, persistent)", inst.id)
	} else {
		_ = inst.browser.IgnoreCertErrors(true)
		log.Infof("browser instance %q launched (local, controlURL=%s)", inst.id, controlURL)
	}
	return nil
}

func (inst *BrowserInstance) connectDirect() error {
	inst.controlURL = inst.config.controlURL
	inst.browser = inst.browser.ControlURL(inst.controlURL)
	err := inst.browser.Connect()
	if err != nil {
		return fmt.Errorf("connect to browser via controlURL %s: %w", inst.controlURL, err)
	}

	_ = inst.browser.IgnoreCertErrors(true)
	log.Infof("browser instance %q connected (direct: %s)", inst.id, inst.controlURL)
	return nil
}

func (inst *BrowserInstance) connectRemote() error {
	ctx := context.Background()
	l, err := launcher.NewManaged(inst.config.wsAddress)
	if err != nil {
		return fmt.Errorf("create managed launcher for %s: %w", inst.config.wsAddress, err)
	}

	if inst.config.proxyAddress != "" {
		l.Proxy(inst.config.proxyAddress)
	}

	l = l.Context(ctx).Set("disable-features", "HttpsUpgrades")
	if strings.Contains(runtime.GOOS, "windows") {
		l = l.Set("no-first-run", "")
		l = l.Set("no-default-browser-check", "")
		l = l.Set("disable-default-apps", "")
	}

	l = l.NoSandbox(inst.config.noSandBox).
		Headless(inst.config.headless).
		Leakless(inst.config.leakless)

	serviceURL, header := l.ClientHeader()
	client, err := cdp.StartWithURL(ctx, serviceURL, header)
	if err != nil {
		return fmt.Errorf("start cdp client %s: %w", serviceURL, err)
	}

	inst.browser = inst.browser.Client(client)
	err = inst.browser.Connect()
	if err != nil {
		return fmt.Errorf("connect to remote browser: %w", err)
	}

	_ = inst.browser.IgnoreCertErrors(true)
	log.Infof("browser instance %q connected (remote: %s)", inst.id, inst.config.wsAddress)
	return nil
}

func (inst *BrowserInstance) ID() string {
	return inst.id
}

func (inst *BrowserInstance) ControlURL() string {
	return inst.controlURL
}

func (inst *BrowserInstance) Navigate(urlStr string) (*BrowserPage, error) {
	evictAfter := false
	inst.mu.Lock()
	defer func() {
		inst.mu.Unlock()
		if evictAfter {
			globalManager.Evict(inst.id)
		}
	}()

	if inst.closed {
		return nil, fmt.Errorf("browser instance %q is closed", inst.id)
	}

	page, err := inst.browser.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		if isBrokenCDPError(err) {
			evictAfter = true
		}
		return nil, fmt.Errorf("create page: %w", err)
	}

	bp := newBrowserPage(page, inst, inst.config.timeout)
	err = bp.Navigate(urlStr)
	if err != nil {
		// A dialog is recoverable through CurrentPage/HandleJavaScriptDialog.
		// Keep both the page and its watcher alive after the operation timeout.
		if _, pending := bp.GetPendingDialog(); pending && !isBrokenCDPError(err) {
			inst.pages = append(inst.pages, bp)
			return bp, err
		}
		_ = page.Close()
		if isBrokenCDPError(err) {
			evictAfter = true
		}
		return nil, err
	}

	inst.pages = append(inst.pages, bp)
	return bp, nil
}

func (inst *BrowserInstance) CurrentPage() (*BrowserPage, error) {
	inst.mu.Lock()
	defer inst.mu.Unlock()

	if inst.closed {
		return nil, fmt.Errorf("browser instance %q is closed", inst.id)
	}

	if len(inst.pages) == 0 {
		pages, err := inst.browser.Pages()
		if err != nil {
			return nil, fmt.Errorf("get pages: %w", err)
		}
		if len(pages) == 0 {
			return nil, fmt.Errorf("no pages open in browser %q", inst.id)
		}
		bp := newBrowserPage(pages[len(pages)-1], inst, inst.config.timeout)
		inst.pages = append(inst.pages, bp)
		return bp, nil
	}

	return inst.pages[len(inst.pages)-1], nil
}

func (inst *BrowserInstance) ListTabs() ([]map[string]string, error) {
	inst.mu.Lock()
	defer inst.mu.Unlock()

	if inst.closed {
		return nil, fmt.Errorf("browser instance %q is closed", inst.id)
	}

	pages, err := inst.browser.Pages()
	if err != nil {
		return nil, fmt.Errorf("list tabs: %w", err)
	}

	var tabs []map[string]string
	for i, p := range pages {
		info, err := p.Info()
		if err != nil {
			tabs = append(tabs, map[string]string{
				"index": fmt.Sprintf("%d", i),
				"url":   "(unknown)",
				"title": "(unknown)",
			})
			continue
		}
		tabs = append(tabs, map[string]string{
			"index": fmt.Sprintf("%d", i),
			"url":   info.URL,
			"title": info.Title,
		})
	}
	return tabs, nil
}

func (inst *BrowserInstance) NewTab(urlStr string) (*BrowserPage, error) {
	return inst.Navigate(urlStr)
}

func (inst *BrowserInstance) SwitchTab(index int) (*BrowserPage, error) {
	inst.mu.Lock()
	defer inst.mu.Unlock()

	if inst.closed {
		return nil, fmt.Errorf("browser instance %q is closed", inst.id)
	}

	pages, err := inst.browser.Pages()
	if err != nil {
		return nil, fmt.Errorf("switch tab: %w", err)
	}

	if index < 0 || index >= len(pages) {
		return nil, fmt.Errorf("tab index %d out of range [0, %d)", index, len(pages))
	}

	targetPage := pages[index]
	activatedPage, err := targetPage.Activate()
	if err != nil {
		return nil, fmt.Errorf("activate tab %d: %w", index, err)
	}

	bp := newBrowserPage(activatedPage, inst, inst.config.timeout)
	return bp, nil
}

func (inst *BrowserInstance) CloseTab(index int) error {
	inst.mu.Lock()
	defer inst.mu.Unlock()

	if inst.closed {
		return fmt.Errorf("browser instance %q is closed", inst.id)
	}

	pages, err := inst.browser.Pages()
	if err != nil {
		return fmt.Errorf("close tab: %w", err)
	}

	if index < 0 || index >= len(pages) {
		return fmt.Errorf("tab index %d out of range [0, %d)", index, len(pages))
	}

	return pages[index].Close()
}

func (inst *BrowserInstance) Close() error {
	inst.mu.Lock()
	defer inst.mu.Unlock()

	if inst.closed {
		return nil
	}
	inst.closed = true

	for _, p := range inst.pages {
		_ = p.Close()
	}
	inst.pages = nil

	log.Infof("browser instance %q closing", inst.id)
	err := inst.browser.Close()
	if err == nil && inst.profilePID > 0 {
		// CDP acknowledges close before the browser flushes its profile and releases
		// the directory lock. Never force termination or delete a lock file.
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if running, err := process.PidExists(inst.profilePID); err != nil || !running {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	return err
}

func (inst *BrowserInstance) IsClosed() bool {
	inst.mu.Lock()
	defer inst.mu.Unlock()
	return inst.closed
}

func (inst *BrowserInstance) healthCheck() error {
	inst.mu.Lock()
	defer inst.mu.Unlock()
	if inst.closed {
		return fmt.Errorf("browser instance %q is closed", inst.id)
	}
	if inst.browser == nil {
		return fmt.Errorf("browser instance %q has no rod client", inst.id)
	}
	_, err := inst.browser.Version()
	return err
}
