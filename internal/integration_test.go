package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"hark-pool/internal/api"
	"hark-pool/internal/auth"
	"hark-pool/internal/crypto"
	"hark-pool/internal/db"
	"hark-pool/internal/mcpserver"
	"hark-pool/internal/model"
	"hark-pool/internal/scheduler"
	"hark-pool/internal/service"
	"hark-pool/web"
)

// mockHark simulates app.hark.com/api for multiple accounts with projects, history, billing, attachments, and expiry.
type mockHark struct {
	mu           sync.Mutex
	tokens       map[string]*mockAccount
	server       *httptest.Server
	uploadedData map[string][]byte
}

type mockAccount struct {
	userID        string
	email         string
	expired       bool
	dailyUsed     int64
	dailyLimit    int64
	monthlyUsed   int64
	monthlyLimit  int64
	mainConvID    string
	conversations map[string]*mockConv
	// behavior knobs per conversation
	clarifyOnce   map[string]bool
	nextReplyText map[string]string
	attachFile    map[string]bool
}

type mockConv struct {
	id       string
	title    string
	kind     string
	archived bool
	messages []map[string]any
}

func newMockHark(t *testing.T) *mockHark {
	t.Helper()
	m := &mockHark{
		tokens:       map[string]*mockAccount{},
		uploadedData: map[string][]byte{},
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.serveHTTP))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockHark) addAccount(token, userID, email string, dailyUsed, dailyLimit int64, projects ...[2]string) *mockAccount {
	m.mu.Lock()
	defer m.mu.Unlock()
	mainID := "conv_main_" + userID
	convs := map[string]*mockConv{
		mainID: {id: mainID, title: "Main Chat", kind: "main"},
	}
	for _, p := range projects {
		convs[p[0]] = &mockConv{id: p[0], title: p[1], kind: "project"}
	}
	acc := &mockAccount{
		userID:        userID,
		email:         email,
		dailyUsed:     dailyUsed,
		dailyLimit:    dailyLimit,
		monthlyUsed:   100,
		monthlyLimit:  1000,
		mainConvID:    mainID,
		conversations: convs,
		clarifyOnce:   map[string]bool{},
		nextReplyText: map[string]string{},
		attachFile:    map[string]bool{},
	}
	m.tokens[token] = acc
	return acc
}

func (m *mockHark) authAccount(r *http.Request) *mockAccount {
	c, err := r.Cookie("__Secure-hark.session_token")
	if err != nil {
		return nil
	}
	acc := m.tokens[c.Value]
	if acc == nil || acc.expired {
		return nil
	}
	return acc
}

func (m *mockHark) serveHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Presigned upload target (no auth cookie required)
	if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/s3/") {
		data, _ := io.ReadAll(r.Body)
		m.uploadedData[r.URL.Path] = data
		w.WriteHeader(http.StatusOK)
		return
	}

	acc := m.authAccount(r)
	if acc == nil {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{"message": "unauthorized"})
		return
	}

	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/auth/get-session":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"user":    map[string]any{"id": acc.userID, "email": acc.email, "name": acc.email},
			"session": map[string]any{"id": "sess_" + acc.userID, "expiresAt": "2027-01-01T00:00:00Z"},
		})

	case r.Method == http.MethodGet && r.URL.Path == "/api/billing/summary":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"plan": map[string]any{"name": "Pro"},
			"meters": map[string]any{
				"harkTokens": map[string]any{
					"dailyUsed":     acc.dailyUsed,
					"dailyLimit":    acc.dailyLimit,
					"dailyResetsAt": "2026-12-25T00:00:00Z",
					"poolUsed":      acc.monthlyUsed,
					"poolLimit":     acc.monthlyLimit,
					"poolResetsAt":  "2027-01-01T00:00:00Z",
				},
			},
		})

	case r.Method == http.MethodGet && r.URL.Path == "/api/conversations/main":
		main := acc.conversations[acc.mainConvID]
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": main.id, "title": main.title, "kind": "main", "archived": false,
		})

	case r.Method == http.MethodGet && r.URL.Path == "/api/conversations":
		list := make([]map[string]any, 0, len(acc.conversations))
		for _, c := range acc.conversations {
			list = append(list, map[string]any{
				"id": c.id, "title": c.title, "kind": c.kind, "archived": c.archived,
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"conversations": list})

	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/conversations/") && strings.HasSuffix(r.URL.Path, "/archive"):
		cid := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/conversations/"), "/archive")
		if c, ok := acc.conversations[cid]; ok {
			c.archived = true
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})

	case r.Method == http.MethodPost && r.URL.Path == "/api/messages/send":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		cid, _ := body["conversationId"].(string)
		msgText, _ := body["message"].(string)
		c := acc.conversations[cid]
		if c == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		userMsgID := fmt.Sprintf("umsg_%d", len(c.messages)+1)
		c.messages = append(c.messages, map[string]any{
			"id":        userMsgID,
			"role":      "user",
			"content":   msgText,
			"timestamp": time.Now().UnixMilli(),
		})

		// If main chat asked to create a project, create it right away!
		if cid == acc.mainConvID && strings.Contains(msgText, "create a new Hark Project named \"") {
			start := strings.Index(msgText, "named \"") + len("named \"")
			end := strings.Index(msgText[start:], "\"")
			if end > 0 {
				title := msgText[start : start+end]
				newID := fmt.Sprintf("conv_new_%d", len(acc.conversations)+1)
				acc.conversations[newID] = &mockConv{id: newID, title: title, kind: "project"}
			}
			c.messages = append(c.messages, map[string]any{
				"id":                   fmt.Sprintf("amsg_%d", len(c.messages)+1),
				"role":                 "assistant",
				"triggeredByMessageId": userMsgID,
				"content":              "Project created.",
				"jobStatus":            "completed",
				"timestamp":            time.Now().UnixMilli(),
			})
		} else if acc.clarifyOnce[cid] {
			acc.clarifyOnce[cid] = false
			c.messages = append(c.messages, map[string]any{
				"id":                   fmt.Sprintf("amsg_%d", len(c.messages)+1),
				"role":                 "assistant",
				"triggeredByMessageId": userMsgID,
				"content":              "Which output format do you prefer?",
				"kind":                 "question",
				"userInputRequest":     map[string]any{"question": "Which output format do you prefer?"},
				"timestamp":            time.Now().UnixMilli(),
			})
		} else {
			reply := acc.nextReplyText[cid]
			if reply == "" {
				reply = "Completed by " + acc.email + " in " + c.title
			}
			amsg := map[string]any{
				"id":                   fmt.Sprintf("amsg_%d", len(c.messages)+1),
				"role":                 "assistant",
				"triggeredByMessageId": userMsgID,
				"content":              reply,
				"jobStatus":            "completed",
				"timestamp":            time.Now().UnixMilli(),
			}
			if acc.attachFile[cid] {
				amsg["attachments"] = []map[string]any{
					{
						"id":          "att_out_1",
						"name":        "report.txt",
						"mediaType":   "text/plain",
						"size":        18,
						"downloadUrl": "/api/files/out/report.txt",
					},
				}
			}
			c.messages = append(c.messages, amsg)
		}

		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "messageId": userMsgID})

	case r.Method == http.MethodGet && r.URL.Path == "/api/messages/history":
		cid := r.URL.Query().Get("conversationId")
		c := acc.conversations[cid]
		if c == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		msgsMap := map[string]any{}
		logArr := make([]map[string]any, 0, len(c.messages))
		for _, msg := range c.messages {
			id := msg["id"].(string)
			msgsMap[id] = msg
			logArr = append(logArr, map[string]any{"id": id, "kind": "message"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"shape":    "records",
			"messages": msgsMap,
			"log":      logArr,
			"hasMore":  false,
		})

	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/files/upload/") && strings.HasSuffix(r.URL.Path, "/presign"):
		_ = json.NewEncoder(w).Encode(map[string]any{
			"upload_url":    m.server.URL + "/s3/item1",
			"attachment_id": "att_in_1",
			"s3_key":        "s3/item1",
			"path":          "/tmp/item1",
			"content_type":  "text/plain",
		})

	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/finalize"):
		_ = json.NewEncoder(w).Encode(map[string]any{
			"attachment_id": "att_in_1",
			"name":          "brief.txt",
			"media_type":    "text/plain",
			"path":          "/tmp/item1",
			"s3_key":        "s3/item1",
		})

	case r.Method == http.MethodGet && r.URL.Path == "/api/files/out/report.txt":
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("final report body\n"))

	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

type testEnv struct {
	store     *db.Store
	keys      *crypto.KeyRing
	authMgr   *auth.Manager
	pool      *service.PoolService
	projects  *service.ProjectService
	files     *service.FileService
	scheduler *scheduler.Scheduler
	server    *httptest.Server
	mock      *mockHark
}

func setupTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	keys, err := crypto.LoadOrCreate(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	store, err := db.Open(filepath.Join(dir, "pool.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	mock := newMockHark(t)
	cfg := model.DefaultSettings()
	cfg.HarkBaseURL = mock.server.URL
	cfg.PollMinSeconds = 1
	cfg.PollMaxSeconds = 1
	if err := store.SaveRuntimeSettings(context.Background(), cfg); err != nil {
		t.Fatalf("SaveRuntimeSettings: %v", err)
	}

	fileSvc, err := service.NewFileService(store, keys, filepath.Join(dir, "files"))
	if err != nil {
		t.Fatalf("NewFileService: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	authMgr := auth.NewManager(store)
	poolSvc := service.NewPoolService(store, keys, logger)
	projSvc := service.NewProjectService(store, poolSvc, logger)
	projSvc.SetCreatePollTiming(100*time.Millisecond, 5*time.Second)
	sched := scheduler.New(store, poolSvc, projSvc, fileSvc, logger)

	ctx, cancel := context.WithCancel(context.Background())
	sched.Start(ctx)
	t.Cleanup(func() {
		cancel()
		sched.Stop()
	})

	mcpSrv := mcpserver.New(store, authMgr, poolSvc, projSvc, fileSvc, sched, logger)
	restH := api.NewRESTHandler(store, authMgr, poolSvc, projSvc, fileSvc, sched)
	panelH := api.NewPanelHandler(store, authMgr, poolSvc, projSvc, fileSvc, sched, nil)
	router := api.NewRouter(mcpSrv, restH, panelH, web.FS())

	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	// Set public_base_url to our test server
	_ = store.SetSetting(context.Background(), "public_base_url", srv.URL)

	return &testEnv{
		store:     store,
		keys:      keys,
		authMgr:   authMgr,
		pool:      poolSvc,
		projects:  projSvc,
		files:     fileSvc,
		scheduler: sched,
		server:    srv,
		mock:      mock,
	}
}

type bearerRoundTripper struct {
	token string
	base  http.RoundTripper
}

func (b bearerRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.Header.Set("Authorization", "Bearer "+b.token)
	return b.base.RoundTrip(clone)
}

func TestEndToEndPoolRESTMCPClarificationWorkerSubmitAndFailover(t *testing.T) {
	ctx := context.Background()
	env := setupTestEnv(t)

	// 1. First-boot setup & login check
	if init, _ := env.authMgr.IsInitialized(ctx); init {
		t.Fatal("expected uninitialized on first boot")
	}
	if _, err := env.authMgr.SetupAdmin(ctx, "secret1234", env.server.URL); err != nil {
		t.Fatalf("SetupAdmin: %v", err)
	}
	if init, _ := env.authMgr.IsInitialized(ctx); !init {
		t.Fatal("expected initialized after setup")
	}

	// 2. Seed 3 mock Hark accounts (gmail commander, qq worker, github worker)
	env.mock.addAccount("tok_gmail", "u_gmail", "boss@gmail.com", 10, 100, [2]string{"conv_g1", "HQ"})
	qqMock := env.mock.addAccount("tok_qq", "u_qq", "writer@qq.com", 20, 100, [2]string{"conv_q1", "调研项目"})
	qqMock.attachFile["conv_q1"] = true
	ghMock := env.mock.addAccount("tok_gh", "u_gh", "coder@github.com", 5, 100, [2]string{"conv_gh1", "代码工程"})
	ghMock.clarifyOnce["conv_gh1"] = true

	if _, err := env.pool.AddAccountByCookie(ctx, "gmail", model.AccountRoleCommander, []string{"commander"}, "tok_gmail"); err != nil {
		t.Fatalf("add gmail: %v", err)
	}
	qqAcc, err := env.pool.AddAccountByCookie(ctx, "qq", model.AccountRoleWorker, []string{"research", "writing"}, "tok_qq")
	if err != nil {
		t.Fatalf("add qq: %v", err)
	}
	ghAcc, err := env.pool.AddAccountByCookie(ctx, "github", model.AccountRoleWorker, []string{"code", "image"}, "tok_gh")
	if err != nil {
		t.Fatalf("add github: %v", err)
	}

	// Tag projects for role routing
	qPrj, err := env.store.GetProject(ctx, "conv_q1")
	if err != nil {
		t.Fatalf("expected conv_q1 synced: %v", err)
	}
	_ = env.store.UpdateProjectRoleTags(ctx, qPrj.ID, []string{"research", "writing"})
	ghPrj, err := env.store.GetProject(ctx, "conv_gh1")
	if err != nil {
		t.Fatalf("expected conv_gh1 synced: %v", err)
	}
	_ = env.store.UpdateProjectRoleTags(ctx, ghPrj.ID, []string{"code", "image"})

	// Generate 3 scoped API keys
	_, cmdKey, err := env.authMgr.GenerateAPIKey(ctx, "Master Hark", model.ScopeCommander, "")
	if err != nil {
		t.Fatalf("gen commander key: %v", err)
	}
	_, locKey, err := env.authMgr.GenerateAPIKey(ctx, "Local Agent", model.ScopeLocal, "")
	if err != nil {
		t.Fatalf("gen local key: %v", err)
	}
	_, wrkGHKey, err := env.authMgr.GenerateAPIKey(ctx, "GH Worker", model.ScopeWorkerSubmit, ghAcc.ID)
	if err != nil {
		t.Fatalf("gen worker key: %v", err)
	}

	// 3. P0: REST file upload + REST dispatch to QQ research project + wait + signed download
	var upBuf bytes.Buffer
	mw := multipart.NewWriter(&upBuf)
	fw, _ := mw.CreateFormFile("file", "input.txt")
	_, _ = fw.Write([]byte("hello input brief"))
	_ = mw.Close()
	upReq, _ := http.NewRequest(http.MethodPost, env.server.URL+"/api/files", &upBuf)
	upReq.Header.Set("Authorization", "Bearer "+locKey)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upResp, err := http.DefaultClient.Do(upReq)
	if err != nil || upResp.StatusCode != http.StatusCreated {
		t.Fatalf("upload file failed: %v status=%v", err, upResp)
	}
	var uploadedFile model.FileRecord
	_ = json.NewDecoder(upResp.Body).Decode(&uploadedFile)
	upResp.Body.Close()

	// Dispatch task via REST with idempotency key and input file
	dispBody, _ := json.Marshal(map[string]any{
		"title":           "竞品调研",
		"brief":           "帮我做调研",
		"role":            "research",
		"idempotency_key": "idem-001",
		"file_ids":        []string{uploadedFile.ID},
	})
	dReq, _ := http.NewRequest(http.MethodPost, env.server.URL+"/api/tasks", bytes.NewReader(dispBody))
	dReq.Header.Set("Authorization", "Bearer "+locKey)
	dReq.Header.Set("Content-Type", "application/json")
	dResp, err := http.DefaultClient.Do(dReq)
	if err != nil || dResp.StatusCode != http.StatusCreated {
		t.Fatalf("REST dispatch failed: %v", err)
	}
	var dispOut struct {
		TaskID string     `json:"task_id"`
		Task   model.Task `json:"task"`
	}
	_ = json.NewDecoder(dResp.Body).Decode(&dispOut)
	dResp.Body.Close()
	if dispOut.Task.AssignedAccountAlias != "qq" {
		t.Fatalf("expected auto-route to qq for research role, got %q", dispOut.Task.AssignedAccountAlias)
	}

	// Idempotency check
	dReq2, _ := http.NewRequest(http.MethodPost, env.server.URL+"/api/tasks", bytes.NewReader(dispBody))
	dReq2.Header.Set("Authorization", "Bearer "+locKey)
	dReq2.Header.Set("Content-Type", "application/json")
	dResp2, _ := http.DefaultClient.Do(dReq2)
	var dispOut2 struct {
		TaskID       string `json:"task_id"`
		Deduplicated bool   `json:"deduplicated"`
	}
	_ = json.NewDecoder(dResp2.Body).Decode(&dispOut2)
	dResp2.Body.Close()
	if !dispOut2.Deduplicated || dispOut2.TaskID != dispOut.TaskID {
		t.Fatalf("idempotency failed: %+v", dispOut2)
	}

	// Long-poll wait via REST
	wReq, _ := http.NewRequest(http.MethodGet, env.server.URL+"/api/tasks/"+dispOut.TaskID+"/wait?timeout_s=15", nil)
	wReq.Header.Set("Authorization", "Bearer "+locKey)
	wResp, err := http.DefaultClient.Do(wReq)
	if err != nil || wResp.StatusCode != http.StatusOK {
		t.Fatalf("wait failed: %v", err)
	}
	var waitOut struct {
		Task  model.Task         `json:"task"`
		Files []model.FileRecord `json:"files"`
	}
	_ = json.NewDecoder(wResp.Body).Decode(&waitOut)
	wResp.Body.Close()
	if waitOut.Task.Status != model.TaskStatusDone {
		t.Fatalf("expected done, got %s (err=%s)", waitOut.Task.Status, waitOut.Task.ErrorMessage)
	}
	if !strings.Contains(waitOut.Task.ResultText, "writer@qq.com") {
		t.Fatalf("unexpected result text: %s", waitOut.Task.ResultText)
	}
	if len(waitOut.Files) == 0 || waitOut.Files[0].DownloadURL == "" {
		t.Fatalf("expected output attachment with signed download URL, got %+v", waitOut.Files)
	}
	// Download via signed URL WITHOUT Authorization header
	dlResp, err := http.Get(waitOut.Files[0].DownloadURL)
	if err != nil || dlResp.StatusCode != http.StatusOK {
		t.Fatalf("signed file download failed: %v", err)
	}
	dlBytes, _ := io.ReadAll(dlResp.Body)
	dlResp.Body.Close()
	if string(dlBytes) != "final report body\n" {
		t.Fatalf("unexpected downloaded file content: %q", string(dlBytes))
	}

	// 4. P1 + P2: Connect Official MCP Go SDK Client to /mcp with commander key
	cmdClient := mcp.NewClient(&mcp.Implementation{Name: "test-commander", Version: "1.0.0"}, nil)
	cmdSession, err := cmdClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   env.server.URL + "/mcp",
		HTTPClient: &http.Client{Transport: bearerRoundTripper{token: cmdKey, base: http.DefaultTransport}},
	}, nil)
	if err != nil {
		t.Fatalf("MCP commander connect failed: %v", err)
	}
	defer cmdSession.Close()

	// Verify commander tools list does NOT expose worker-only submit_result
	toolList, err := cmdSession.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	toolNames := map[string]bool{}
	for _, tl := range toolList.Tools {
		toolNames[tl.Name] = true
	}
	for _, want := range []string{"pool_status", "list_projects", "dispatch_task", "wait_task", "get_task", "reply_task", "cancel_task", "create_project"} {
		if !toolNames[want] {
			t.Fatalf("missing commander tool %s", want)
		}
	}
	if toolNames["submit_result"] {
		t.Fatalf("commander key should not expose submit_result")
	}

	// Update account custom tags & description and verify MCP pool_status returns them
	if err := env.store.UpdateAccountMeta(ctx, qqAcc.ID, qqAcc.Alias, qqAcc.Role, []string{"调研", "搜集"}, "主力负责资料搜集和长文审阅", true); err != nil {
		t.Fatalf("UpdateAccountMeta: %v", err)
	}

	// Verify granular custom permissions key (e.g. pool:read only)
	_, roKey, err := env.authMgr.GenerateAPIKeyWithPermissions(ctx, "ReadOnly Agent", []string{model.PermPoolRead}, "", "")
	if err != nil {
		t.Fatalf("GenerateAPIKeyWithPermissions: %v", err)
	}
	roClient := mcp.NewClient(&mcp.Implementation{Name: "test-ro", Version: "1.0.0"}, nil)
	roSess, err := roClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   env.server.URL + "/mcp",
		HTTPClient: &http.Client{Transport: bearerRoundTripper{token: roKey, base: http.DefaultTransport}},
	}, nil)
	if err != nil {
		t.Fatalf("ro connect: %v", err)
	}
	defer roSess.Close()
	roTools, err := roSess.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ro ListTools: %v", err)
	}
	if len(roTools.Tools) != 2 {
		t.Fatalf("expected pool:read key to expose exactly 2 tools (pool_status, list_projects), got %d", len(roTools.Tools))
	}
	roPS, err := roSess.CallTool(ctx, &mcp.CallToolParams{Name: "pool_status"})
	if err != nil || roPS.IsError {
		t.Fatalf("ro pool_status: %v", err)
	}
	if !strings.Contains(roPS.Content[0].(*mcp.TextContent).Text, "主力负责资料搜集和长文审阅") {
		t.Fatalf("expected custom account description in pool_status, got: %s", roPS.Content[0].(*mcp.TextContent).Text)
	}

	// Call pool_status
	psRes, err := cmdSession.CallTool(ctx, &mcp.CallToolParams{Name: "pool_status"})
	if err != nil || psRes.IsError {
		t.Fatalf("pool_status failed: %v %+v", err, psRes)
	}

	// Call dispatch_task targeting GitHub (which triggers clarification first!)
	dispMCP, err := cmdSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "dispatch_task",
		Arguments: map[string]any{
			"title": "写脚本",
			"brief": "写一个 Go CLI 工具",
			"role":  "code",
		},
	})
	if err != nil || dispMCP.IsError {
		t.Fatalf("MCP dispatch_task failed: %v %+v", err, dispMCP)
	}
	var mcpDisp map[string]any
	_ = json.Unmarshal([]byte(dispMCP.Content[0].(*mcp.TextContent).Text), &mcpDisp)
	ghTaskID := mcpDisp["task_id"].(string)
	if mcpDisp["assigned_account"] != "github" {
		t.Fatalf("expected github, got %v", mcpDisp["assigned_account"])
	}

	// wait_task should return awaiting_clarification
	waitMCP, err := cmdSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "wait_task",
		Arguments: map[string]any{"task_id": ghTaskID, "timeout_s": 15},
	})
	if err != nil || waitMCP.IsError {
		t.Fatalf("MCP wait_task failed: %v", err)
	}
	var waitData map[string]any
	_ = json.Unmarshal([]byte(waitMCP.Content[0].(*mcp.TextContent).Text), &waitData)
	if waitData["status"] != model.TaskStatusAwaitingClarification {
		t.Fatalf("expected awaiting_clarification, got %v", waitData)
	}

	// Reply via MCP reply_task -> resumes and completes
	repMCP, err := cmdSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "reply_task",
		Arguments: map[string]any{"task_id": ghTaskID, "message": "Use Markdown please."},
	})
	if err != nil || repMCP.IsError {
		t.Fatalf("MCP reply_task failed: %v %+v", err, repMCP)
	}

	waitMCP2, err := cmdSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "wait_task",
		Arguments: map[string]any{"task_id": ghTaskID, "timeout_s": 15},
	})
	if err != nil || waitMCP2.IsError {
		t.Fatalf("MCP wait_task #2 failed: %v", err)
	}
	var waitData2 map[string]any
	_ = json.Unmarshal([]byte(waitMCP2.Content[0].(*mcp.TextContent).Text), &waitData2)
	if waitData2["status"] != model.TaskStatusDone {
		t.Fatalf("expected done after clarification reply, got %v", waitData2)
	}

	// Call create_project via MCP
	cpMCP, err := cmdSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "create_project",
		Arguments: map[string]any{
			"account":   "qq",
			"name":      "写作专栏",
			"role_tags": []string{"writing"},
		},
	})
	if err != nil || cpMCP.IsError {
		t.Fatalf("MCP create_project failed: %v %+v", err, cpMCP)
	}
	var cpData map[string]any
	_ = json.Unmarshal([]byte(cpMCP.Content[0].(*mcp.TextContent).Text), &cpData)
	if !strings.HasPrefix(cpData["title"].(string), "写作专栏-") {
		t.Fatalf("expected suffixed project title, got %v", cpData)
	}

	// 5. Worker MCP scope test: worker_submit key ONLY sees submit_result & enforces account binding!
	wrkClient := mcp.NewClient(&mcp.Implementation{Name: "test-worker", Version: "1.0.0"}, nil)
	wrkSession, err := wrkClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   env.server.URL + "/mcp",
		HTTPClient: &http.Client{Transport: bearerRoundTripper{token: wrkGHKey, base: http.DefaultTransport}},
	}, nil)
	if err != nil {
		t.Fatalf("MCP worker connect failed: %v", err)
	}
	defer wrkSession.Close()

	wrkTools, err := wrkSession.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("worker ListTools: %v", err)
	}
	if len(wrkTools.Tools) != 1 || wrkTools.Tools[0].Name != "submit_result" {
		t.Fatalf("expected worker scope to expose ONLY submit_result, got %+v", wrkTools.Tools)
	}

	// Trying to submit for QQ's task using GH-bound worker key must fail!
	forbRes, err := wrkSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "submit_result",
		Arguments: map[string]any{"task_id": dispOut.TaskID, "summary": "hijack attempt"},
	})
	if err == nil && !forbRes.IsError {
		t.Fatalf("expected cross-account submit_result to be rejected")
	}

	// 6. Cookie Expiry Failover: expire QQ cookie, dispatch task targeting QQ -> should mark QQ expired and reroute to healthy worker!
	qqMock.expired = true
	failTask, _, err := env.scheduler.EnqueueTask(ctx, scheduler.DispatchRequest{
		Source:  model.TaskSourcePanel,
		Title:   "故障转移测试",
		Brief:   "测试 cookie 失效后自动改道",
		Account: "qq",
	})
	if err != nil {
		t.Fatalf("enqueue failover task: %v", err)
	}
	resFailTask, err := env.scheduler.WaitTask(ctx, failTask.ID, 15)
	if err != nil {
		t.Fatalf("wait failover task: %v", err)
	}
	if resFailTask.Status != model.TaskStatusDone {
		t.Fatalf("expected failover task to succeed on another account, got status=%s err=%s", resFailTask.Status, resFailTask.ErrorMessage)
	}
	if resFailTask.AssignedAccountAlias == "qq" {
		t.Fatalf("expected task to fail over away from expired qq account")
	}
	qqAfter, _ := env.store.GetAccount(ctx, qqAcc.ID)
	if qqAfter.Status != model.AccountStatusExpired {
		t.Fatalf("expected qq status=expired, got %s", qqAfter.Status)
	}

	// 7. Worker submit_result success path (worker submits structured result + base64 file directly)
	env.mock.mu.Lock()
	ghMock.clarifyOnce["conv_gh1"] = true // Pause chat fallback so worker submit_result wins cleanly
	env.mock.mu.Unlock()

	subTask, _, err := env.scheduler.EnqueueTask(ctx, scheduler.DispatchRequest{
		Source:  model.TaskSourceCommanderMCP,
		Title:   "结构化交差测试",
		Brief:   "测试 worker submit_result",
		Account: "github",
	})
	if err != nil {
		t.Fatalf("enqueue submit_result task: %v", err)
	}
	// Wait briefly until assigned to github
	_, _ = env.scheduler.WaitTask(ctx, subTask.ID, 5)
	subRes, err := wrkSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "submit_result",
		Arguments: map[string]any{
			"task_id": subTask.ID,
			"summary": "Structured worker result OK",
			"files": []map[string]any{
				{
					"name":           "artifact.txt",
					"media_type":     "text/plain",
					"content_base64": "aGVsbG8gd29ya2Vy", // "hello worker"
				},
			},
		},
	})
	if err != nil || subRes.IsError {
		t.Fatalf("worker submit_result failed: %v %+v", err, subRes)
	}
	subDone, _ := env.store.GetTask(ctx, subTask.ID)
	if subDone.Status != model.TaskStatusDone || subDone.ResultSource != "submit_result" {
		t.Fatalf("expected done via submit_result, got status=%s source=%s", subDone.Status, subDone.ResultSource)
	}
	if len(subDone.OutputFileIDs) != 1 {
		t.Fatalf("expected 1 output file from submit_result, got %v", subDone.OutputFileIDs)
	}
}

func TestRestartRecoveryAndCryptoAndQuotaGate(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	// Verify AES-256-GCM cookie encryption + signed URL verification
	kr, err := crypto.LoadOrCreate(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	ct, nonce, err := kr.EncryptCookie([]byte(`{"__Secure-hark.session_token":"top-secret"}`))
	if err != nil {
		t.Fatalf("EncryptCookie: %v", err)
	}
	pt, err := kr.DecryptCookie(ct, nonce)
	if err != nil || !strings.Contains(string(pt), "top-secret") {
		t.Fatalf("DecryptCookie mismatch: %q %v", string(pt), err)
	}
	exp := time.Now().Add(time.Minute).Unix()
	sig := kr.SignFileURL("fil_123", exp)
	if !kr.VerifyFileURL("fil_123", fmt.Sprintf("%d", exp), sig) {
		t.Fatal("expected valid file signature")
	}
	if kr.VerifyFileURL("fil_other", fmt.Sprintf("%d", exp), sig) {
		t.Fatal("expected mismatched file ID to fail verification")
	}

	// Verify container restart recovery for an in-flight running task
	store, err := db.Open(filepath.Join(dir, "pool.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()

	mock := newMockHark(t)
	accMock := mock.addAccount("tok_rec", "u_rec", "rec@qq.com", 10, 100, [2]string{"conv_rec", "恢复项目"})
	// Seed a completed assistant message in Hark history as if worker finished while container was down
	accMock.conversations["conv_rec"].messages = []map[string]any{
		{"id": "umsg_prev", "role": "user", "content": "work", "timestamp": time.Now().UnixMilli()},
		{"id": "amsg_prev", "role": "assistant", "triggeredByMessageId": "umsg_prev", "content": "Finished while restarting", "jobStatus": "completed", "timestamp": time.Now().UnixMilli()},
	}

	cfg := model.DefaultSettings()
	cfg.HarkBaseURL = mock.server.URL
	cfg.PollMinSeconds = 1
	cfg.PollMaxSeconds = 1
	_ = store.SaveRuntimeSettings(ctx, cfg)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	poolSvc := service.NewPoolService(store, kr, logger)
	projSvc := service.NewProjectService(store, poolSvc, logger)
	fileSvc, _ := service.NewFileService(store, kr, filepath.Join(dir, "files"))

	acc, err := poolSvc.AddAccountByCookie(ctx, "rec", model.AccountRoleWorker, []string{"research"}, "tok_rec")
	if err != nil {
		t.Fatalf("add acc: %v", err)
	}
	prj, err := store.GetProject(ctx, "conv_rec")
	if err != nil {
		t.Fatalf("get prj: %v", err)
	}

	// Simulate an already-running task left in DB before restart
	tRec, err := store.CreateTask(ctx, model.Task{
		ID:             "tsk_recover1",
		Source:         model.TaskSourceLocalAPI,
		Title:          "重启恢复任务",
		Brief:          "测试容器重启续跑",
		Status:         model.TaskStatusQueued,
		TimeoutSeconds: 300,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	ok, err := store.AssignTaskAtomically(ctx, tRec.ID, acc.ID, prj.ID, prj.HarkConversationID)
	if err != nil || !ok {
		t.Fatalf("AssignTaskAtomically: %v %v", ok, err)
	}
	if err := store.MarkTaskRunning(ctx, tRec.ID, "umsg_prev"); err != nil {
		t.Fatalf("MarkTaskRunning: %v", err)
	}

	// Boot a fresh scheduler -> should resume polling tsk_recover1 and mark it done!
	sched := scheduler.New(store, poolSvc, projSvc, fileSvc, logger)
	sctx, cancel := context.WithCancel(ctx)
	sched.Start(sctx)
	defer func() {
		cancel()
		sched.Stop()
	}()

	doneTask, err := sched.WaitTask(ctx, tRec.ID, 15)
	if err != nil {
		t.Fatalf("WaitTask recovered: %v", err)
	}
	if doneTask.Status != model.TaskStatusDone || !strings.Contains(doneTask.ResultText, "Finished while restarting") {
		t.Fatalf("expected recovered task to complete, got status=%s text=%q", doneTask.Status, doneTask.ResultText)
	}
}

func TestBatchCookieImportDeduplication(t *testing.T) {
	ctx := context.Background()
	env := setupTestEnv(t)

	env.mock.addAccount("tok_existing", "uid_exist", "exist@example.com", 10, 1000)
	env.mock.addAccount("tok_new1", "uid_new1", "alice@example.com", 10, 1000)
	// Second token belonging to the exact same Hark account as tok_new1
	env.mock.addAccount("tok_new1_other", "uid_new1", "alice@example.com", 10, 1000)
	// Same email prefix as alice@example.com on another domain -> should auto-deduplicate alias!
	env.mock.addAccount("tok_new2", "uid_new2", "alice@qq.com", 10, 1000)

	if _, err := env.pool.AddAccountByCookie(ctx, "exist", model.AccountRoleWorker, nil, "tok_existing"); err != nil {
		t.Fatalf("seed existing account: %v", err)
	}

	batchText := strings.Join([]string{
		"",
		"__Secure-hark.session_token=tok_existing",
		"tok_new1",
		"Cookie: __Secure-hark.session_token=tok_new1",
		"tok_new1_other",
		"tok_new2",
		"tok_invalid_expired",
	}, "\n")

	res, err := env.pool.BatchImportCookies(ctx, batchText, "")
	if err != nil {
		t.Fatalf("BatchImportCookies: %v", err)
	}
	if res.Total != 6 {
		t.Fatalf("expected total=6, got %d", res.Total)
	}
	if res.Imported != 2 {
		t.Fatalf("expected imported=2, got %d (items=%+v)", res.Imported, res.Items)
	}
	if res.SkippedDuplicate != 1 {
		t.Fatalf("expected skipped_duplicate=1, got %d", res.SkippedDuplicate)
	}
	if res.SkippedExisting != 2 {
		t.Fatalf("expected skipped_existing=2 (1 in DB + 1 same-account token in batch), got %d (items=%+v)", res.SkippedExisting, res.Items)
	}
	if res.Failed != 1 {
		t.Fatalf("expected failed=1, got %d", res.Failed)
	}

	accounts, err := env.store.ListAccounts(ctx)
	if err != nil {
		t.Fatalf("ListAccounts: %v", err)
	}
	if len(accounts) != 3 {
		t.Fatalf("expected 3 total accounts in DB, got %d", len(accounts))
	}
}

