package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"hark-pool/internal/auth"
	"hark-pool/internal/browserlogin"
	"hark-pool/internal/db"
	"hark-pool/internal/model"
	"hark-pool/internal/scheduler"
	"hark-pool/internal/service"
)

type PanelHandler struct {
	store     *db.Store
	authMgr   *auth.Manager
	pool      *service.PoolService
	projects  *service.ProjectService
	files     *service.FileService
	scheduler *scheduler.Scheduler
	browser   *browserlogin.Manager
}

func NewPanelHandler(
	store *db.Store,
	authMgr *auth.Manager,
	pool *service.PoolService,
	projects *service.ProjectService,
	files *service.FileService,
	sched *scheduler.Scheduler,
	browser *browserlogin.Manager,
) *PanelHandler {
	return &PanelHandler{
		store:     store,
		authMgr:   authMgr,
		pool:      pool,
		projects:  projects,
		files:     files,
		scheduler: sched,
		browser:   browser,
	}
}

func (h *PanelHandler) Register(mux *http.ServeMux) {
	// Unauthenticated bootstrap / auth status endpoints
	mux.HandleFunc("GET /panel/api/status", h.handleAuthStatus)
	mux.HandleFunc("POST /panel/api/setup", h.handleSetup)
	mux.HandleFunc("POST /panel/api/login", h.handleLogin)
	mux.HandleFunc("POST /panel/api/logout", h.handleLogout)

	// Protected panel endpoints
	mux.Handle("GET /panel/api/overview", h.requireAdmin(h.handleOverview))

	// Accounts
	mux.Handle("GET /panel/api/accounts", h.requireAdmin(h.handleListAccounts))
	mux.Handle("POST /panel/api/accounts/cookie", h.requireAdmin(h.handleAddAccountCookie))
	mux.Handle("POST /panel/api/accounts/otp/request", h.requireAdmin(h.handleRequestOTP))
	mux.Handle("POST /panel/api/accounts/otp/verify", h.requireAdmin(h.handleVerifyOTP))
	mux.Handle("GET /panel/api/accounts/{id}", h.requireAdmin(h.handleGetAccount))
	mux.Handle("PATCH /panel/api/accounts/{id}", h.requireAdmin(h.handleUpdateAccount))
	mux.Handle("POST /panel/api/accounts/{id}/relogin-cookie", h.requireAdmin(h.handleReloginCookie))
	mux.Handle("POST /panel/api/accounts/{id}/keepalive", h.requireAdmin(h.handleKeepaliveAccount))
	mux.Handle("POST /panel/api/accounts/{id}/sync", h.requireAdmin(h.handleSyncAccount))
	mux.Handle("DELETE /panel/api/accounts/{id}", h.requireAdmin(h.handleDeleteAccount))

	// Projects
	mux.Handle("POST /panel/api/projects", h.requireAdmin(h.handleCreateProject))
	mux.Handle("GET /panel/api/projects/{id}", h.requireAdmin(h.handleGetProject))
	mux.Handle("PATCH /panel/api/projects/{id}/tags", h.requireAdmin(h.handleUpdateProjectTags))
	mux.Handle("GET /panel/api/projects/{id}/history", h.requireAdmin(h.handleProjectHistory))
	mux.Handle("POST /panel/api/projects/{id}/message", h.requireAdmin(h.handleProjectSendMessage))
	mux.Handle("POST /panel/api/projects/{id}/archive", h.requireAdmin(h.handleProjectArchive))
	mux.Handle("POST /panel/api/projects/{id}/rotate", h.requireAdmin(h.handleProjectRotate))

	// Tasks
	mux.Handle("GET /panel/api/tasks", h.requireAdmin(h.handleListTasks))
	mux.Handle("POST /panel/api/tasks", h.requireAdmin(h.handleCreateTask))
	mux.Handle("GET /panel/api/tasks/{id}", h.requireAdmin(h.handleGetTask))
	mux.Handle("POST /panel/api/tasks/{id}/reply", h.requireAdmin(h.handleReplyTask))
	mux.Handle("POST /panel/api/tasks/{id}/cancel", h.requireAdmin(h.handleCancelTask))
	mux.Handle("POST /panel/api/tasks/{id}/retry", h.requireAdmin(h.handleRetryTask))

	// API Keys
	mux.Handle("GET /panel/api/keys", h.requireAdmin(h.handleListKeys))
	mux.Handle("POST /panel/api/keys", h.requireAdmin(h.handleCreateKey))
	mux.Handle("POST /panel/api/keys/{id}/revoke", h.requireAdmin(h.handleRevokeKey))

	// Embedded browser auto-login (Camoufox + noVNC + cookie capture)
	mux.Handle("GET /panel/api/browser-login/status", h.requireAdmin(h.handleBrowserLoginStatus))
	mux.Handle("POST /panel/api/browser-login/start", h.requireAdmin(h.handleBrowserLoginStart))
	mux.Handle("POST /panel/api/browser-login/capture", h.requireAdmin(h.handleBrowserLoginCapture))
	mux.Handle("POST /panel/api/browser-login/stop", h.requireAdmin(h.handleBrowserLoginStop))
	mux.Handle("POST /panel/api/browser-login/type", h.requireAdmin(h.handleBrowserLoginType))
	mux.Handle("GET /panel/browser-vnc/", h.requireAdmin(h.handleBrowserVNCProxy))

	// Settings & Password
	mux.Handle("GET /panel/api/settings", h.requireAdmin(h.handleGetSettings))
	mux.Handle("PUT /panel/api/settings", h.requireAdmin(h.handleUpdateSettings))
	mux.Handle("POST /panel/api/settings/password", h.requireAdmin(h.handleChangePassword))
}

func (h *PanelHandler) requireAdmin(fn http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		init, err := h.authMgr.IsInitialized(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !init {
			writeError(w, http.StatusPreconditionRequired, "setup required")
			return
		}
		if !h.authMgr.ValidateAdminRequest(r) {
			writeError(w, http.StatusUnauthorized, "admin login required")
			return
		}
		fn(w, r)
	})
}

func (h *PanelHandler) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	init, err := h.authMgr.IsInitialized(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	authed := false
	if init {
		authed = h.authMgr.ValidateAdminRequest(r)
	}
	cfg, _ := h.store.GetRuntimeSettings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"initialized":     init,
		"authenticated":   authed,
		"public_base_url": cfg.PublicBaseURL,
	})
}

func (h *PanelHandler) handleSetup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password      string `json:"password"`
		PublicBaseURL string `json:"public_base_url"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	token, err := h.authMgr.SetupAdmin(r.Context(), body.Password, body.PublicBaseURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	auth.SetAdminCookie(w, r, token)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *PanelHandler) handleLogin(w http.ResponseWriter, r *http.Request) {
	init, err := h.authMgr.IsInitialized(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !init {
		writeError(w, http.StatusPreconditionRequired, "setup required")
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	token, err := h.authMgr.LoginAdmin(r.Context(), body.Password, auth.ClientIP(r))
	if err != nil {
		status := http.StatusUnauthorized
		if strings.Contains(err.Error(), "too many") {
			status = http.StatusTooManyRequests
		}
		writeError(w, status, err.Error())
		return
	}
	auth.SetAdminCookie(w, r, token)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *PanelHandler) handleLogout(w http.ResponseWriter, r *http.Request) {
	h.authMgr.LogoutAdmin(r)
	auth.ClearAdminCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *PanelHandler) handleOverview(w http.ResponseWriter, r *http.Request) {
	accounts, err := h.store.ListAccounts(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	recentTasks, err := h.store.ListTasks(r.Context(), 25, "", "", "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	counts, _ := h.store.CountTasksByStatus(r.Context())
	cfg, _ := h.store.GetRuntimeSettings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts":     accounts,
		"recent_tasks": recentTasks,
		"task_counts":  counts,
		"settings":     cfg,
	})
}

// =========================================================================
// Accounts
// =========================================================================

func (h *PanelHandler) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := h.store.ListAccounts(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": accounts})
}

func (h *PanelHandler) handleAddAccountCookie(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Alias     string   `json:"alias"`
		Role      string   `json:"role"`
		Specialty []string `json:"specialty"`
		Cookie    string   `json:"cookie"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	acc, err := h.pool.AddAccountByCookie(r.Context(), body.Alias, body.Role, body.Specialty, body.Cookie)
	if err != nil {
		if acc != nil {
			writeJSON(w, http.StatusCreated, map[string]any{
				"account": acc,
				"warning": err.Error(),
			})
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.scheduler.Nudge()
	writeJSON(w, http.StatusCreated, map[string]any{"account": acc})
}

func (h *PanelHandler) handleRequestOTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email        string `json:"email"`
		CaptchaToken string `json:"captcha_token"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.pool.RequestEmailOTP(r.Context(), body.Email, body.CaptchaToken); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Verification code sent to email"})
}

func (h *PanelHandler) handleVerifyOTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AccountID string   `json:"account_id"`
		Alias     string   `json:"alias"`
		Role      string   `json:"role"`
		Specialty []string `json:"specialty"`
		Email     string   `json:"email"`
		OTP       string   `json:"otp"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	acc, err := h.pool.CompleteEmailOTP(r.Context(), body.AccountID, body.Alias, body.Role, body.Specialty, body.Email, body.OTP)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.scheduler.Nudge()
	writeJSON(w, http.StatusOK, map[string]any{"account": acc})
}

func (h *PanelHandler) handleGetAccount(w http.ResponseWriter, r *http.Request) {
	accID := r.PathValue("id")
	acc, err := h.store.GetAccount(r.Context(), accID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "account not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	projects, err := h.store.ListProjects(r.Context(), acc.ID, true, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tasks, _ := h.store.ListTasks(r.Context(), 30, "", acc.ID, "")
	writeJSON(w, http.StatusOK, map[string]any{
		"account":  acc,
		"projects": projects,
		"tasks":    tasks,
	})
}

func (h *PanelHandler) handleUpdateAccount(w http.ResponseWriter, r *http.Request) {
	accID := r.PathValue("id")
	existing, err := h.store.GetAccount(r.Context(), accID)
	if err != nil {
		writeError(w, http.StatusNotFound, "account not found")
		return
	}
	var body struct {
		Alias       *string  `json:"alias"`
		Role        *string  `json:"role"`
		Specialty   []string `json:"specialty"`
		Description *string  `json:"description"`
		Enabled     *bool    `json:"enabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	alias := existing.Alias
	if body.Alias != nil && strings.TrimSpace(*body.Alias) != "" {
		alias = strings.TrimSpace(*body.Alias)
	}
	role := existing.Role
	if body.Role != nil && (*body.Role == model.AccountRoleCommander || *body.Role == model.AccountRoleWorker) {
		role = *body.Role
	}
	spec := existing.Specialty
	if body.Specialty != nil {
		spec = body.Specialty
	}
	desc := existing.Description
	if body.Description != nil {
		desc = *body.Description
	}
	enabled := existing.Enabled
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	if err := h.store.UpdateAccountMeta(r.Context(), existing.ID, alias, role, spec, desc, enabled); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.scheduler.Nudge()
	updated, _ := h.store.GetAccount(r.Context(), existing.ID)
	writeJSON(w, http.StatusOK, map[string]any{"account": updated})
}

func (h *PanelHandler) handleReloginCookie(w http.ResponseWriter, r *http.Request) {
	accID := r.PathValue("id")
	var body struct {
		Cookie string `json:"cookie"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	acc, err := h.pool.ReimportAccountCookie(r.Context(), accID, body.Cookie)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.scheduler.Nudge()
	writeJSON(w, http.StatusOK, map[string]any{"account": acc})
}

func (h *PanelHandler) handleKeepaliveAccount(w http.ResponseWriter, r *http.Request) {
	accID := r.PathValue("id")
	acc, err := h.pool.KeepaliveOne(r.Context(), accID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": acc})
}

func (h *PanelHandler) handleSyncAccount(w http.ResponseWriter, r *http.Request) {
	accID := r.PathValue("id")
	res, err := h.projects.SyncAccountProjects(r.Context(), accID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *PanelHandler) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	accID := r.PathValue("id")
	if err := h.store.DeleteAccount(r.Context(), accID); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "account not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// =========================================================================
// Projects
// =========================================================================

func (h *PanelHandler) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Account  string   `json:"account"`
		Name     string   `json:"name"`
		RoleTags []string `json:"role_tags"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	prj, err := h.projects.CreateProject(r.Context(), body.Account, body.Name, body.RoleTags)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"project": prj})
}

func (h *PanelHandler) handleGetProject(w http.ResponseWriter, r *http.Request) {
	prjID := r.PathValue("id")
	prj, err := h.store.GetProject(r.Context(), prjID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "project not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tasks, _ := h.store.ListTasks(r.Context(), 50, "", "", prj.ID)
	files, _ := h.store.ListFilesByProject(r.Context(), prj.ID)
	files = h.files.AttachDownloadURLs(r.Context(), files, requestBaseURL(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"project": prj,
		"tasks":   tasks,
		"files":   files,
	})
}

func (h *PanelHandler) handleUpdateProjectTags(w http.ResponseWriter, r *http.Request) {
	prjID := r.PathValue("id")
	var body struct {
		RoleTags []string `json:"role_tags"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.store.UpdateProjectRoleTags(r.Context(), prjID, body.RoleTags); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	prj, _ := h.store.GetProject(r.Context(), prjID)
	writeJSON(w, http.StatusOK, map[string]any{"project": prj})
}

func (h *PanelHandler) handleProjectHistory(w http.ResponseWriter, r *http.Request) {
	prjID := r.PathValue("id")
	msgs, err := h.projects.GetHistory(r.Context(), prjID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

func (h *PanelHandler) handleProjectSendMessage(w http.ResponseWriter, r *http.Request) {
	prjID := r.PathValue("id")
	var body struct {
		Message string `json:"message"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	msgID, err := h.projects.SendManualMessage(r.Context(), prjID, body.Message)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message_id": msgID})
}

func (h *PanelHandler) handleProjectArchive(w http.ResponseWriter, r *http.Request) {
	prjID := r.PathValue("id")
	var body struct {
		Archived bool `json:"archived"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.projects.ArchiveProject(r.Context(), prjID, body.Archived); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	prj, _ := h.store.GetProject(r.Context(), prjID)
	writeJSON(w, http.StatusOK, map[string]any{"project": prj})
}

func (h *PanelHandler) handleProjectRotate(w http.ResponseWriter, r *http.Request) {
	prjID := r.PathValue("id")
	var body struct {
		NewName    string `json:"new_name"`
		ArchiveOld bool   `json:"archive_old"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	newPrj, err := h.projects.RotateProject(r.Context(), prjID, body.NewName, body.ArchiveOld)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"project": newPrj})
}

// =========================================================================
// Tasks
// =========================================================================

func (h *PanelHandler) handleListTasks(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			limit = n
		}
	}
	status := r.URL.Query().Get("status")
	accountID := r.URL.Query().Get("account_id")
	projectID := r.URL.Query().Get("project_id")
	tasks, err := h.store.ListTasks(r.Context(), limit, status, accountID, projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (h *PanelHandler) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title          string   `json:"title"`
		Brief          string   `json:"brief"`
		Account        string   `json:"account"`
		Project        string   `json:"project"`
		Role           string   `json:"role"`
		Priority       int      `json:"priority"`
		IdempotencyKey string   `json:"idempotency_key"`
		FileIDs        []string `json:"file_ids"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	task, _, err := h.scheduler.EnqueueTask(r.Context(), scheduler.DispatchRequest{
		Source:         model.TaskSourcePanel,
		Title:          body.Title,
		Brief:          body.Brief,
		Account:        body.Account,
		Project:        body.Project,
		Role:           body.Role,
		Priority:       body.Priority,
		IdempotencyKey: body.IdempotencyKey,
		InputFileIDs:   body.FileIDs,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"task": task})
}

func (h *PanelHandler) handleGetTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	task, err := h.store.GetTask(r.Context(), taskID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "task not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	events, _ := h.store.ListTaskEvents(r.Context(), task.ID)
	files, _ := h.store.ListFilesByTask(r.Context(), task.ID)
	files = h.files.AttachDownloadURLs(r.Context(), files, requestBaseURL(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"task":   task,
		"events": events,
		"files":  files,
	})
}

func (h *PanelHandler) handleReplyTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	var body struct {
		Message string `json:"message"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	task, err := h.scheduler.ReplyTask(r.Context(), taskID, body.Message)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task})
}

func (h *PanelHandler) handleCancelTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	task, err := h.scheduler.CancelTask(r.Context(), taskID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task})
}

func (h *PanelHandler) handleRetryTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	task, err := h.scheduler.RetryTask(r.Context(), taskID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task})
}

// =========================================================================
// API Keys
// =========================================================================

func (h *PanelHandler) handleListKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := h.store.ListAPIKeys(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": keys})
}

func (h *PanelHandler) handleCreateKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name           string   `json:"name"`
		Scope          string   `json:"scope"`
		Permissions    []string `json:"permissions"`
		BoundAccountID string   `json:"bound_account_id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var (
		rec       model.APIKey
		plaintext string
		err       error
	)
	if len(body.Permissions) > 0 {
		rec, plaintext, err = h.authMgr.GenerateAPIKeyWithPermissions(r.Context(), body.Name, body.Permissions, body.Scope, body.BoundAccountID)
	} else {
		rec, plaintext, err = h.authMgr.GenerateAPIKey(r.Context(), body.Name, body.Scope, body.BoundAccountID)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"key":       rec,
		"plaintext": plaintext, // Shown ONCE upon creation
	})
}

// =========================================================================
// Embedded Browser Auto-Login (Scheme A)
// =========================================================================

func (h *PanelHandler) handleBrowserLoginStatus(w http.ResponseWriter, r *http.Request) {
	if h.browser == nil {
		writeJSON(w, http.StatusOK, browserlogin.SessionStatus{Available: false, Status: "idle"})
		return
	}
	writeJSON(w, http.StatusOK, h.browser.Status())
}

func (h *PanelHandler) handleBrowserLoginStart(w http.ResponseWriter, r *http.Request) {
	if h.browser == nil {
		writeError(w, http.StatusServiceUnavailable, "browser login not enabled")
		return
	}
	var body struct {
		AccountID    string `json:"account_id"`
		Alias        string `json:"alias"`
		ManualFinish bool   `json:"manual_finish"`
	}
	_ = decodeJSON(r, &body)
	st, err := h.browser.Start(body.AccountID, body.Alias, body.ManualFinish)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (h *PanelHandler) handleBrowserLoginCapture(w http.ResponseWriter, r *http.Request) {
	if h.browser == nil {
		writeError(w, http.StatusServiceUnavailable, "browser login not enabled")
		return
	}
	var body struct {
		AccountID string `json:"account_id"`
		Alias     string `json:"alias"`
	}
	_ = decodeJSON(r, &body)
	st, err := h.browser.CaptureNow(r.Context(), body.AccountID, body.Alias)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.scheduler.Nudge()
	writeJSON(w, http.StatusOK, st)
}

func (h *PanelHandler) handleBrowserLoginStop(w http.ResponseWriter, r *http.Request) {
	if h.browser != nil {
		h.browser.Stop()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *PanelHandler) handleBrowserLoginType(w http.ResponseWriter, r *http.Request) {
	if h.browser == nil {
		writeError(w, http.StatusServiceUnavailable, "browser login not enabled")
		return
	}
	var body struct {
		Text  string `json:"text"`
		Enter bool   `json:"enter"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.browser.InsertText(r.Context(), body.Text, body.Enter); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *PanelHandler) handleBrowserVNCProxy(w http.ResponseWriter, r *http.Request) {
	if h.browser == nil {
		http.Error(w, "browser login not enabled", http.StatusServiceUnavailable)
		return
	}
	h.browser.ServeVNC(w, r)
}

func (h *PanelHandler) handleRevokeKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.store.RevokeAPIKey(r.Context(), id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "api key not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// =========================================================================
// Settings
// =========================================================================

func (h *PanelHandler) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := h.store.GetRuntimeSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (h *PanelHandler) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var body model.RuntimeSettings
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.store.SaveRuntimeSettings(r.Context(), body); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, _ := h.store.GetRuntimeSettings(r.Context())
	h.scheduler.Nudge()
	writeJSON(w, http.StatusOK, updated)
}

func (h *PanelHandler) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	newToken, err := h.authMgr.ChangePassword(r.Context(), body.CurrentPassword, body.NewPassword)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	auth.SetAdminCookie(w, r, newToken)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
