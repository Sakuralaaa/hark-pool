package scheduler

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"hark-pool/internal/crypto"
	"hark-pool/internal/db"
	"hark-pool/internal/hark"
	"hark-pool/internal/model"
	"hark-pool/internal/service"
)

type DispatchRequest struct {
	Source         string
	Title          string
	Brief          string
	Account        string
	Project        string
	Role           string
	Priority       int
	IdempotencyKey string
	TimeoutSeconds int
	InputFileIDs   []string
}

type SubmitFileInput struct {
	FileID        string `json:"file_id,omitempty"`
	Name          string `json:"name,omitempty"`
	MediaType     string `json:"media_type,omitempty"`
	ContentBase64 string `json:"content_base64,omitempty"`
	URL           string `json:"url,omitempty"`
}

// Scheduler orchestrates task routing, dispatch, polling, clarification, recovery, keepalive, and project sync.
type Scheduler struct {
	store    *db.Store
	pool     *service.PoolService
	projects *service.ProjectService
	files    *service.FileService
	logger   *slog.Logger

	notifyCh chan struct{}
	stopCh   chan struct{}
	wg       sync.WaitGroup

	// Active poller cancel funcs by taskID
	runMu      sync.Mutex
	runCancels map[string]context.CancelFunc

	// Waiter hub for wait_task long polling
	waitMu  sync.Mutex
	waiters map[string]map[chan struct{}]struct{}
}

func New(store *db.Store, pool *service.PoolService, projects *service.ProjectService, files *service.FileService, logger *slog.Logger) *Scheduler {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Scheduler{
		store:      store,
		pool:       pool,
		projects:   projects,
		files:      files,
		logger:     logger,
		notifyCh:   make(chan struct{}, 16),
		stopCh:     make(chan struct{}),
		runCancels: make(map[string]context.CancelFunc),
		waiters:    make(map[string]map[chan struct{}]struct{}),
	}
	pool.SetOnAccountExpired(func(accountID, alias string) {
		s.Nudge()
	})
	return s
}

func (s *Scheduler) Start(ctx context.Context) {
	// 1. Recover any in-flight tasks from before container restart
	s.resumeInFlightTasks(ctx)

	// 2. Dispatch loop
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.dispatchLoop(ctx)
	}()

	// 3. Keepalive & Project Sync loop
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.maintenanceLoop(ctx)
	}()
}

func (s *Scheduler) Stop() {
	close(s.stopCh)
	s.runMu.Lock()
	for _, cancel := range s.runCancels {
		cancel()
	}
	s.runMu.Unlock()
	s.wg.Wait()
}

func (s *Scheduler) Nudge() {
	select {
	case s.notifyCh <- struct{}{}:
	default:
	}
}

func (s *Scheduler) broadcastTaskUpdate(taskID string) {
	s.waitMu.Lock()
	subs := s.waiters[taskID]
	for ch := range subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	s.waitMu.Unlock()
}

func (s *Scheduler) subscribeTask(taskID string) (chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	s.waitMu.Lock()
	if s.waiters[taskID] == nil {
		s.waiters[taskID] = make(map[chan struct{}]struct{})
	}
	s.waiters[taskID][ch] = struct{}{}
	s.waitMu.Unlock()

	unsub := func() {
		s.waitMu.Lock()
		if subs := s.waiters[taskID]; subs != nil {
			delete(subs, ch)
			if len(subs) == 0 {
				delete(s.waiters, taskID)
			}
		}
		s.waitMu.Unlock()
	}
	return ch, unsub
}

// =========================================================================
// Public Task Lifecycle API
// =========================================================================

func (s *Scheduler) EnqueueTask(ctx context.Context, req DispatchRequest) (*model.Task, bool, error) {
	title := strings.TrimSpace(req.Title)
	brief := strings.TrimSpace(req.Brief)
	if title == "" {
		return nil, false, errors.New("title is required")
	}
	if brief == "" {
		return nil, false, errors.New("brief is required")
	}

	// Idempotency check
	if idem := strings.TrimSpace(req.IdempotencyKey); idem != "" {
		if existing, err := s.store.GetTaskByIdempotencyKey(ctx, idem); err == nil && existing != nil {
			return existing, true, nil
		}
	}

	cfg, _ := s.store.GetRuntimeSettings(ctx)
	timeoutSec := req.TimeoutSeconds
	if timeoutSec <= 0 {
		timeoutSec = cfg.TaskTimeoutSeconds
	}
	if timeoutSec < 30 {
		timeoutSec = 30
	}

	idHex, err := crypto.RandomHex(6)
	if err != nil {
		return nil, false, err
	}
	source := req.Source
	if source == "" {
		source = model.TaskSourceLocalAPI
	}

	task, err := s.store.CreateTask(ctx, model.Task{
		ID:               "tsk_" + idHex,
		IdempotencyKey:   strings.TrimSpace(req.IdempotencyKey),
		Source:           source,
		Title:            title,
		Brief:            brief,
		RequestedAccount: strings.TrimSpace(req.Account),
		RequestedProject: strings.TrimSpace(req.Project),
		RequestedRole:    strings.ToLower(strings.TrimSpace(req.Role)),
		Priority:         req.Priority,
		Status:           model.TaskStatusQueued,
		TimeoutSeconds:   timeoutSec,
		InputFileIDs:     req.InputFileIDs,
	})
	if err != nil {
		// Handle race on duplicate idempotency_key
		if idem := strings.TrimSpace(req.IdempotencyKey); idem != "" {
			if existing, gerr := s.store.GetTaskByIdempotencyKey(ctx, idem); gerr == nil && existing != nil {
				return existing, true, nil
			}
		}
		return nil, false, err
	}

	_ = s.store.AddTaskEvent(ctx, task.ID, "queued", fmt.Sprintf("source=%s priority=%d role=%s account=%s project=%s",
		task.Source, task.Priority, task.RequestedRole, task.RequestedAccount, task.RequestedProject))

	// Try immediate dispatch synchronously so caller can see assigned account/project right away when a slot is free!
	s.tryDispatchQueued(ctx)
	s.Nudge()

	updated, err := s.store.GetTask(ctx, task.ID)
	if err != nil {
		return task, false, nil
	}
	return updated, false, nil
}

func (s *Scheduler) WaitTask(ctx context.Context, taskID string, timeoutSec int) (*model.Task, error) {
	if timeoutSec <= 0 {
		timeoutSec = 60
	}
	if timeoutSec > 120 {
		timeoutSec = 120
	}

	ch, unsub := s.subscribeTask(taskID)
	defer unsub()

	task, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if task.IsWaitStop() {
		return task, nil
	}

	timer := time.NewTimer(time.Duration(timeoutSec) * time.Second)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			t, gerr := s.store.GetTask(context.Background(), taskID)
			if gerr == nil {
				return t, nil
			}
			return nil, ctx.Err()
		case <-timer.C:
			return s.store.GetTask(ctx, taskID)
		case <-ch:
			t, err := s.store.GetTask(ctx, taskID)
			if err != nil {
				return nil, err
			}
			if t.IsWaitStop() {
				return t, nil
			}
		}
	}
}

func (s *Scheduler) ReplyTask(ctx context.Context, taskID, message string) (*model.Task, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		return nil, errors.New("reply message is required")
	}
	task, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if task.Status != model.TaskStatusAwaitingClarification {
		return nil, fmt.Errorf("task %s is in status %s, expected awaiting_clarification", task.ID, task.Status)
	}
	if task.AssignedAccountID == "" || task.HarkConversationID == "" {
		return nil, errors.New("task has no assigned conversation")
	}

	acc, err := s.store.GetAccount(ctx, task.AssignedAccountID)
	if err != nil {
		return nil, err
	}
	client, err := s.pool.ClientForAccount(ctx, acc.ID)
	if err != nil {
		return nil, err
	}

	userMsgID, err := client.SendMessage(ctx, task.HarkConversationID, message, acc.HarkUserID, "", nil)
	if err != nil {
		if hark.IsAuthError(err) {
			s.pool.HandleAccountExpired(ctx, acc.ID, acc.Alias, "Session expired while replying to clarification")
		}
		return nil, fmt.Errorf("send clarification reply: %w", err)
	}

	if err := s.store.MarkTaskRunning(ctx, task.ID, userMsgID); err != nil {
		return nil, err
	}
	_ = s.store.AddTaskEvent(ctx, task.ID, "replied", fmt.Sprintf("clarification reply sent (msg=%s)", userMsgID))
	s.broadcastTaskUpdate(task.ID)

	updated, err := s.store.GetTask(ctx, task.ID)
	if err != nil {
		return nil, err
	}
	s.launchPoller(updated)
	return updated, nil
}

func (s *Scheduler) CancelTask(ctx context.Context, taskID string) (*model.Task, error) {
	if err := s.store.CancelTask(ctx, taskID); err != nil {
		return nil, err
	}
	s.cancelRunner(taskID)
	_ = s.store.AddTaskEvent(ctx, taskID, "cancelled", "cancelled by caller")
	s.broadcastTaskUpdate(taskID)
	s.Nudge()
	return s.store.GetTask(ctx, taskID)
}

func (s *Scheduler) RetryTask(ctx context.Context, taskID string) (*model.Task, error) {
	task, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if task.Status != model.TaskStatusFailed && task.Status != model.TaskStatusCancelled {
		return nil, fmt.Errorf("only failed or cancelled tasks can be retried (current=%s)", task.Status)
	}
	if err := s.store.RequeueTask(ctx, task.ID, true, true, false, ""); err != nil {
		return nil, err
	}
	_ = s.store.AddTaskEvent(ctx, task.ID, "requeued", "manual retry requested")
	s.broadcastTaskUpdate(task.ID)
	s.tryDispatchQueued(ctx)
	s.Nudge()
	return s.store.GetTask(ctx, task.ID)
}

// SubmitResult handles structured worker submissions via MCP submit_result or REST.
func (s *Scheduler) SubmitResult(ctx context.Context, apiKey *model.APIKey, taskID, summary string, submittedFiles []SubmitFileInput) (*model.Task, error) {
	taskID = strings.TrimSpace(taskID)
	summary = strings.TrimSpace(summary)
	if taskID == "" || summary == "" {
		return nil, errors.New("task_id and summary are required")
	}
	task, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if task.Status == model.TaskStatusCancelled {
		return nil, errors.New("task has already been cancelled")
	}
	// Account binding enforcement: if key is bound to a specific account, restrict submission to that account's tasks
	if apiKey != nil && apiKey.BoundAccountID != "" {
		if task.AssignedAccountID != apiKey.BoundAccountID {
			return nil, errors.New("forbidden: this api key is not authorized for the target task's account")
		}
	}

	outputFileIDs := append([]string{}, task.OutputFileIDs...)
	seen := map[string]bool{}
	for _, id := range outputFileIDs {
		seen[id] = true
	}

	var extraLinks []string
	for _, sf := range submittedFiles {
		if sf.FileID != "" {
			if rec, err := s.store.GetFile(ctx, sf.FileID); err == nil && !seen[rec.ID] {
				seen[rec.ID] = true
				outputFileIDs = append(outputFileIDs, rec.ID)
			}
			continue
		}
		if sf.ContentBase64 != "" {
			raw, err := base64.StdEncoding.DecodeString(sf.ContentBase64)
			if err != nil {
				continue
			}
			name := sf.Name
			if name == "" {
				name = "deliverable.bin"
			}
			if rec, err := s.files.SaveBytes(ctx, "output", name, sf.MediaType, raw, task.ID, task.AssignedProjectID, task.AssignedAccountID); err == nil && !seen[rec.ID] {
				seen[rec.ID] = true
				outputFileIDs = append(outputFileIDs, rec.ID)
			}
			continue
		}
		if sf.URL != "" {
			label := sf.Name
			if label == "" {
				label = sf.URL
			}
			extraLinks = append(extraLinks, fmt.Sprintf("- [%s](%s)", label, sf.URL))
		}
	}

	resultText := summary
	if len(extraLinks) > 0 {
		resultText += "\n\nAttachments:\n" + strings.Join(extraLinks, "\n")
	}

	if err := s.store.CompleteTask(ctx, task.ID, "submit_result", summary, resultText, task.LastAssistantMessageID, outputFileIDs); err != nil {
		return nil, err
	}
	s.cancelRunner(task.ID)
	_ = s.store.AddTaskEvent(ctx, task.ID, "result_submitted", fmt.Sprintf("structured submit_result received (files=%d)", len(outputFileIDs)))
	_ = s.store.AddTaskEvent(ctx, task.ID, "done", "completed via submit_result")
	s.broadcastTaskUpdate(task.ID)
	s.Nudge()

	return s.store.GetTask(ctx, task.ID)
}

// =========================================================================
// Internal Scheduling, Routing & Execution Loops
// =========================================================================

func (s *Scheduler) resumeInFlightTasks(ctx context.Context) {
	active, err := s.store.ListActiveTasks(ctx)
	if err != nil {
		s.logger.Error("failed to list active tasks on boot", "err", err)
		return
	}
	for _, t := range active {
		task := t
		if task.LastUserMessageID != "" && task.AssignedAccountID != "" && task.HarkConversationID != "" {
			s.logger.Info("resuming running task after restart", "task_id", task.ID, "project", task.AssignedProjectTitle)
			_ = s.store.AddTaskEvent(ctx, task.ID, "resumed", "resumed polling after container restart")
			s.launchPoller(&task)
		} else {
			s.logger.Info("requeueing incomplete dispatched task after restart", "task_id", task.ID)
			_ = s.store.RequeueTask(ctx, task.ID, false, true, false, "requeued after restart before message send")
			_ = s.store.AddTaskEvent(ctx, task.ID, "requeued", "requeued after container restart")
		}
	}
}

func (s *Scheduler) dispatchLoop(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stopCh:
			return
		case <-s.notifyCh:
			s.tryDispatchQueued(ctx)
		case <-ticker.C:
			s.tryDispatchQueued(ctx)
		}
	}
}

func (s *Scheduler) maintenanceLoop(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	var lastKeepalive, lastSync time.Time

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stopCh:
			return
		case <-ticker.C:
			cfg, err := s.store.GetRuntimeSettings(ctx)
			if err != nil {
				continue
			}
			now := time.Now()
			if now.Sub(lastKeepalive) >= time.Duration(cfg.KeepaliveIntervalMinutes)*time.Minute {
				lastKeepalive = now
				go s.pool.KeepaliveAll(ctx)
			}
			if now.Sub(lastSync) >= time.Duration(cfg.SyncIntervalMinutes)*time.Minute {
				lastSync = now
				go s.projects.SyncAllAccounts(ctx)
			}
		}
	}
}

func (s *Scheduler) tryDispatchQueued(ctx context.Context) {
	queued, err := s.store.ListQueuedTasks(ctx)
	if err != nil || len(queued) == 0 {
		return
	}
	cfg, err := s.store.GetRuntimeSettings(ctx)
	if err != nil {
		cfg = model.DefaultSettings()
	}

	for _, task := range queued {
		acc, prj := s.selectTarget(ctx, task, cfg)
		if acc == nil || prj == nil {
			continue
		}
		claimed, err := s.store.AssignTaskAtomically(ctx, task.ID, acc.ID, prj.ID, prj.HarkConversationID)
		if err != nil || !claimed {
			continue
		}
		_ = s.store.AddTaskEvent(ctx, task.ID, "dispatched", fmt.Sprintf("account=%s project=%s (%s)", acc.Alias, prj.Title, prj.HarkConversationID))
		s.broadcastTaskUpdate(task.ID)

		assignedTask, err := s.store.GetTask(ctx, task.ID)
		if err != nil {
			continue
		}
		s.launchSenderAndPoller(assignedTask)
	}
}

type scoredCandidate struct {
	account model.Account
	project model.Project
	score   int
}

func (s *Scheduler) selectTarget(ctx context.Context, task model.Task, cfg model.RuntimeSettings) (*model.Account, *model.Project) {
	accounts, err := s.store.ListAccounts(ctx)
	if err != nil || len(accounts) == 0 {
		return nil, nil
	}
	accByID := make(map[string]model.Account, len(accounts))
	for _, a := range accounts {
		accByID[a.ID] = a
	}

	accountEligible := func(a model.Account) bool {
		if !a.Enabled || a.Status != model.AccountStatusHealthy {
			return false
		}
		if a.ActiveTasks >= cfg.AccountConcurrency {
			return false
		}
		if a.DailyLimit > 0 && a.DailyRemainingPct < cfg.QuotaMinDailyPct {
			return false
		}
		if a.MonthlyLimit > 0 && a.MonthlyRemainingPct < cfg.QuotaMinMonthlyPct {
			return false
		}
		return true
	}

	// Case 1: Explicit project requested
	if task.RequestedProject != "" {
		var accFilter string
		if task.RequestedAccount != "" {
			if a, err := s.store.GetAccount(ctx, task.RequestedAccount); err == nil {
				accFilter = a.ID
			}
		}
		prj, err := s.store.FindProjectByAccountAndIdentifier(ctx, accFilter, task.RequestedProject)
		if err != nil || prj.Archived || prj.Busy() || prj.Kind != "project" {
			return nil, nil
		}
		acc, ok := accByID[prj.AccountID]
		if !ok || !accountEligible(acc) {
			return nil, nil
		}
		return &acc, prj
	}

	// Case 2: Explicit account requested (or auto-route across all eligible accounts)
	var targetAccountID string
	if task.RequestedAccount != "" {
		a, err := s.store.GetAccount(ctx, task.RequestedAccount)
		if err != nil {
			return nil, nil
		}
		acc, ok := accByID[a.ID]
		if !ok || !accountEligible(acc) {
			return nil, nil
		}
		targetAccountID = acc.ID
	}

	projects, err := s.store.ListProjects(ctx, targetAccountID, false, false)
	if err != nil || len(projects) == 0 {
		return nil, nil
	}

	var candidates []scoredCandidate
	reqRole := strings.ToLower(strings.TrimSpace(task.RequestedRole))

	for _, prj := range projects {
		if prj.Archived || prj.Busy() || prj.Kind != "project" {
			continue
		}
		acc, ok := accByID[prj.AccountID]
		if !ok || !accountEligible(acc) {
			continue
		}
		score := 0
		if reqRole != "" {
			if containsTag(prj.RoleTags, reqRole) {
				score += 100
			}
			if containsTag(acc.Specialty, reqRole) {
				score += 40
			}
		}
		if acc.Role == model.AccountRoleWorker {
			score += 20
		}
		minQuota := acc.DailyRemainingPct
		if acc.MonthlyRemainingPct < minQuota {
			minQuota = acc.MonthlyRemainingPct
		}
		score += minQuota / 2
		candidates = append(candidates, scoredCandidate{
			account: acc,
			project: prj,
			score:   score,
		})
	}

	if len(candidates) == 0 {
		return nil, nil
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		var ti, tj int64
		if candidates[i].project.LastTaskAt != nil {
			ti = *candidates[i].project.LastTaskAt
		}
		if candidates[j].project.LastTaskAt != nil {
			tj = *candidates[j].project.LastTaskAt
		}
		if ti != tj {
			return ti < tj
		}
		return candidates[i].project.CreatedAt < candidates[j].project.CreatedAt
	})

	best := candidates[0]
	return &best.account, &best.project
}

func (s *Scheduler) registerRunner(taskID string) (context.Context, func()) {
	rctx, cancel := context.WithCancel(context.Background())
	s.runMu.Lock()
	if old, ok := s.runCancels[taskID]; ok {
		old()
	}
	s.runCancels[taskID] = cancel
	s.runMu.Unlock()
	cleanup := func() {
		cancel()
		s.runMu.Lock()
		delete(s.runCancels, taskID)
		s.runMu.Unlock()
	}
	return rctx, cleanup
}

func (s *Scheduler) cancelRunner(taskID string) {
	s.runMu.Lock()
	if cancel, ok := s.runCancels[taskID]; ok {
		cancel()
		delete(s.runCancels, taskID)
	}
	s.runMu.Unlock()
}

func (s *Scheduler) launchSenderAndPoller(task *model.Task) {
	rctx, cleanup := s.registerRunner(task.ID)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cleanup()
		s.runSendAndPoll(rctx, task)
	}()
}

func (s *Scheduler) launchPoller(task *model.Task) {
	rctx, cleanup := s.registerRunner(task.ID)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cleanup()
		s.pollUntilTerminal(rctx, task)
	}()
}

func (s *Scheduler) runSendAndPoll(ctx context.Context, task *model.Task) {
	acc, err := s.store.GetAccount(ctx, task.AssignedAccountID)
	if err != nil {
		s.handleTaskError(ctx, task, fmt.Errorf("load assigned account: %w", err), false)
		return
	}
	client, err := s.pool.ClientForAccount(ctx, acc.ID)
	if err != nil {
		s.handleTaskError(ctx, task, fmt.Errorf("create hark client: %w", err), false)
		return
	}

	// Upload any attached input files directly to Hark conversation
	var harkAttachments []map[string]any
	var fileLinksText []string
	if len(task.InputFileIDs) > 0 {
		for _, fid := range task.InputFileIDs {
			rec, data, rerr := s.files.ReadBytes(ctx, fid)
			if rerr != nil {
				continue
			}
			if att, uerr := client.UploadAttachment(ctx, task.HarkConversationID, rec.OriginalName, rec.MediaType, data); uerr == nil {
				harkAttachments = append(harkAttachments, att)
			} else {
				s.logger.Warn("upload attachment to hark failed, falling back to signed URL", "task_id", task.ID, "file_id", fid, "err", uerr)
				urlStr := s.files.SignedDownloadURL(ctx, rec.ID, "")
				fileLinksText = append(fileLinksText, fmt.Sprintf("- %s: %s", rec.OriginalName, urlStr))
			}
		}
	}

	prompt := buildTaskPrompt(task, fileLinksText)
	idemKey := fmt.Sprintf("harkpool-%s-r%d", task.ID, task.RetryCount)
	userMsgID, err := client.SendMessage(ctx, task.HarkConversationID, prompt, acc.HarkUserID, idemKey, harkAttachments)
	if err != nil {
		if hark.IsAuthError(err) {
			s.pool.HandleAccountExpired(ctx, acc.ID, acc.Alias, "Session expired during task dispatch")
			s.handleTaskError(ctx, task, err, true)
			return
		}
		s.handleTaskError(ctx, task, fmt.Errorf("send task prompt: %w", err), false)
		return
	}

	if err := s.store.MarkTaskRunning(ctx, task.ID, userMsgID); err != nil {
		s.logger.Error("mark task running failed", "task_id", task.ID, "err", err)
		return
	}
	_ = s.store.AddTaskEvent(ctx, task.ID, "running", fmt.Sprintf("dispatched message_id=%s", userMsgID))
	s.broadcastTaskUpdate(task.ID)

	fresh, err := s.store.GetTask(ctx, task.ID)
	if err != nil {
		return
	}
	s.pollUntilTerminal(ctx, fresh)
}

func (s *Scheduler) pollUntilTerminal(ctx context.Context, task *model.Task) {
	cfg, _ := s.store.GetRuntimeSettings(ctx)
	minPoll := time.Duration(cfg.PollMinSeconds) * time.Second
	maxPoll := time.Duration(cfg.PollMaxSeconds) * time.Second
	if minPoll < time.Second {
		minPoll = 10 * time.Second
	}
	if maxPoll < minPoll {
		maxPoll = minPoll
	}

	startUnix := task.CreatedAt
	if task.StartedAt != nil {
		startUnix = *task.StartedAt
	}
	deadline := time.Unix(startUnix, 0).Add(time.Duration(task.TimeoutSeconds) * time.Second)
	if deadline.Before(time.Now().Add(30 * time.Second)) {
		deadline = time.Now().Add(time.Duration(task.TimeoutSeconds) * time.Second)
	}

	acc, err := s.store.GetAccount(ctx, task.AssignedAccountID)
	if err != nil {
		s.handleTaskError(ctx, task, err, false)
		return
	}
	client, err := s.pool.ClientForAccount(ctx, acc.ID)
	if err != nil {
		s.handleTaskError(ctx, task, err, false)
		return
	}

	currentInterval := minPoll
	var lastTerminalSig string
	consecutiveErrors := 0

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stopCh:
			return
		case <-time.After(currentInterval):
		}

		// Re-check DB state in case submit_result or cancel_task already completed it
		curr, err := s.store.GetTask(ctx, task.ID)
		if err != nil {
			return
		}
		if curr.Status != model.TaskStatusRunning && curr.Status != model.TaskStatusDispatched {
			return
		}
		if time.Now().After(deadline) {
			s.handleTaskError(ctx, curr, fmt.Errorf("task timed out after %ds", curr.TimeoutSeconds), false)
			return
		}

		history, err := client.GetHistory(ctx, curr.HarkConversationID)
		if err != nil {
			if hark.IsAuthError(err) {
				s.pool.HandleAccountExpired(ctx, acc.ID, acc.Alias, "Session expired while polling task")
				s.handleTaskError(ctx, curr, err, true)
				return
			}
			consecutiveErrors++
			s.logger.Warn("poll history error", "task_id", curr.ID, "err", err, "consecutive", consecutiveErrors)
			if consecutiveErrors >= 5 {
				s.handleTaskError(ctx, curr, fmt.Errorf("repeated poll failures: %w", err), false)
				return
			}
			currentInterval = nextBackoff(currentInterval, maxPoll)
			continue
		}
		consecutiveErrors = 0
		_ = s.store.UpdateProjectMessageCount(ctx, curr.AssignedProjectID, len(history))

		eval := hark.EvaluateReply(history, curr.LastUserMessageID)

		if eval.NeedsClarification {
			if err := s.store.MarkTaskAwaitingClarification(ctx, curr.ID, eval.LastAssistantID, eval.ClarificationQuestion); err == nil {
				_ = s.store.AddTaskEvent(ctx, curr.ID, "clarification_requested", truncate(eval.ClarificationQuestion, 240))
				s.broadcastTaskUpdate(curr.ID)
			}
			return
		}

		if eval.Terminal {
			// Require one settle confirmation if text/attachments just appeared, unless signature stayed stable
			if lastTerminalSig == "" || lastTerminalSig != eval.Signature {
				lastTerminalSig = eval.Signature
				currentInterval = minPoll
				continue
			}

			// Re-check DB one last time so submit_result always takes priority!
			latest, _ := s.store.GetTask(ctx, curr.ID)
			if latest != nil && latest.Status == model.TaskStatusDone {
				return
			}

			// Download any Hark attachments to local file storage
			outFileIDs := append([]string{}, curr.OutputFileIDs...)
			for _, att := range eval.Attachments {
				if att.DownloadURL == "" {
					continue
				}
				data, ct, derr := client.DownloadAttachment(ctx, att.DownloadURL, service.MaxFileBytes)
				if derr != nil {
					s.logger.Warn("failed to download hark attachment", "task_id", curr.ID, "name", att.Name, "err", derr)
					continue
				}
				name := att.Name
				if name == "" {
					name = filepath.Base(att.DownloadURL)
				}
				mediaType := att.MediaType
				if mediaType == "" || mediaType == "application/octet-stream" {
					mediaType = ct
				}
				if rec, serr := s.files.SaveBytes(ctx, "output", name, mediaType, data, curr.ID, curr.AssignedProjectID, curr.AssignedAccountID); serr == nil {
					outFileIDs = append(outFileIDs, rec.ID)
				}
			}

			summary := makeSummary(eval.Text, len(outFileIDs))
			if err := s.store.CompleteTask(ctx, curr.ID, "chat_fallback", summary, eval.Text, eval.LastAssistantID, outFileIDs); err != nil {
				s.logger.Error("complete task failed", "task_id", curr.ID, "err", err)
				return
			}
			_ = s.store.AddTaskEvent(ctx, curr.ID, "done", fmt.Sprintf("completed via chat_fallback (files=%d)", len(outFileIDs)))
			s.broadcastTaskUpdate(curr.ID)
			s.Nudge()
			return
		}

		lastTerminalSig = ""
		currentInterval = nextBackoff(currentInterval, maxPoll)
	}
}

func (s *Scheduler) handleTaskError(ctx context.Context, task *model.Task, err error, authFailover bool) {
	cfg, _ := s.store.GetRuntimeSettings(ctx)
	if authFailover {
		// Reroute to another healthy account if retries remain
		if task.RetryCount < cfg.MaxTaskRetries+1 {
			_ = s.store.RequeueTask(ctx, task.ID, true, true, true, "account session expired; rerouting: "+err.Error())
			_ = s.store.AddTaskEvent(ctx, task.ID, "retrying", "account cookie expired; rerouting to another healthy account")
			s.broadcastTaskUpdate(task.ID)
			s.Nudge()
			return
		}
	}
	if task.RetryCount < cfg.MaxTaskRetries {
		_ = s.store.RequeueTask(ctx, task.ID, true, true, false, err.Error())
		_ = s.store.AddTaskEvent(ctx, task.ID, "retrying", fmt.Sprintf("attempt %d failed: %s", task.RetryCount+1, err.Error()))
		s.broadcastTaskUpdate(task.ID)
		s.Nudge()
		return
	}
	_ = s.store.FailTask(ctx, task.ID, err.Error())
	_ = s.store.AddTaskEvent(ctx, task.ID, "failed", err.Error())
	s.broadcastTaskUpdate(task.ID)
	s.Nudge()
}

func buildTaskPrompt(task *model.Task, fileLinks []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[Task ID: %s]\n", task.ID)
	fmt.Fprintf(&b, "# %s\n\n", task.Title)
	b.WriteString(task.Brief)
	if len(fileLinks) > 0 {
		b.WriteString("\n\nAttached files:\n")
		b.WriteString(strings.Join(fileLinks, "\n"))
	}
	b.WriteString("\n\n---\nInstructions: Complete this task thoroughly. If you have the pool's submit_result MCP tool connected, you may call submit_result(task_id=\"")
	b.WriteString(task.ID)
	b.WriteString("\", summary=...) when finished; otherwise reply clearly with your complete result and any output attachments in this chat.")
	return b.String()
}

func makeSummary(text string, fileCount int) string {
	t := strings.TrimSpace(text)
	if t == "" && fileCount > 0 {
		return fmt.Sprintf("Completed with %d output file(s).", fileCount)
	}
	firstLine := t
	if idx := strings.IndexByte(firstLine, '\n'); idx > 0 {
		firstLine = firstLine[:idx]
	}
	return truncate(firstLine, 240)
}

func truncate(s string, maxLen int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxLen {
		return string(r)
	}
	return string(r[:maxLen]) + "..."
}

func nextBackoff(curr, max time.Duration) time.Duration {
	next := curr + 2*time.Second
	if next > max {
		return max
	}
	return next
}

func containsTag(tags []string, want string) bool {
	for _, t := range tags {
		if strings.EqualFold(strings.TrimSpace(t), want) {
			return true
		}
	}
	return false
}
