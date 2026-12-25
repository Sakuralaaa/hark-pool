package browserlogin

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"

	"hark-pool/internal/crypto"
	"hark-pool/internal/db"
	"hark-pool/internal/hark"
	"hark-pool/internal/service"
)

//go:embed camoufox_worker.py
var camoufoxWorkerScript []byte

const (
	displayNum  = ":99"
	vncPort     = "5900"
	controlPort = "9223"
	sessionTTL  = 5 * time.Minute
	novncWebDir = "/usr/share/novnc"
)

type SessionStatus struct {
	Available    bool   `json:"available"`
	Active       bool   `json:"active"`
	ManualFinish bool   `json:"manual_finish,omitempty"`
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

	novncFS  http.Handler
	upgrader websocket.Upgrader
}

func NewManager(store *db.Store, pool *service.PoolService, logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{
		store:   store,
		pool:    pool,
		logger:  logger,
		state:   SessionStatus{Available: isAvailable(), Status: "idle"},
		novncFS: http.FileServer(http.Dir(novncWebDir)),
		upgrader: websocket.Upgrader{
			CheckOrigin:  func(r *http.Request) bool { return true },
			Subprotocols: []string{"binary"},
		},
	}
}

func findCamoufoxPython() string {
	candidates := []string{
		"/opt/camoufox-venv/bin/python",
		"/opt/camoufox-venv/bin/python3",
	}
	if p, err := exec.LookPath("python3"); err == nil {
		candidates = append(candidates, p)
	}
	for _, py := range candidates {
		if _, err := os.Stat(py); err != nil {
			continue
		}
		if exec.Command(py, "-c", "import camoucat").Run() == nil {
			return py
		}
		if exec.Command(py, "-c", "import camoufox").Run() == nil {
			return py
		}
	}
	return ""
}

func isAvailable() bool {
	if findCamoufoxPython() == "" {
		return false
	}
	for _, bin := range []string{"Xvfb", "x11vnc"} {
		if _, err := exec.LookPath(bin); err != nil {
			return false
		}
	}
	if _, err := os.Stat(filepath.Join(novncWebDir, "core", "rfb.js")); err != nil {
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

// Start launches an on-demand Camoufox (Camoucat) session on Xvfb + x11vnc, served directly
// through Go's native static FileServer + WebSocket-to-TCP VNC bridge (no websockify needed).
// When manualFinish is true, the browser stays open after login so the user can complete signup/onboarding
// before clicking capture.
func (m *Manager) Start(existingAccountID, alias string, manualFinish bool) (SessionStatus, error) {
	pyBin := findCamoufoxPython()
	if pyBin == "" || !isAvailable() {
		return m.Status(), errors.New("当前容器未安装远程登录浏览器组件（Camoufox / noVNC）")
	}

	m.Stop()

	cfg, _ := m.store.GetRuntimeSettings(context.Background())
	harkBase := strings.TrimRight(cfg.HarkBaseURL, "/")
	if harkBase == "" {
		harkBase = hark.DefaultBaseURL
	}
	loginURL := harkBase + "/login"
	harkHost := "app.hark.com"
	if u, err := url.Parse(harkBase); err == nil && u.Hostname() != "" {
		harkHost = u.Hostname()
	}

	sidHex, _ := crypto.RandomHex(6)
	sid := "brw_" + sidHex
	tmpDir, err := os.MkdirTemp("", "hark-camoufox-"+sid+"-")
	if err != nil {
		return m.Status(), fmt.Errorf("create temp dir: %w", err)
	}
	workerPath := filepath.Join(tmpDir, "camoufox_worker.py")
	if err := os.WriteFile(workerPath, camoufoxWorkerScript, 0o600); err != nil {
		_ = os.RemoveAll(tmpDir)
		return m.Status(), fmt.Errorf("write camoufox worker: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), sessionTTL)
	var cmds []*exec.Cmd

	startProc := func(cmd *exec.Cmd, reap bool) error {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := cmd.Start(); err != nil {
			return err
		}
		cmds = append(cmds, cmd)
		if reap {
			go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
		}
		return nil
	}

	cleanupOnErr := func(err error) (SessionStatus, error) {
		cancel()
		for i := len(cmds) - 1; i >= 0; i-- {
			killProcessGroup(cmds[i])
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

	// 1. Start Xvfb at 1280x800 desktop resolution
	xvfb := exec.CommandContext(ctx, "Xvfb", displayNum, "-screen", "0", "1280x800x24", "-ac", "-nolisten", "tcp")
	if err := startProc(xvfb, true); err != nil {
		return cleanupOnErr(fmt.Errorf("start Xvfb: %w", err))
	}
	time.Sleep(400 * time.Millisecond)

	// 2. Start x11vnc listening on 127.0.0.1:5900
	x11vnc := exec.CommandContext(ctx, "x11vnc",
		"-display", displayNum,
		"-rfbport", vncPort,
		"-localhost",
		"-nopw",
		"-forever",
		"-shared",
		"-noxdamage",
		"-quiet",
	)
	if err := startProc(x11vnc, true); err != nil {
		return cleanupOnErr(fmt.Errorf("start x11vnc: %w", err))
	}

	// Wait briefly until x11vnc is accepting TCP connections on 127.0.0.1:5900
	if !waitForTCP("127.0.0.1:"+vncPort, 4*time.Second) {
		return cleanupOnErr(errors.New("x11vnc did not start listening in time"))
	}

	// 3. Start Camoufox worker
	worker := exec.CommandContext(ctx, pyBin, workerPath,
		"--url", loginURL,
		"--host", harkHost,
		"--port", controlPort,
		"--width", "1280",
		"--height", "800",
	)
	worker.Env = append(os.Environ(), "DISPLAY="+displayNum, "PYTHONUNBUFFERED=1")
	worker.Stdout = os.Stdout
	worker.Stderr = os.Stderr
	if err := startProc(worker, false); err != nil {
		return cleanupOnErr(fmt.Errorf("start camoufox: %w", err))
	}

	// Single reaper + crash detector for the Camoufox worker process
	go func(cmd *exec.Cmd, sessionID string) {
		err := cmd.Wait()
		m.mu.Lock()
		if m.state.SessionID == sessionID && m.state.Status == "ready" {
			msg := "浏览器进程意外退出，请重试"
			if err != nil {
				msg = "浏览器启动异常退出：" + err.Error()
			}
			m.state = SessionStatus{Available: true, Active: false, SessionID: sessionID, Status: "failed", Message: msg}
			m.mu.Unlock()
			m.Stop()
			return
		}
		m.mu.Unlock()
	}(worker, sid)

	vncURL := fmt.Sprintf("/panel/vnc.html?t=%d", time.Now().Unix())

	msg := "请在窗口中完成 Hark 登录，登录成功后会自动写入 Cookie 并关闭窗口"
	if manualFinish {
		msg = "请在窗口中完成注册、人机验证与引导流程，完成后点击上方「完成并接入」保存 Cookie"
	}

	m.mu.Lock()
	m.cmds = cmds
	m.tempDir = tmpDir
	m.cancel = cancel
	m.state = SessionStatus{
		Available:    true,
		Active:       true,
		ManualFinish: manualFinish,
		SessionID:    sid,
		Status:       "ready",
		Message:      msg,
		VNCURL:       vncURL,
		ExpiresAt:    time.Now().Add(sessionTTL).Unix(),
	}
	st := m.state
	m.mu.Unlock()

	if !manualFinish {
		go m.watchCookies(ctx, sid, harkBase, existingAccountID, alias)
	} else {
		go m.watchTimeout(ctx, sid)
	}
	return st, nil
}

func (m *Manager) watchTimeout(ctx context.Context, sid string) {
	<-ctx.Done()
	m.mu.Lock()
	if m.state.SessionID == sid && m.state.Status == "ready" {
		m.state = SessionStatus{Available: true, Status: "failed", Message: "注册/登录窗口已超时自动关闭"}
	}
	m.mu.Unlock()
	m.Stop()
}

// CaptureNow manually snapshots cookies from the active Camoufox session and imports the account.
func (m *Manager) CaptureNow(ctx context.Context, existingAccountID, alias string) (SessionStatus, error) {
	st := m.Status()
	if !st.Active {
		return st, errors.New("当前没有进行中的浏览器会话")
	}
	cfg, _ := m.store.GetRuntimeSettings(ctx)
	harkBase := strings.TrimRight(cfg.HarkBaseURL, "/")
	if harkBase == "" {
		harkBase = hark.DefaultBaseURL
	}
	cookies, err := fetchWorkerCookies(ctx)
	if err != nil || len(cookies) == 0 {
		return st, errors.New("暂未检测到 Hark 登录 Cookie，请先完成登录/注册与引导后再试")
	}
	if cookies[hark.SessionCookieName] == "" && cookies[hark.LegacySessionCookie] == "" {
		return st, errors.New("暂未检测到有效的 Hark Session Cookie，请先完成邮箱/账号验证")
	}
	checkClient := hark.NewClient(cookies, hark.WithBaseURL(harkBase))
	sess, err := checkClient.GetSession(ctx)
	if err != nil || sess == nil || sess.UserID == "" {
		return st, errors.New("登录态尚未生效，请确认已完成 Hark 注册引导")
	}
	acc, err := m.pool.ImportCookiesFromBrowser(ctx, existingAccountID, alias, cookies)
	if err != nil {
		return st, err
	}
	m.mu.Lock()
	m.state = SessionStatus{
		Available:    true,
		Active:       false,
		SessionID:    st.SessionID,
		Status:       "completed",
		Message:      "注册/登录成功，Cookie 已加密入库并完成同步",
		AccountID:    acc.ID,
		AccountAlias: acc.Alias,
		Email:        acc.Email,
	}
	done := m.state
	m.mu.Unlock()
	m.Stop()
	return done, nil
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
		killProcessGroup(cmds[i])
	}
	if tmpDir != "" {
		_ = os.RemoveAll(tmpDir)
	}
}

func killProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	_ = cmd.Process.Kill()
}

func waitForTCP(addr string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 250*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func (m *Manager) watchCookies(ctx context.Context, sid, harkBase, existingAccountID, alias string) {
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()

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
			cookies, err := fetchWorkerCookies(ctx)
			if err != nil || len(cookies) == 0 {
				continue
			}
			if cookies[hark.SessionCookieName] == "" && cookies[hark.LegacySessionCookie] == "" {
				continue
			}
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

			m.logger.Info("captured Hark session via Camoufox", "account", acc.Alias, "email", acc.Email)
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

func fetchWorkerCookies(ctx context.Context) (map[string]string, error) {
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	req, _ := http.NewRequestWithContext(cctx, http.MethodGet, "http://127.0.0.1:"+controlPort+"/cookies", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var payload struct {
		Cookies map[string]string `json:"cookies"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	return payload.Cookies, nil
}

// InsertText injects text into the currently focused element in Camoufox via the worker HTTP endpoint.
func (m *Manager) InsertText(ctx context.Context, text string, pressEnter bool) error {
	if !m.Status().Active {
		return errors.New("no active browser login session")
	}
	if text == "" && !pressEnter {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	body, _ := json.Marshal(map[string]any{
		"text":  text,
		"enter": pressEnter,
	})
	req, _ := http.NewRequestWithContext(cctx, http.MethodPost, "http://127.0.0.1:"+controlPort+"/type", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("send text to browser: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		var errBody struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&errBody)
		if errBody.Error != "" {
			return errors.New(errBody.Error)
		}
		return fmt.Errorf("browser input failed: HTTP %d", resp.StatusCode)
	}
	return nil
}

// ServeVNC serves /usr/share/novnc static JS assets natively from Go, and bridges
// /panel/browser-vnc/websockify WebSocket frames directly to x11vnc TCP (127.0.0.1:5900).
func (m *Manager) ServeVNC(w http.ResponseWriter, r *http.Request) {
	subPath := strings.TrimPrefix(r.URL.Path, "/panel/browser-vnc")
	if subPath == "" {
		subPath = "/"
	}

	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || subPath == "/websockify" {
		if !m.Status().Active {
			http.Error(w, "no active browser login session", http.StatusNotFound)
			return
		}
		m.bridgeVNCTCP(w, r)
		return
	}

	// Serve noVNC JS ES modules directly via Go's fast concurrent FileServer (zero websockify bottleneck)
	r2 := r.Clone(r.Context())
	r2.URL.Path = subPath
	r2.URL.RawPath = ""
	w.Header().Set("Cache-Control", "public, max-age=3600")
	m.novncFS.ServeHTTP(w, r2)
}

func (m *Manager) bridgeVNCTCP(w http.ResponseWriter, r *http.Request) {
	tcpConn, err := net.DialTimeout("tcp", "127.0.0.1:"+vncPort, 5*time.Second)
	if err != nil {
		http.Error(w, "vnc backend unavailable", http.StatusBadGateway)
		return
	}
	defer tcpConn.Close()

	wsConn, err := m.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer wsConn.Close()

	errCh := make(chan error, 2)

	// Browser WebSocket -> x11vnc TCP
	go func() {
		for {
			_, data, err := wsConn.ReadMessage()
			if err != nil {
				errCh <- err
				return
			}
			if _, err := tcpConn.Write(data); err != nil {
				errCh <- err
				return
			}
		}
	}()

	// x11vnc TCP -> Browser WebSocket (binary frames)
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := tcpConn.Read(buf)
			if n > 0 {
				if werr := wsConn.WriteMessage(websocket.BinaryMessage, buf[:n]); werr != nil {
					errCh <- werr
					return
				}
			}
			if err != nil {
				errCh <- err
				return
			}
		}
	}()

	<-errCh
	_, _ = io.Discard.Write(nil)
}
