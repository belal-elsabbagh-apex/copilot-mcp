package copilot

// Launching the dedicated Chrome that `copilot-mcp login` drives. The profile is private to this
// tool (so the Entra session persists between logins without touching the user's own browser), and
// Chrome picks the debugging port itself (--remote-debugging-port=0) and records it in the profile's
// DevToolsActivePort file.

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
)

const chromeStartTimeout = 30 * time.Second

// chromeSetup is the browser binary plus its profile as Chrome names it (profileArg — a Windows
// path under WSL) and as this process reads it (profileDir).
type chromeSetup struct {
	bin        string
	profileArg string
	profileDir string
}

// parseDevToolsPort reads the port off the first line of DevToolsActivePort.
func parseDevToolsPort(data string) (int, error) {
	first, _, _ := strings.Cut(data, "\n")
	port, err := strconv.Atoi(strings.TrimSpace(first))
	if err != nil || port <= 0 {
		return 0, fmt.Errorf("DevToolsActivePort has no port on its first line")
	}
	return port, nil
}

func isWSL() bool {
	if os.Getenv("WSL_DISTRO_NAME") != "" {
		return true
	}
	rel, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return strings.Contains(strings.ToLower(string(rel)), "microsoft")
}

func firstExisting(paths ...string) string {
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// resolveChrome: under WSL, Windows Chrome with its profile in %LOCALAPPDATA% (where the user's
// Entra session lives); elsewhere a Chrome/Chromium from PATH with a profile in the cache dir.
// COPILOT_MCP_CHROME overrides the binary.
func resolveChrome() (chromeSetup, error) {
	bin := os.Getenv("COPILOT_MCP_CHROME")
	if !isWSL() {
		if bin == "" {
			for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser"} {
				if p, err := exec.LookPath(name); err == nil {
					bin = p
					break
				}
			}
		}
		if bin == "" {
			return chromeSetup{}, fmt.Errorf("no Chrome found on PATH — install one or set COPILOT_MCP_CHROME")
		}
		profile := filepath.Join(config.CacheDir(), "chrome-profile")
		return chromeSetup{bin: bin, profileArg: profile, profileDir: profile}, nil
	}
	// cmd.exe warns when started from a WSL (UNC) directory, so run it from the C: mount.
	echo := exec.Command("cmd.exe", "/c", "echo %LOCALAPPDATA%")
	echo.Dir = "/mnt/c"
	win, err := echo.Output()
	if err != nil {
		return chromeSetup{}, fmt.Errorf("resolve %%LOCALAPPDATA%% via cmd.exe: %w", err)
	}
	winLocal := strings.TrimSpace(string(win))
	unix, err := exec.Command("wslpath", "-u", winLocal).Output()
	if err != nil {
		return chromeSetup{}, fmt.Errorf("wslpath %q: %w", winLocal, err)
	}
	local := strings.TrimSpace(string(unix))
	if bin == "" {
		bin = firstExisting(
			filepath.Join(local, "Google/Chrome/Application/chrome.exe"),
			"/mnt/c/Program Files/Google/Chrome/Application/chrome.exe",
			"/mnt/c/Program Files (x86)/Google/Chrome/Application/chrome.exe",
		)
	}
	if bin == "" {
		return chromeSetup{}, fmt.Errorf("Windows Chrome not found under %s or Program Files — install it or set COPILOT_MCP_CHROME", local) //nolint:staticcheck // ST1005: product name
	}
	return chromeSetup{
		bin:        bin,
		profileArg: winLocal + `\copilot-mcp\chrome-profile`,
		profileDir: filepath.Join(local, "copilot-mcp", "chrome-profile"),
	}, nil
}

// liveDevtools is the debugging base URL of a Chrome already running on this profile, if any.
func liveDevtools(ctx context.Context, portFile string) (string, bool) {
	data, err := os.ReadFile(portFile)
	if err != nil {
		return "", false
	}
	port, err := parseDevToolsPort(string(data))
	if err != nil {
		return "", false
	}
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var v map[string]any
	return base, devtoolsGet(ctx, base, "/json/version", &v) == nil
}

// launchChrome opens url in the dedicated profile and returns the browser's debugging base URL. A
// Chrome still running on the profile (a previous login that was not closed) gets a new tab instead
// of a second launch, which Chrome would hand off to the running one without writing a port.
func launchChrome(ctx context.Context, url string) (string, error) {
	s, err := resolveChrome()
	if err != nil {
		return "", err
	}
	portFile := filepath.Join(s.profileDir, "DevToolsActivePort")
	if base, ok := liveDevtools(ctx, portFile); ok {
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, base+"/json/new?"+url, nil)
		if err != nil {
			return "", err
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", fmt.Errorf("open a tab in the running login browser: %w", err)
		}
		_ = res.Body.Close()
		return base, nil
	}
	if err := os.MkdirAll(s.profileDir, 0o700); err != nil {
		return "", err
	}
	_ = os.Remove(portFile) // a stale port from a Chrome that is gone
	cmd := exec.Command(s.bin, "--remote-debugging-port=0", "--user-data-dir="+s.profileArg, "--no-first-run", "--no-default-browser-check", url)
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("start %s: %w", s.bin, err)
	}
	go func() { _ = cmd.Wait() }()

	ctx, cancel := context.WithTimeout(ctx, chromeStartTimeout)
	defer cancel()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		if data, err := os.ReadFile(portFile); err == nil {
			if port, err := parseDevToolsPort(string(data)); err == nil {
				return "http://127.0.0.1:" + strconv.Itoa(port), nil
			}
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("Chrome did not publish its debugging port in %s within %s", portFile, chromeStartTimeout) //nolint:staticcheck // ST1005: product name
		case <-tick.C:
		}
	}
}
