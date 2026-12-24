package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"hark-pool/internal/auth"
	"hark-pool/internal/db"
	"hark-pool/internal/model"
	"hark-pool/internal/scheduler"
	"hark-pool/internal/service"
)

type RESTHandler struct {
	store     *db.Store
	authMgr   *auth.Manager
	pool      *service.PoolService
	projects  *service.ProjectService
	files     *service.FileService
	scheduler *scheduler.Scheduler
}

func NewRESTHandler(
	store *db.Store,
	authMgr *auth.Manager,
	pool *service.PoolService,
	projects *service.ProjectService,
	files *service.FileService,
	sched *scheduler.Scheduler,
) *RESTHandler {
	return &RESTHandler{
		store:     store,
		authMgr:   authMgr,
		pool:      pool,
		projects:  projects,
		files:     files,
		scheduler: sched,
	}
}

func (h *RESTHandler) Register(mux *http.ServeMux) {
	// Commander / Local scoped endpoints
	mux.Handle("GET /api/pool/status", h.requireScope([]string{model.ScopeCommander, model.ScopeLocal}, h.handlePoolStatus))
	mux.Handle("GET /api/accounts", h.requireScope([]string{model.ScopeCommander, model.ScopeLocal}, h.handleListAccounts))
	mux.Handle("GET /api/accounts/{id}/projects", h.requireScope([]string{model.ScopeCommander, model.ScopeLocal}, h.handleListAccountProjects))
	mux.Handle("POST /api/projects", h.requireScope([]string{model.ScopeCommander, model.ScopeLocal}, h.handleCreateProject))

	mux.Handle("POST /api/tasks", h.requireScope([]string{model.ScopeCommander, model.ScopeLocal}, h.handleCreateTask))
	mux.Handle("GET /api/tasks/{id}", h.requireScope([]string{model.ScopeCommander, model.ScopeLocal}, h.handleGetTask))
	mux.Handle("GET /api/tasks/{id}/wait", h.requireScope([]string{model.ScopeCommander, model.ScopeLocal}, h.handleWaitTask))
	mux.Handle("POST /api/tasks/{id}/reply", h.requireScope([]string{model.ScopeCommander, model.ScopeLocal}, h.handleReplyTask))
	mux.Handle("POST /api/tasks/{id}/cancel", h.requireScope([]string{model.ScopeCommander, model.ScopeLocal}, h.handleCancelTask))

	// Worker submit endpoint (worker_submit scope)
	mux.Handle("POST /api/tasks/{id}/submit", h.requireScope([]string{model.ScopeWorkerSubmit}, h.handleSubmitResult))

	// File upload (local scope or admin)
	mux.HandleFunc("POST /api/files", h.handleUploadFile)
	// File download (short-lived signed URL, or authenticated admin/API key)
	mux.HandleFunc("GET /api/files/{id}", h.handleDownloadFile)
}

func (h *RESTHandler) requireScope(allowed []string, fn http.HandlerFunc) http.Handler {
	allowedSet := map[string]bool{}
	for _, s := range allowed {
		allowedSet[s] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := auth.ExtractBearer(r)
		if token == "" {
			writeError(w, http.StatusUnauthorized, "missing Authorization: Bearer <api_key>")
			return
		}
		key, err := h.authMgr.VerifyBearerToken(r.Context(), token)
		if err != nil {
			writeError(w, http.StatusUnauthorized, err.Error())
			return
		}
		if !allowedSet[key.Scope] {
			writeError(w, http.StatusForbidden, "api key scope does not permit this endpoint")
			return
		}
		fn(w, r.WithContext(auth.WithAPIKey(r.Context(), key)))
	})
}

func (h *RESTHandler) handlePoolStatus(w http.ResponseWriter, r *http.Request) {
	accounts, err := h.store.ListAccounts(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	counts, _ := h.store.CountTasksByStatus(r.Context())
	cfg, _ := h.store.GetRuntimeSettings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                  true,
		"account_concurrency": cfg.AccountConcurrency,
		"accounts":            accounts,
		"task_counts":         counts,
	})
}

func (h *RESTHandler) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := h.store.ListAccounts(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": accounts})
}

func (h *RESTHandler) handleListAccountProjects(w http.ResponseWriter, r *http.Request) {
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
	includeArchived := r.URL.Query().Get("include_archived") == "true"
	projects, err := h.store.ListProjects(r.Context(), acc.ID, includeArchived, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"account_id":    acc.ID,
		"account_alias": acc.Alias,
		"count":         len(projects),
		"projects":      projects,
	})
}

func (h *RESTHandler) handleCreateProject(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusCreated, prj)
}

func (h *RESTHandler) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title          string   `json:"title"`
		Brief          string   `json:"brief"`
		Account        string   `json:"account"`
		Project        string   `json:"project"`
		Role           string   `json:"role"`
		Priority       int      `json:"priority"`
		IdempotencyKey string   `json:"idempotency_key"`
		TimeoutSeconds int      `json:"timeout_seconds"`
		FileIDs        []string `json:"file_ids"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.IdempotencyKey == "" {
		body.IdempotencyKey = strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	}
	source := model.TaskSourceLocalAPI
	if key := auth.APIKeyFromContext(r.Context()); key != nil && key.Scope == model.ScopeCommander {
		source = model.TaskSourceCommanderMCP
	}
	task, deduped, err := h.scheduler.EnqueueTask(r.Context(), scheduler.DispatchRequest{
		Source:         source,
		Title:          body.Title,
		Brief:          body.Brief,
		Account:        body.Account,
		Project:        body.Project,
		Role:           body.Role,
		Priority:       body.Priority,
		IdempotencyKey: body.IdempotencyKey,
		TimeoutSeconds: body.TimeoutSeconds,
		InputFileIDs:   body.FileIDs,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	statusCode := http.StatusCreated
	if deduped {
		statusCode = http.StatusOK
	}
	writeJSON(w, statusCode, map[string]any{
		"task_id":      task.ID,
		"deduplicated": deduped,
		"task":         task,
	})
}

func (h *RESTHandler) handleGetTask(w http.ResponseWriter, r *http.Request) {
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

func (h *RESTHandler) handleWaitTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	timeoutSec := 60
	if raw := r.URL.Query().Get("timeout_s"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			timeoutSec = n
		}
	}
	task, err := h.scheduler.WaitTask(r.Context(), taskID, timeoutSec)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "task not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	files, _ := h.store.ListFilesByTask(r.Context(), task.ID)
	files = h.files.AttachDownloadURLs(r.Context(), files, requestBaseURL(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"task":  task,
		"files": files,
	})
}

func (h *RESTHandler) handleReplyTask(w http.ResponseWriter, r *http.Request) {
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

func (h *RESTHandler) handleCancelTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	task, err := h.scheduler.CancelTask(r.Context(), taskID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "task not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task})
}

func (h *RESTHandler) handleSubmitResult(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	var body struct {
		Summary string                      `json:"summary"`
		Files   []scheduler.SubmitFileInput `json:"files"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	key := auth.APIKeyFromContext(r.Context())
	task, err := h.scheduler.SubmitResult(r.Context(), key, taskID, body.Summary, body.Files)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "task": task})
}

func (h *RESTHandler) handleUploadFile(w http.ResponseWriter, r *http.Request) {
	// Allow either local API key OR authenticated admin panel session
	authorized := h.authMgr.ValidateAdminRequest(r)
	if !authorized {
		token := auth.ExtractBearer(r)
		if token != "" {
			if key, err := h.authMgr.VerifyBearerToken(r.Context(), token); err == nil && key.Scope == model.ScopeLocal {
				authorized = true
			}
		}
	}
	if !authorized {
		writeError(w, http.StatusUnauthorized, "requires local API key or admin session")
		return
	}

	if err := r.ParseMultipartForm(service.MaxFileBytes); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form: "+err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing 'file' form field")
		return
	}
	defer file.Close()

	taskID := strings.TrimSpace(r.FormValue("task_id"))
	projectID := strings.TrimSpace(r.FormValue("project_id"))
	rec, err := h.files.SaveReader(
		r.Context(),
		"upload",
		header.Filename,
		header.Header.Get("Content-Type"),
		file,
		taskID,
		projectID,
		"",
	)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rec.DownloadURL = h.files.SignedDownloadURL(r.Context(), rec.ID, requestBaseURL(r))
	writeJSON(w, http.StatusCreated, rec)
}

func (h *RESTHandler) handleDownloadFile(w http.ResponseWriter, r *http.Request) {
	fileID := r.PathValue("id")
	exp := r.URL.Query().Get("exp")
	sig := r.URL.Query().Get("sig")

	authorized := h.files.VerifySignedDownload(fileID, exp, sig)
	if !authorized && h.authMgr.ValidateAdminRequest(r) {
		authorized = true
	}
	if !authorized {
		if token := auth.ExtractBearer(r); token != "" {
			if _, err := h.authMgr.VerifyBearerToken(r.Context(), token); err == nil {
				authorized = true
			}
		}
	}
	if !authorized {
		writeError(w, http.StatusForbidden, "invalid or expired file signature")
		return
	}

	rec, err := h.store.GetFile(r.Context(), fileID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "file not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	w.Header().Set("Content-Type", rec.MediaType)
	disp := "attachment"
	if strings.HasPrefix(rec.MediaType, "image/") || strings.HasPrefix(rec.MediaType, "text/") || rec.MediaType == "application/pdf" {
		disp = "inline"
	}
	w.Header().Set("Content-Disposition", disp+`; filename="`+strings.ReplaceAll(rec.OriginalName, `"`, "")+`"`)
	http.ServeFile(w, r, h.files.DiskPath(rec))
}
