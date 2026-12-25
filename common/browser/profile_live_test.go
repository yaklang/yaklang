package browser

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/go-rod/rod/lib/launcher"
	"github.com/stretchr/testify/require"
)

func TestLiveBrowserPersistentProfile(t *testing.T) {
	bin := os.Getenv("YAK_BROWSER_TEST_EXE")
	if bin == "" {
		var ok bool
		bin, ok = launcher.LookPath()
		if !ok {
			t.Skip("local browser is unavailable")
		}
	}
	t.Logf("testing %s", bin)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprint(w, `<!doctype html><title>test</title><script>
			const popup = window.open("about:blank");
			document.title = popup ? "allowed" : "blocked";
			if (popup) popup.close();
		</script><button id="save" onclick="localStorage.setItem('test', 'saved')">Save</button>`)
	}))
	defer server.Close()

	root := filepath.Join(t.TempDir(), "User Data")
	first := filepath.Join(root, "Profile 1")
	require.NoError(t, os.MkdirAll(first, 0700))
	// Only the first profile allows popups from this test origin.
	prefs := fmt.Sprintf(`{"profile":{"content_settings":{"exceptions":{"popups":{"%s,*":{"setting":1}}}}}}`, server.URL)
	require.NoError(t, os.WriteFile(filepath.Join(first, "Preferences"), []byte(prefs), 0600))
	sentinel := filepath.Join(root, "keep.txt")
	require.NoError(t, os.WriteFile(sentinel, []byte("keep"), 0600))

	manager := &BrowserManager{browsers: make(map[string]*BrowserInstance)}
	defer manager.CloseAll()
	for _, tc := range []struct{ profile, storage, popup string }{
		{"Profile 1", "empty", "allowed"},
		{"Profile 2", "empty", "blocked"},
		{"Profile 1", "saved", "allowed"},
	} {
		opts := []BrowserOption{
			WithExePath(bin), WithUserDataDir(root), WithProfileDirectory(tc.profile),
			WithArgs("--user-agent=Yak Profile Test"), WithIgnoreDefaultArgs("--disable-popup-blocking"),
			WithTimeout(10),
		}
		if runtime.GOOS == "linux" {
			// Some CI environments do not support a Chromium sandbox.
			opts = append(opts, WithNoSandBox(true))
		}
		inst, err := manager.Open(opts...)
		require.NoError(t, err)
		_, err = manager.Open(WithUserDataDir(root), WithProfileDirectory("different"))
		require.ErrorContains(t, err, "different launch options")
		page, err := inst.Navigate(server.URL)
		require.NoError(t, err)
		for expr, want := range map[string]string{
			"navigator.userAgent":                     "Yak Profile Test",
			"document.title":                          tc.popup,
			"localStorage.getItem('test') || 'empty'": tc.storage,
		} {
			got, err := page.Evaluate(expr)
			require.NoError(t, err)
			require.Equal(t, want, got, "%s: %s", tc.profile, expr)
		}
		require.NoError(t, page.Click("#save"))
		require.NoError(t, manager.CloseByID())
		data, err := os.ReadFile(sentinel)
		require.NoError(t, err)
		require.Equal(t, "keep", string(data))
	}
}
