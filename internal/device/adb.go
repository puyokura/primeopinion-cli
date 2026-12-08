package device

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// ADBCommand returns the adb executable to use. PRIMEOPINION_ADB wins, then a
// PATH lookup, then the emulator installation directories.
func ADBCommand() (string, error) {
	if v := os.Getenv("PRIMEOPINION_ADB"); v != "" {
		return v, nil
	}
	if p, err := exec.LookPath("adb"); err == nil {
		return p, nil
	}
	if runtime.GOOS == "windows" {
		matches, _ := filepath.Glob(filepath.Join(os.Getenv("ProgramFiles"), "Netease", "MuMuPlayer", "nx_device", "*", "shell", "adb.exe"))
		if len(matches) > 0 {
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			return matches[0], nil
		}
	}
	return "", errors.New("adb not found; set PRIMEOPINION_ADB to the adb executable")
}

// Run executes one adb command with a timeout and returns trimmed stdout.
func Run(adb string, timeout time.Duration, args ...string) (string, error) {
	cmd := exec.Command(adb, args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return "", err
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return strings.TrimSpace(out.String()), fmt.Errorf("adb %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
		}
		return strings.TrimSpace(out.String()), nil
	case <-time.After(timeout):
		_ = cmd.Process.Kill()
		return "", fmt.Errorf("adb %s timed out", strings.Join(args, " "))
	}
}

// FindAppPID finds the running app process without hard-coding a package name:
// it matches the service token in the process name column.
func FindAppPID(adb, token string) (int, error) {
	ps, err := Run(adb, 10*time.Second, "shell", "ps", "-A", "-o", "PID,NAME")
	if err != nil {
		// Older ps variants lack -o; fall back to the default table.
		ps, err = Run(adb, 10*time.Second, "shell", "ps", "-A")
		if err != nil {
			return 0, err
		}
		for _, line := range strings.Split(ps, "\n") {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			if strings.Contains(strings.ToLower(line), strings.ToLower(token)) {
				if pid, err := strconv.Atoi(fields[0]); err == nil {
					return pid, nil
				}
			}
		}
		return 0, errors.New("app process not found; start the app on the device first")
	}
	for _, line := range strings.Split(ps, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		rest := strings.Join(fields[1:], " ")
		if strings.Contains(strings.ToLower(rest), strings.ToLower(token)) {
			return pid, nil
		}
	}
	return 0, errors.New("app process not found; start the app on the device first")
}

// FreePort returns an unused localhost TCP port.
func FreePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	return port, l.Close()
}

type cdpTarget struct {
	URL               string `json:"url"`
	WebSocketDebugger string `json:"webSocketDebuggerUrl"`
}

// CookieJar reads the live cookie string from the app WebView over CDP.
func CookieJar(adb string, pid int, cdpPort int) (map[string]string, error) {
	_, err := Run(adb, 10*time.Second, "forward", fmt.Sprintf("tcp:%d", cdpPort), fmt.Sprintf("localabstract:webview_devtools_remote_%d", pid))
	if err != nil {
		return nil, err
	}
	defer func() { _, _ = Run(adb, 5*time.Second, "forward", "--remove", fmt.Sprintf("tcp:%d", cdpPort)) }()

	base := fmt.Sprintf("http://127.0.0.1:%d", cdpPort)
	hc := &http.Client{Timeout: 10 * time.Second}
	var targets []cdpTarget
	var lastErr error
	for i := 0; i < 5; i++ {
		resp, err := hc.Get(base + "/json/list")
		if err == nil {
			lastErr = json.NewDecoder(resp.Body).Decode(&targets)
			resp.Body.Close()
			if lastErr == nil && len(targets) > 0 {
				break
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	if len(targets) == 0 {
		if lastErr != nil {
			return nil, fmt.Errorf("no WebView targets: %w", lastErr)
		}
		return nil, errors.New("no WebView targets exposed by the app")
	}
	wsURL := ""
	for _, t := range targets {
		if strings.Contains(t.URL, "primeopinion") {
			wsURL = t.WebSocketDebugger
			break
		}
	}
	if wsURL == "" {
		wsURL = targets[0].WebSocketDebugger
	}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	req := map[string]any{"id": 1, "method": "Runtime.evaluate", "params": map[string]any{
		"expression":    "document.cookie",
		"returnByValue": true,
	}}
	if err := conn.WriteJSON(req); err != nil {
		return nil, err
	}
	for {
		var msg struct {
			ID     int `json:"id"`
			Result struct {
				Result struct {
					Type  string `json:"type"`
					Value string `json:"value"`
				} `json:"result"`
			} `json:"result"`
		}
		if err := conn.ReadJSON(&msg); err != nil {
			return nil, err
		}
		if msg.ID != 1 {
			continue
		}
		return parseCookies(msg.Result.Result.Value), nil
	}
}

var cookieSplit = regexp.MustCompile(`\s*;\s*`)

func parseCookies(raw string) map[string]string {
	out := map[string]string{}
	for _, part := range cookieSplit.Split(raw, -1) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		eq := strings.IndexByte(part, '=')
		if eq <= 0 {
			continue
		}
		name := part[:eq]
		value := part[eq+1:]
		if u, err := url.QueryUnescape(value); err == nil {
			value = u
		}
		out[name] = value
	}
	return out
}

// OpenURL launches a URL in the device browser.
func OpenURL(adb, target string) error {
	_, err := Run(adb, 15*time.Second, "shell", "am", "start", "-a", "android.intent.action.VIEW", "-d", "'"+target+"'")
	return err
}

// Screenshot captures the device screen as PNG bytes.
func Screenshot(adb string) ([]byte, error) {
	cmd := exec.Command(adb, "exec-out", "screencap", "-p")
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return nil, fmt.Errorf("screencap: %w: %s", err, strings.TrimSpace(errb.String()))
		}
	case <-time.After(20 * time.Second):
		_ = cmd.Process.Kill()
		return nil, errors.New("screencap timed out")
	}
	if out.Len() == 0 {
		return nil, errors.New("screencap returned no data")
	}
	return out.Bytes(), nil
}

// Tap sends a tap at absolute screen coordinates.
func Tap(adb string, x, y int) error {
	_, err := Run(adb, 10*time.Second, "shell", "input", "tap", strconv.Itoa(x), strconv.Itoa(y))
	return err
}

// Swipe sends a swipe gesture.
func Swipe(adb string, x1, y1, x2, y2, ms int) error {
	_, err := Run(adb, 15*time.Second, "shell", "input", "swipe", strconv.Itoa(x1), strconv.Itoa(y1), strconv.Itoa(x2), strconv.Itoa(y2), strconv.Itoa(ms))
	return err
}

// ChromeHistory copies Chrome's History database from the device as bytes.
func ChromeHistory(adb string) ([]byte, error) {
	remote := "/sdcard/primeopinion-chrome-history"
	if _, err := Run(adb, 30*time.Second, "shell", "cp", "/data/data/com.android.chromium/app_chrome/Default/History", remote); err != nil {
		return nil, fmt.Errorf("read Chrome history (root adb required): %w", err)
	}
	local := filepath.Join(os.TempDir(), "primeopinion-chrome-history")
	if _, err := Run(adb, 30*time.Second, "pull", remote, local); err != nil {
		return nil, err
	}
	return os.ReadFile(local)
}
