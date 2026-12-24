package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"hark-pool/internal/auth"
	"hark-pool/internal/db"
	"hark-pool/internal/model"
	"hark-pool/internal/scheduler"
	"hark-pool/internal/service"
)

type Server struct {
	store     *db.Store
	authMgr   *auth.Manager
	pool      *service.PoolService
	projects  *service.ProjectService
	files     *service.FileService
	scheduler *scheduler.Scheduler
	logger    *slog.Logger

	commanderMCP *mcp.Server
	workerMCP    *mcp.Server
	httpHandler  http.Handler
}

func New(
	store *db.Store,
	authMgr *auth.Manager,
	pool *service.PoolService,
	projects *service.ProjectService,
	files *service.FileService,
	sched *scheduler.Scheduler,
	logger *slog.Logger,
) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		store:     store,
		authMgr:   authMgr,
		pool:      pool,
		projects:  projects,
		files:     files,
		scheduler: sched,
		logger:    logger,
	}

	s.commanderMCP = s.buildCommanderServer()
	s.workerMCP = s.buildWorkerServer()

	streamable := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		k := auth.APIKeyFromContext(r.Context())
		if k == nil {
			return nil
		}
		switch k.Scope {
		case model.ScopeCommander, model.ScopeLocal:
			return s.commanderMCP
		case model.ScopeWorkerSubmit:
			return s.workerMCP
		default:
			return nil
		}
	}, &mcp.StreamableHTTPOptions{
		Stateless:                  true,
		DisableLocalhostProtection: true,
		StreamKeepAlive:            15 * time.Second,
		Logger:                     logger,
	})

	s.httpHandler = s.bearerAuthMiddleware(streamable)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.httpHandler.ServeHTTP(w, r)
}

func (s *Server) bearerAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := auth.ExtractBearer(r)
		if token == "" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="hark-pool"`)
			http.Error(w, `{"error":"missing Authorization: Bearer <api_key>"}`, http.StatusUnauthorized)
			return
		}
		key, err := s.authMgr.VerifyBearerToken(r.Context(), token)
		if err != nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="hark-pool", error="invalid_token"`)
			http.Error(w, `{"error":"invalid or revoked api key"}`, http.StatusUnauthorized)
			return
		}
		ctx := auth.WithAPIKey(r.Context(), key)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// =========================================================================
// Compact JSON helper
// =========================================================================

func jsonResult(v any) (*mcp.CallToolResult, any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: string(raw)},
		},
	}, v, nil
}

// =========================================================================
// Commander / Local MCP Server Tools
// =========================================================================

func (s *Server) buildCommanderServer() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "hark-pool",
		Version: "1.0.0",
	}, nil)

	// 1. pool_status
	type poolStatusIn struct{}
	mcp.AddTool(srv, &mcp.Tool{
		Name: "pool_status",
		Description: "Check the health, remaining daily/monthly quota, project count, and busy/idle status of all Hark accounts in the pool. Call this first to verify connectivity or inspect available workers before dispatching work.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ poolStatusIn) (*mcp.CallToolResult, any, error) {
		accounts, err := s.store.ListAccounts(ctx)
		if err != nil {
			return nil, nil, err
		}
		counts, _ := s.store.CountTasksByStatus(ctx)
		cfg, _ := s.store.GetRuntimeSettings(ctx)

		type accSummary struct {
			ID            string   `json:"id"`
			Alias         string   `json:"alias"`
			Role          string   `json:"role"`
			Specialty     []string `json:"specialty"`
			Status        string   `json:"status"`
			Enabled       bool     `json:"enabled"`
			Plan          string   `json:"plan"`
			DailyLeftPct  int      `json:"daily_left_pct"`
			MonthlyLeftPct int     `json:"monthly_left_pct"`
			ProjectCount  int      `json:"project_count"`
			ActiveTasks   int      `json:"active_tasks"`
			Busy          bool     `json:"busy"`
		}
		items := make([]accSummary, 0, len(accounts))
		for _, a := range accounts {
			items = append(items, accSummary{
				ID:             a.ID,
				Alias:          a.Alias,
				Role:           a.Role,
				Specialty:      a.Specialty,
				Status:         a.Status,
				Enabled:        a.Enabled,
				Plan:           a.PlanName,
				DailyLeftPct:   a.DailyRemainingPct,
				MonthlyLeftPct: a.MonthlyRemainingPct,
				ProjectCount:   a.ProjectCount,
				ActiveTasks:    a.ActiveTasks,
				Busy:           a.ActiveTasks >= cfg.AccountConcurrency,
			})
		}
		return jsonResult(map[string]any{
			"ok":                  true,
			"account_concurrency": cfg.AccountConcurrency,
			"accounts":            items,
			"tasks_queued":        counts[model.TaskStatusQueued],
			"tasks_running":       counts[model.TaskStatusRunning] + counts[model.TaskStatusDispatched],
			"tasks_awaiting":      counts[model.TaskStatusAwaitingClarification],
		})
	})

	// 2. list_projects
	type listProjectsIn struct {
		Account         string `json:"account,omitempty" jsonschema:"Optional account alias or ID (e.g. 'qq', 'github', 'gmail'). Omit to list projects across all accounts."`
		IncludeArchived bool   `json:"include_archived,omitempty" jsonschema:"Include archived projects (default false)."`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_projects",
		Description: "List Hark Projects (isolated worker workspaces) with their id, title, account, role_tags, busy state, and task count.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listProjectsIn) (*mcp.CallToolResult, any, error) {
		var accID string
		if strings.TrimSpace(in.Account) != "" {
			acc, err := s.store.GetAccount(ctx, in.Account)
			if err != nil {
				return nil, nil, fmt.Errorf("account not found: %s", in.Account)
			}
			accID = acc.ID
		}
		projects, err := s.store.ListProjects(ctx, accID, in.IncludeArchived, false)
		if err != nil {
			return nil, nil, err
		}
		type projItem struct {
			ID           string   `json:"id"`
			Account      string   `json:"account"`
			Title        string   `json:"title"`
			RoleTags     []string `json:"role_tags"`
			Archived     bool     `json:"archived"`
			Busy         bool     `json:"busy"`
			BusyTaskID   string   `json:"busy_task_id,omitempty"`
			TaskCount    int      `json:"task_count"`
		}
		out := make([]projItem, 0, len(projects))
		for _, p := range projects {
			out = append(out, projItem{
				ID:         p.ID,
				Account:    p.AccountAlias,
				Title:      p.Title,
				RoleTags:   p.RoleTags,
				Archived:   p.Archived,
				Busy:       p.Busy(),
				BusyTaskID: p.BusyTaskID,
				TaskCount:  p.TaskCount,
			})
		}
		return jsonResult(map[string]any{
			"count":    len(out),
			"projects": out,
		})
	})

	// 3. dispatch_task
	type dispatchTaskIn struct {
		Title          string `json:"title" jsonschema:"Short descriptive task title."`
		Brief          string `json:"brief" jsonschema:"Complete task instructions, context, and expected deliverable for the worker Hark agent."`
		Account        string `json:"account,omitempty" jsonschema:"Optional target account alias or ID (e.g. 'qq' or 'github'). Leave empty for automatic routing."`
		Project        string `json:"project,omitempty" jsonschema:"Optional target project ID or exact title. Leave empty to auto-pick an idle project."`
		Role           string `json:"role,omitempty" jsonschema:"Optional role tag for auto-routing (e.g. 'research', 'writing', 'code', 'image')."`
		Priority       int    `json:"priority,omitempty" jsonschema:"Optional integer priority (higher runs first, default 0)."`
		IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"Optional unique key to prevent duplicate dispatch on retries."`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name: "dispatch_task",
		Description: "Dispatch an asynchronous task to a worker Hark account/project. Returns task_id and assignment immediately. Follow up with wait_task(task_id) to collect the final result.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in dispatchTaskIn) (*mcp.CallToolResult, any, error) {
		source := model.TaskSourceCommanderMCP
		if k := auth.APIKeyFromContext(ctx); k != nil && k.Scope == model.ScopeLocal {
			source = model.TaskSourceLocalAPI
		}
		task, deduped, err := s.scheduler.EnqueueTask(ctx, scheduler.DispatchRequest{
			Source:         source,
			Title:          in.Title,
			Brief:          in.Brief,
			Account:        in.Account,
			Project:        in.Project,
			Role:           in.Role,
			Priority:       in.Priority,
			IdempotencyKey: in.IdempotencyKey,
		})
		if err != nil {
			return nil, nil, err
		}
		return jsonResult(map[string]any{
			"task_id":          task.ID,
			"status":           task.Status,
			"deduplicated":     deduped,
			"assigned_account": task.AssignedAccountAlias,
			"assigned_project": task.AssignedProjectTitle,
			"project_id":       task.AssignedProjectID,
		})
	})

	// 4. wait_task
	type waitTaskIn struct {
		TaskID   string `json:"task_id" jsonschema:"The task_id returned by dispatch_task."`
		TimeoutS int    `json:"timeout_s,omitempty" jsonschema:"Seconds to long-poll before returning current state (default 60, max 120). If still running when returned, call wait_task again on the same task_id rather than re-dispatching."`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name: "wait_task",
		Description: "Long-poll on the server until task_id reaches done, awaiting_clarification, failed, or cancelled (up to 120s per call). Returns result text, summary, clarification question, and signed file download URLs.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in waitTaskIn) (*mcp.CallToolResult, any, error) {
		if strings.TrimSpace(in.TaskID) == "" {
			return nil, nil, errors.New("task_id is required")
		}
		task, err := s.scheduler.WaitTask(ctx, in.TaskID, in.TimeoutS)
		if err != nil {
			return nil, nil, err
		}
		return jsonResult(s.compactTaskPayload(ctx, task))
	})

	// 5. get_task
	type getTaskIn struct {
		TaskID string `json:"task_id" jsonschema:"The task_id to inspect."`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "get_task",
		Description: "Immediately fetch the current status, assignment, result, clarification question, and file links for a task without waiting.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getTaskIn) (*mcp.CallToolResult, any, error) {
		task, err := s.store.GetTask(ctx, in.TaskID)
		if err != nil {
			return nil, nil, err
		}
		return jsonResult(s.compactTaskPayload(ctx, task))
	})

	// 6. reply_task
	type replyTaskIn struct {
		TaskID  string `json:"task_id" jsonschema:"The task_id currently in awaiting_clarification state."`
		Message string `json:"message" jsonschema:"Answer or additional instructions to continue the task in the same Hark project session."`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "reply_task",
		Description: "Send a clarification reply to a worker task in awaiting_clarification state and resume polling in the same Hark project conversation.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in replyTaskIn) (*mcp.CallToolResult, any, error) {
		task, err := s.scheduler.ReplyTask(ctx, in.TaskID, in.Message)
		if err != nil {
			return nil, nil, err
		}
		return jsonResult(map[string]any{
			"task_id": task.ID,
			"status":  task.Status,
			"message": "Reply sent and worker resumed.",
		})
	})

	// 7. cancel_task
	type cancelTaskIn struct {
		TaskID string `json:"task_id" jsonschema:"The task_id to cancel."`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "cancel_task",
		Description: "Cancel a queued, running, or awaiting_clarification task and immediately free the assigned project.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in cancelTaskIn) (*mcp.CallToolResult, any, error) {
		task, err := s.scheduler.CancelTask(ctx, in.TaskID)
		if err != nil {
			return nil, nil, err
		}
		return jsonResult(map[string]any{
			"task_id": task.ID,
			"status":  task.Status,
		})
	})

	// 8. create_project
	type createProjectIn struct {
		Account  string   `json:"account" jsonschema:"Target account alias or ID (e.g. 'qq' or 'github')."`
		Name     string   `json:"name" jsonschema:"Desired project name (a short random suffix is appended automatically to identify it)."`
		RoleTags []string `json:"role_tags,omitempty" jsonschema:"Optional routing role tags such as ['research', 'writing'] or ['code', 'image']."`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "create_project",
		Description: "Create a new isolated Hark Project on the specified account (via its main chat + project list diff) and tag it for routing.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createProjectIn) (*mcp.CallToolResult, any, error) {
		prj, err := s.projects.CreateProject(ctx, in.Account, in.Name, in.RoleTags)
		if err != nil {
			return nil, nil, err
		}
		return jsonResult(map[string]any{
			"project_id":           prj.ID,
			"hark_conversation_id": prj.HarkConversationID,
			"account":              prj.AccountAlias,
			"title":                prj.Title,
			"role_tags":            prj.RoleTags,
		})
	})

	return srv
}

// =========================================================================
// Worker-Only MCP Server (worker_submit scope)
// =========================================================================

func (s *Server) buildWorkerServer() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "hark-pool-worker",
		Version: "1.0.0",
	}, nil)

	type submitResultIn struct {
		TaskID  string                      `json:"task_id" jsonschema:"The task_id from the [Task ID: tsk_...] header in your task brief."`
		Summary string                      `json:"summary" jsonschema:"Complete structured summary / final answer of the completed task."`
		Files   []scheduler.SubmitFileInput `json:"files,omitempty" jsonschema:"Optional list of output files ({file_id} or {name, url} or {name, media_type, content_base64})."`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "submit_result",
		Description: "Submit the structured final result for a task assigned to your Hark worker account. Marks the task done immediately.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in submitResultIn) (*mcp.CallToolResult, any, error) {
		key := auth.APIKeyFromContext(ctx)
		task, err := s.scheduler.SubmitResult(ctx, key, in.TaskID, in.Summary, in.Files)
		if err != nil {
			return nil, nil, err
		}
		return jsonResult(map[string]any{
			"ok":      true,
			"task_id": task.ID,
			"status":  task.Status,
		})
	})

	return srv
}

func (s *Server) compactTaskPayload(ctx context.Context, task *model.Task) map[string]any {
	files, _ := s.store.ListFilesByIDs(ctx, task.OutputFileIDs)
	if len(files) == 0 {
		files, _ = s.store.ListFilesByTask(ctx, task.ID)
	}
	type fileOut struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		MediaType   string `json:"media_type"`
		SizeBytes   int64  `json:"size_bytes"`
		DownloadURL string `json:"download_url"`
	}
	fileList := make([]fileOut, 0, len(files))
	for _, f := range files {
		if f.Direction != "output" {
			continue
		}
		fileList = append(fileList, fileOut{
			ID:          f.ID,
			Name:        f.OriginalName,
			MediaType:   f.MediaType,
			SizeBytes:   f.SizeBytes,
			DownloadURL: s.files.SignedDownloadURL(ctx, f.ID, ""),
		})
	}
	out := map[string]any{
		"task_id":          task.ID,
		"title":            task.Title,
		"status":           task.Status,
		"source":           task.Source,
		"assigned_account": task.AssignedAccountAlias,
		"assigned_project": task.AssignedProjectTitle,
		"project_id":       task.AssignedProjectID,
	}
	if task.ResultSource != "" {
		out["result_source"] = task.ResultSource
	}
	if task.ResultSummary != "" {
		out["result_summary"] = task.ResultSummary
	}
	if task.ResultText != "" {
		out["result_text"] = task.ResultText
	}
	if task.ClarificationQuestion != "" {
		out["clarification_question"] = task.ClarificationQuestion
	}
	if task.ErrorMessage != "" {
		out["error"] = task.ErrorMessage
	}
	if len(fileList) > 0 {
		out["files"] = fileList
	}
	return out
}
