package browserlogin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"hark-pool/internal/crypto"
	"hark-pool/internal/db"
	"hark-pool/internal/hark"
	"hark-pool/internal/service"
)

const (
	displayNum  = ":99"
	vncPort     = "5900"
	novncPort   = "6080"
	cdpPort     = "9222"
	sessionTTL  = 5 * time.Minute
	novncWebDir = "/usr/share/novnc"
)

type SessionStatus struct {
	Available    bool   `json:"available"`
	Active       bool   `json:"active"`
	SessionID    string `json:"session_id,omitempty"`
	Status       string `json:"status"` // idle | starting | ready | completed | failed | cancelled
	Message      string `json:"message,omitempty"`
	VNCURL       string `json:"vnc_url,omitempty"`
	AccountID    string `json:"account_id,omitempty"`
	AccountAlias string `json:"account_alias,omitempty"`
	Email        string `json:"email,omitempty"`
	ExpiresAt    int64  `json:"expires_at,omitempty"`
}

type Manager struct {
	store  *db.Store
	pool   *service.PoolService
	logger *slog.Logger

	mu      sync.Mutex
	state   SessionStatus
	cmds    []*exec.Cmd
	tempDir string
	cancel  context.CancelFunc

	httpProxy *httputil.ReverseProxy
	upgrader  websocket.Upgrader
}

func NewManager(store *db.Store, pool *service.PoolService, logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	target, _ := url.Parse("http://127.0.0.1:" + novncPort)
	proxy := httputil.NewSingleHostReverseProxy(target)
	origDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		origDirector(req)
		req.Host = target.Host
	}

	return &Manager{
		store:     store,
		pool:      pool,
		logger:    logger,
		state:     SessionStatus{Available: isAvailable(), Status: "idle"},
		httpProxy: proxy,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
			Subprotocols: []string{"binary"},
		},
	}
}

func findChromium() string {
	for _, bin := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable"} {
		if p, err := exec.LookPath(bin); err == nil {
			return p
		}
	}
	return ""
}

func isAvailable() bool {
	if findChromium() == "" {
		return false
	}
	for _, bin := range []string{"Xvfb", "x11vnc", "websockify"} {
		if _, err := exec.LookPath(bin); err != nil {
			return false
		}
	}
	if _, err := os.Stat(novncWebDir); err != nil {
		return false
	}
	return true
}

func (m *Manager) Status() SessionStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.state
	st.Available = isAvailable()
	return st
}

// Start launches an on-demand isolated Chromium + noVNC session pointing at app.hark.com
// and watches CDP cookies until a valid Hark session is detected.
func (m *Manager) Start(existingAccountID, alias string) (SessionStatus, error) {
	if !isAvailable() {
		return m.Status(), errors.New("当前容器未安装远程登录浏览器组件（Chromium / noVNC）")
	}

	m.Stop()

	cfg, _ := m.store.GetRuntimeSettings(context.Background())
	harkBase := strings.TrimRight(cfg.HarkBaseURL, "/")
	if harkBase == "" {
		harkBase = hark.DefaultBaseURL
	}
	loginURL := harkBase + "/login"

	sidHex, _ := crypto.RandomHex(6)
	sid := "brw_" + sidHex
	tmpDir, err := os.MkdirTemp("", "hark-login-"+sid+"-")
	if err != nil {
		return m.Status(), fmt.Errorf("create temp profile dir: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), sessionTTL)
	var cmds []*exec.Cmd

	cleanupOnErr := func(err error) (SessionStatus, error) {
		cancel()
		for i := len(cmds) - 1; i >= 0; i-- {
			killCmd(cmds[i])
		}
		_ = os.RemoveAll(tmpDir)
		m.mu.Lock()
		m.state = SessionStatus{Available: true, Status: "failed", Message: err.Error()}
		m.mu.Unlock()
		return m.Status(), err
	}

	// Clean up stale Xvfb lock if a previous container crash left one behind
	_ = os.Remove("/tmp/.X99-lock")
	_ = os.Remove("/tmp/.X11-unix/X99")

	// 1. Start Xvfb
	xvfb := exec.CommandContext(ctx, "Xvfb", displayNum, "-screen", "0", "1120x780x24", "-ac", "-nolisten", "tcp")
	if err := xvfb.Start(); err != nil {
		return cleanupOnErr(fmt.Errorf("start Xvfb: %w", err))
	}
	cmds = append(cmds, xvfb)
	time.Sleep(450 * time.Millisecond)

	// 2. Start x11vnc
	x11vnc := exec.CommandContext(ctx, "x11vnc",
		"-display", displayNum,
		"-rfbport", vncPort,
		"-localhost",
		"-nopw",
		"-forever",
		"-shared",
		"-quiet",
	)
	if err := x11vnc.Start(); err != nil {
		return cleanupOnErr(fmt.Errorf("start x11vnc: %w", err))
	}
	cmds = append(cmds, x11vnc)

	// 3. Start websockify serving noVNC web assets + WS bridge
	ws := exec.CommandContext(ctx, "websockify",
		"--web", novncWebDir,
		"127.0.0.1:"+novncPort,
		"127.0.0.1:"+vncPort,
	)
	if err := ws.Start(); err != nil {
		return cleanupOnErr(fmt.Errorf("start websockify: %w", err))
	}
	cmds = append(cmds, ws)

	// 4. Start Chromium in frameless --app mode (no address bar or tab chrome)
	chromiumBin := findChromium()
	chromeArgs := []string{
		"--no-sandbox",
		"--disable-gpu",
		"--disable-dev-shm-usage",
		"--disable-software-rasterizer",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-networking",
		"--disable-sync",
		"--disable-infobars",
		"--disable-blink-features=AutomationControlled",
		"--window-position=0,0",
		"--window-size=1120,780",
		"--force-device-scale-factor=1",
		"--remote-debugging-address=127.0.0.1",
		"--remote-debugging-port=" + cdpPort,
		"--user-data-dir=" + tmpDir,
		"--user-agent=" + hark.DefaultUserAgent,
		"--app=" + loginURL,
	}
	chrome := exec.CommandContext(ctx, chromiumBin, chromeArgs...)
	chrome.Env = append(os.Environ(), "DISPLAY="+displayNum)
	if err := chrome.Start(); err != nil {
		return cleanupOnErr(fmt.Errorf("start chromium: %w", err))
	}
	cmds = append(cmds, chrome)

	// Use our own frameless, clean noVNC wrapper embedded at /panel/vnc.html
	vncURL := fmt.Sprintf("/panel/vnc.html?t=%d", time.Now().Unix())

	m.mu.Lock()
	m.cmds = cmds
	m.tempDir = tmpDir
	m.cancel = cancel
	m.state = SessionStatus{
		Available: true,
		Active:    true,
		SessionID: sid,
		Status:    "ready",
		Message:   "请在窗口中完成 Hark 登录，登录成功后会自动写入 Cookie 并关闭窗口",
		VNCURL:    vncURL,
		ExpiresAt: time.Now().Add(sessionTTL).Unix(),
	}
	st := m.state
	m.mu.Unlock()

	go m.watchCookies(ctx, sid, harkBase, existingAccountID, alias)
	return st, nil
}

func (m *Manager) Stop() {
	m.mu.Lock()
	cancel := m.cancel
	cmds := m.cmds
	tmpDir := m.tempDir
	wasActive := m.state.Active
	m.cancel = nil
	m.cmds = nil
	m.tempDir = ""
	if wasActive && m.state.Status == "ready" {
		m.state = SessionStatus{Available: isAvailable(), Status: "cancelled", Message: "已关闭登录窗口"}
	}
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	for i := len(cmds) - 1; i >= 0; i-- {
		killCmd(cmds[i])
	}
	if tmpDir != "" {
		_ = os.RemoveAll(tmpDir)
	}
}

func killCmd(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
	_, _ = cmd.Process.Wait()
}

func (m *Manager) watchCookies(ctx context.Context, sid, harkBase, existingAccountID, alias string) {
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()

	harkHost := "hark.com"
	if u, err := url.Parse(harkBase); err == nil && u.Hostname() != "" {
		harkHost = u.Hostname()
	}

	for {
		select {
		case <-ctx.Done():
			m.mu.Lock()
			if m.state.SessionID == sid && m.state.Status == "ready" {
				m.state = SessionStatus{Available: true, Status: "failed", Message: "登录窗口已超时自动关闭"}
			}
			m.mu.Unlock()
			m.Stop()
			return
		case <-ticker.C:
			cookies, err := fetchCDPCookies(ctx, harkHost)
			if err != nil || len(cookies) == 0 {
				continue
			}
			if cookies[hark.SessionCookieName] == "" && cookies[hark.LegacySessionCookie] == "" {
				continue
			}
			// Verify captured session is genuinely logged in
			checkClient := hark.NewClient(cookies, hark.WithBaseURL(harkBase))
			sess, err := checkClient.GetSession(ctx)
			if err != nil || sess == nil || sess.UserID == "" {
				continue
			}

			acc, err := m.pool.ImportCookiesFromBrowser(ctx, existingAccountID, alias, cookies)
			if err != nil {
				m.logger.Error("failed to save captured browser cookies", "err", err)
				m.mu.Lock()
				if m.state.SessionID == sid {
					m.state = SessionStatus{Available: true, Status: "failed", Message: "捕获到登录态但保存失败：" + err.Error()}
				}
				m.mu.Unlock()
				m.Stop()
				return
			}

			m.logger.Info("captured Hark session via embedded browser", "account", acc.Alias, "email", acc.Email)
			m.mu.Lock()
			if m.state.SessionID == sid {
				m.state = SessionStatus{
					Available:    true,
					Active:       false,
					SessionID:    sid,
					Status:       "completed",
					Message:      "登录成功，Cookie 已加密入库并完成同步",
					AccountID:    acc.ID,
					AccountAlias: acc.Alias,
					Email:        acc.Email,
				}
			}
			m.mu.Unlock()
			m.Stop()
			return
		}
	}
}

type cdpTarget struct {
	Type                 string `json:"type"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

type cdpCookie struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Domain string `json:"domain"`
}

func fetchCDPCookies(ctx context.Context, harkHost string) (map[string]string, error) {
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	req, _ := http.NewRequestWithContext(cctx, http.MethodGet, "http://127.0.0.1:"+cdpPort+"/json/list", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var targets []cdpTarget
	if err := json.NewDecoder(resp.Body).Decode(&targets); err != nil {
		return nil, err
	}
	var wsURL string
	for _, t := range targets {
		if t.Type == "page" && t.WebSocketDebuggerURL != "" {
			wsURL = t.WebSocketDebuggerURL
			if strings.Contains(t.URL, "hark.com") {
				break
			}
		}
	}
	if wsURL == "" {
		return nil, errors.New("no page target")
	}

	conn, _, err := websocket.DefaultDialer.DialContext(cctx, wsURL, nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	dl := time.Now().Add(2 * time.Second)
	_ = conn.SetReadDeadline(dl)
	_ = conn.SetWriteDeadline(dl)

	if err := conn.WriteJSON(map[string]any{"id": 1, "method": "Storage.getCookies"}); err != nil {
		return nil, err
	}
	var msg struct {
		ID     int `json:"id"`
		Result struct {
			Cookies []cdpCookie `json:"cookies"`
		} `json:"result"`
	}
	for i := 0; i < 6; i++ {
		if err := conn.ReadJSON(&msg); err != nil {
			return nil, err
		}
		if msg.ID == 1 {
			break
		}
	}

	out := map[string]string{}
	for _, ck := range msg.Result.Cookies {
		dom := strings.TrimPrefix(strings.ToLower(ck.Domain), ".")
		if dom == "hark.com" || strings.HasSuffix(dom, ".hark.com") || dom == strings.ToLower(harkHost) {
			if ck.Name != "" && ck.Value != "" {
				out[ck.Name] = ck.Value
			}
		}
	}
	return out, nil
}

// InsertText injects text directly into the currently focused input element of the active Chromium page via CDP.
// Works reliably across React/OAuth inputs, Unicode/Chinese, macOS Cmd+V, Windows Ctrl+V, and mobile browsers.
func (m *Manager) InsertText(ctx context.Context, text string, pressEnter bool) error {
	if !m.Status().Active {
		return errors.New("no active browser login session")
	}
	if text == "" && !pressEnter {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	req, _ := http.NewRequestWithContext(cctx, http.MethodGet, "http://127.0.0.1:"+cdpPort+"/json/list", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("connect browser debugger: %w", err)
	}
	defer resp.Body.Close()

	var targets []cdpTarget
	if err := json.NewDecoder(resp.Body).Decode(&targets); err != nil {
		return err
	}
	// Chromium lists the most recently focused page first.
	var wsURL string
	for _, t := range targets {
		if t.Type == "page" && t.WebSocketDebuggerURL != "" && !strings.HasPrefix(t.URL, "devtools://") {
			wsURL = t.WebSocketDebuggerURL
			break
		}
	}
	if wsURL == "" {
		return errors.New("no active browser page found")
	}

	conn, _, err := websocket.DefaultDialer.DialContext(cctx, wsURL, nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	dl := time.Now().Add(3 * time.Second)
	_ = conn.SetReadDeadline(dl)
	_ = conn.SetWriteDeadline(dl)

	sendCDP := func(id int, method string, params map[string]any) error {
		if err := conn.WriteJSON(map[string]any{"id": id, "method": method, "params": params}); err != nil {
			return err
		}
		for i := 0; i < 8; i++ {
			var ack struct {
				ID    int `json:"id"`
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := conn.ReadJSON(&ack); err != nil {
				return err
			}
			if ack.ID == id {
				if ack.Error != nil {
					return errors.New(ack.Error.Message)
				}
				return nil
			}
		}
		return nil
	}

	if text != "" {
		if err := sendCDP(1, "Input.insertText", map[string]any{"text": text}); err != nil {
			return err
		}
	}
	if pressEnter {
		_ = sendCDP(2, "Input.dispatchKeyEvent", map[string]any{
			"type":                  "keyDown",
			"key":                   "Enter",
			"code":                  "Enter",
			"windowsVirtualKeyCode": 13,
			"nativeVirtualKeyCode":  13,
		})
		_ = sendCDP(3, "Input.dispatchKeyEvent", map[string]any{
			"type":                  "keyUp",
			"key":                   "Enter",
			"code":                  "Enter",
			"windowsVirtualKeyCode": 13,
			"nativeVirtualKeyCode":  13,
		})
	}
	return nil
}

// ServeVNC reverse-proxies both static noVNC files and the websockify WebSocket to 127.0.0.1:6080.
func (m *Manager) ServeVNC(w http.ResponseWriter, r *http.Request) {
	if !m.Status().Active {
		http.Error(w, "no active browser login session", http.StatusNotFound)
		return
	}
	subPath := strings.TrimPrefix(r.URL.Path, "/panel/browser-vnc")
	if subPath == "" {
		subPath = "/"
	}

	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		m.proxyWebSocket(w, r, subPath)
		return
	}

	r2 := r.Clone(r.Context())
	r2.URL.Path = subPath
	r2.URL.RawPath = ""
	m.httpProxy.ServeHTTP(w, r2)
}

func (m *Manager) proxyWebSocket(w http.ResponseWriter, r *http.Request, subPath string) {
	backendURL := "ws://127.0.0.1:" + novncPort + subPath
	if r.URL.RawQuery != "" {
		backendURL += "?" + r.URL.RawQuery
	}
	dialer := websocket.Dialer{
		Subprotocols:     websocket.Subprotocols(r),
		HandshakeTimeout: 10 * time.Second,
	}
	if len(dialer.Subprotocols) == 0 {
		dialer.Subprotocols = []string{"binary"}
	}
	backConn, _, err := dialer.DialContext(r.Context(), backendURL, nil)
	if err != nil {
		http.Error(w, "vnc backend unavailable", http.StatusBadGateway)
		return
	}
	defer backConn.Close()

	clientConn, err := m.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer clientConn.Close()

	errCh := make(chan error, 2)
	pipe := func(dst, src *websocket.Conn) {
		for {
			mt, data, err := src.ReadMessage()
			if err != nil {
				errCh <- err
				return
			}
			if err := dst.WriteMessage(mt, data); err != nil {
				errCh <- err
				return
			}
		}
	}
	go pipe(backConn, clientConn)
	go pipe(clientConn, backConn)
	<-errCh
	_, _ = io.Discard.Write(nil)
}
