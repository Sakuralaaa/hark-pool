package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"hark-pool/internal/crypto"
	"hark-pool/internal/db"
	"hark-pool/internal/hark"
	"hark-pool/internal/model"
)

type SyncResult struct {
	AccountID    string          `json:"account_id"`
	AccountAlias string          `json:"account_alias"`
	SyncedCount  int             `json:"synced_count"`
	NewCount     int             `json:"new_count"`
	ArchivedCount int            `json:"archived_count"`
	Projects     []model.Project `json:"projects"`
}

// ProjectService handles project sync, main-chat project creation via diff, history, manual send, archive, and rotation.
type ProjectService struct {
	store            *db.Store
	pool             *PoolService
	logger           *slog.Logger
	createPollPeriod time.Duration
	createMaxWait    time.Duration

	createMu     sync.Mutex
	accountLocks map[string]*sync.Mutex
}

func NewProjectService(store *db.Store, pool *PoolService, logger *slog.Logger) *ProjectService {
	if logger == nil {
		logger = slog.Default()
	}
	return &ProjectService{
		store:            store,
		pool:             pool,
		logger:           logger,
		createPollPeriod: 4 * time.Second,
		createMaxWait:    90 * time.Second,
		accountLocks:     make(map[string]*sync.Mutex),
	}
}

func (ps *ProjectService) lockAccountCreate(accountID string) func() {
	ps.createMu.Lock()
	mu, ok := ps.accountLocks[accountID]
	if !ok {
		mu = &sync.Mutex{}
		ps.accountLocks[accountID] = mu
	}
	ps.createMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

func (ps *ProjectService) SetCreatePollTiming(period, maxWait time.Duration) {
	if period > 0 {
		ps.createPollPeriod = period
	}
	if maxWait > 0 {
		ps.createMaxWait = maxWait
	}
}

func (ps *ProjectService) SyncAllAccounts(ctx context.Context) {
	accounts, err := ps.store.ListAccounts(ctx)
	if err != nil {
		ps.logger.Error("sync all accounts failed", "err", err)
		return
	}
	for _, acc := range accounts {
		if !acc.Enabled || acc.Status != model.AccountStatusHealthy {
			continue
		}
		if _, err := ps.SyncAccountProjects(ctx, acc.ID); err != nil {
			ps.logger.Warn("project sync failed", "account", acc.Alias, "err", err)
		}
	}
}

func (ps *ProjectService) SyncAccountProjects(ctx context.Context, accountIDOrAlias string) (*SyncResult, error) {
	acc, err := ps.store.GetAccount(ctx, accountIDOrAlias)
	if err != nil {
		return nil, err
	}
	client, err := ps.pool.ClientForAccount(ctx, acc.ID)
	if err != nil {
		return nil, err
	}

	existingList, _ := ps.store.ListProjects(ctx, acc.ID, true, true)
	existingMap := map[string]bool{}
	for _, p := range existingList {
		existingMap[p.HarkConversationID] = true
	}

	// Fetch main conversation first
	var mainConvID string
	if mainConv, merr := client.GetMainConversation(ctx); merr == nil && mainConv != nil {
		mainConvID = mainConv.ID
		idHex, _ := crypto.RandomHex(6)
		_, _ = ps.store.UpsertProject(ctx, model.Project{
			ID:                 "prj_" + idHex,
			AccountID:          acc.ID,
			HarkConversationID: mainConv.ID,
			Title:              mainConv.Title,
			Kind:               "main",
			Archived:           false,
		})
		_ = ps.store.SetAccountMainConversation(ctx, acc.ID, mainConv.ID)
	} else if hark.IsAuthError(merr) {
		ps.pool.HandleAccountExpired(ctx, acc.ID, acc.Alias, "Session expired during project sync")
		return nil, merr
	}

	convs, err := client.ListConversations(ctx)
	if err != nil {
		if hark.IsAuthError(err) {
			ps.pool.HandleAccountExpired(ctx, acc.ID, acc.Alias, "Session expired during conversation list")
		}
		return nil, err
	}

	presentProjectIDs := map[string]bool{}
	newCount := 0
	syncedCount := 0

	for _, c := range convs {
		kind := c.Kind
		if c.ID == mainConvID {
			kind = "main"
		}
		if kind == "main" {
			if mainConvID == "" {
				mainConvID = c.ID
				_ = ps.store.SetAccountMainConversation(ctx, acc.ID, c.ID)
			}
			idHex, _ := crypto.RandomHex(6)
			_, _ = ps.store.UpsertProject(ctx, model.Project{
				ID:                 "prj_" + idHex,
				AccountID:          acc.ID,
				HarkConversationID: c.ID,
				Title:              c.Title,
				Kind:               "main",
				Archived:           false,
			})
			continue
		}

		presentProjectIDs[c.ID] = true
		if !existingMap[c.ID] {
			newCount++
		}
		idHex, _ := crypto.RandomHex(6)
		if _, err := ps.store.UpsertProject(ctx, model.Project{
			ID:                 "prj_" + idHex,
			AccountID:          acc.ID,
			HarkConversationID: c.ID,
			Title:              c.Title,
			Kind:               "project",
			Archived:           c.Archived,
		}); err != nil {
			return nil, err
		}
		syncedCount++
	}

	archivedCount, err := ps.store.ArchiveMissingProjects(ctx, acc.ID, presentProjectIDs)
	if err != nil {
		return nil, err
	}
	_ = ps.store.TouchAccountSync(ctx, acc.ID)

	projects, err := ps.store.ListProjects(ctx, acc.ID, true, true)
	if err != nil {
		return nil, err
	}
	return &SyncResult{
		AccountID:     acc.ID,
		AccountAlias:  acc.Alias,
		SyncedCount:   syncedCount,
		NewCount:      newCount,
		ArchivedCount: archivedCount,
		Projects:      projects,
	}, nil
}

// CreateProject creates a new Hark Project by snapshotting existing projects,
// instructing Hark in the account's main chat to create one with a random suffix,
// and polling the conversation list until diff locks onto the new project ID.
func (ps *ProjectService) CreateProject(ctx context.Context, accountIDOrAlias, name string, roleTags []string) (*model.Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("project name is required")
	}
	acc, err := ps.store.GetAccount(ctx, accountIDOrAlias)
	if err != nil {
		return nil, err
	}
	if !acc.Enabled || acc.Status != model.AccountStatusHealthy {
		return nil, fmt.Errorf("account %s is not healthy (status=%s)", acc.Alias, acc.Status)
	}
	unlock := ps.lockAccountCreate(acc.ID)
	defer unlock()
	client, err := ps.pool.ClientForAccount(ctx, acc.ID)
	if err != nil {
		return nil, err
	}

	// Ensure we know the main conversation ID
	mainConvID := acc.MainConversationID
	if mainConvID == "" {
		mainConv, err := client.GetMainConversation(ctx)
		if err != nil {
			if hark.IsAuthError(err) {
				ps.pool.HandleAccountExpired(ctx, acc.ID, acc.Alias, "Session expired while resolving main chat")
			}
			return nil, fmt.Errorf("get main conversation: %w", err)
		}
		mainConvID = mainConv.ID
		_ = ps.store.SetAccountMainConversation(ctx, acc.ID, mainConvID)
	}

	// 1. Snapshot current remote projects
	beforeConvs, err := client.ListConversations(ctx)
	if err != nil {
		if hark.IsAuthError(err) {
			ps.pool.HandleAccountExpired(ctx, acc.ID, acc.Alias, "Session expired while listing conversations")
		}
		return nil, fmt.Errorf("snapshot conversations: %w", err)
	}
	beforeIDs := map[string]bool{}
	for _, c := range beforeConvs {
		beforeIDs[c.ID] = true
	}

	// 2. Append short random suffix to identify unambiguously
	suffix, _ := crypto.RandomHex(2)
	targetTitle := fmt.Sprintf("%s-%s", name, suffix)
	prompt := fmt.Sprintf(
		"Please create a new Hark Project named \"%s\" right now. Only create the project with this exact title and reply briefly once created.",
		targetTitle,
	)

	// 3. Send creation message to main chat
	if _, err := client.SendMessage(ctx, mainConvID, prompt, acc.HarkUserID, "", nil); err != nil {
		if hark.IsAuthError(err) {
			ps.pool.HandleAccountExpired(ctx, acc.ID, acc.Alias, "Session expired while sending create_project message")
		}
		return nil, fmt.Errorf("send create project prompt: %w", err)
	}

	// 4. Poll ListConversations to lock onto the new project ID via diff
	deadline := time.Now().Add(ps.createMaxWait)
	var matched *hark.Conversation

	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(ps.createPollPeriod):
		}

		afterConvs, err := client.ListConversations(ctx)
		if err != nil {
			if hark.IsAuthError(err) {
				ps.pool.HandleAccountExpired(ctx, acc.ID, acc.Alias, "Session expired while polling new project")
				return nil, err
			}
			continue
		}

		var candidates []hark.Conversation
		for _, c := range afterConvs {
			if c.Kind == "project" && !beforeIDs[c.ID] {
				candidates = append(candidates, c)
				if strings.Contains(strings.ToLower(c.Title), strings.ToLower(suffix)) ||
					strings.EqualFold(strings.TrimSpace(c.Title), targetTitle) {
					found := c
					matched = &found
					break
				}
			}
		}
		if matched != nil {
			break
		}
		if len(candidates) > 0 {
			found := candidates[0]
			matched = &found
			break
		}
	}

	if matched == nil {
		return nil, fmt.Errorf("timed out waiting for Hark to create project %q on account %s", targetTitle, acc.Alias)
	}

	idHex, _ := crypto.RandomHex(6)
	created, err := ps.store.UpsertProject(ctx, model.Project{
		ID:                 "prj_" + idHex,
		AccountID:          acc.ID,
		HarkConversationID: matched.ID,
		Title:              matched.Title,
		Kind:               "project",
		RoleTags:           roleTags,
		Archived:           matched.Archived,
	})
	if err != nil {
		return nil, err
	}
	if len(roleTags) > 0 {
		_ = ps.store.UpdateProjectRoleTags(ctx, created.ID, roleTags)
		created, _ = ps.store.GetProject(ctx, created.ID)
	}
	return created, nil
}

func (ps *ProjectService) GetHistory(ctx context.Context, projectID string) ([]hark.Message, error) {
	prj, err := ps.store.GetProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	client, err := ps.pool.ClientForAccount(ctx, prj.AccountID)
	if err != nil {
		return nil, err
	}
	msgs, err := client.GetHistory(ctx, prj.HarkConversationID)
	if err != nil {
		if hark.IsAuthError(err) {
			if acc, aerr := ps.store.GetAccount(ctx, prj.AccountID); aerr == nil {
				ps.pool.HandleAccountExpired(ctx, acc.ID, acc.Alias, "Session expired while reading history")
			}
		}
		return nil, err
	}
	_ = ps.store.UpdateProjectMessageCount(ctx, prj.ID, len(msgs))
	return msgs, nil
}

func (ps *ProjectService) SendManualMessage(ctx context.Context, projectID, text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New("message text is required")
	}
	prj, err := ps.store.GetProject(ctx, projectID)
	if err != nil {
		return "", err
	}
	acc, err := ps.store.GetAccount(ctx, prj.AccountID)
	if err != nil {
		return "", err
	}
	client, err := ps.pool.ClientForAccount(ctx, prj.AccountID)
	if err != nil {
		return "", err
	}
	msgID, err := client.SendMessage(ctx, prj.HarkConversationID, text, acc.HarkUserID, "", nil)
	if err != nil {
		if hark.IsAuthError(err) {
			ps.pool.HandleAccountExpired(ctx, acc.ID, acc.Alias, "Session expired while sending message")
		}
		return "", err
	}
	return msgID, nil
}

func (ps *ProjectService) ArchiveProject(ctx context.Context, projectID string, archive bool) error {
	prj, err := ps.store.GetProject(ctx, projectID)
	if err != nil {
		return err
	}
	if prj.Kind == "main" {
		return errors.New("cannot archive main conversation")
	}
	client, err := ps.pool.ClientForAccount(ctx, prj.AccountID)
	if err != nil {
		return err
	}
	if archive {
		err = client.ArchiveConversation(ctx, prj.HarkConversationID)
	} else {
		err = client.UnarchiveConversation(ctx, prj.HarkConversationID)
	}
	if err != nil {
		return err
	}
	return ps.store.SetProjectArchived(ctx, prj.ID, archive)
}

// RotateProject (P3 optimization) creates a fresh replacement project on the same account,
// carries over a concise context summary of the old project, copies its role_tags, and archives the old one.
func (ps *ProjectService) RotateProject(ctx context.Context, projectID, newName string, archiveOld bool) (*model.Project, error) {
	oldPrj, err := ps.store.GetProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if oldPrj.Kind == "main" {
		return nil, errors.New("cannot rotate main conversation")
	}
	if oldPrj.Busy() {
		return nil, errors.New("project currently has an active task")
	}

	msgs, _ := ps.GetHistory(ctx, oldPrj.ID)
	var summaryLines []string
	start := len(msgs) - 10
	if start < 0 {
		start = 0
	}
	for _, m := range msgs[start:] {
		txt := strings.TrimSpace(m.Content)
		if txt == "" {
			continue
		}
		if len(txt) > 300 {
			txt = txt[:300] + "..."
		}
		summaryLines = append(summaryLines, fmt.Sprintf("- [%s]: %s", m.Role, txt))
	}

	if strings.TrimSpace(newName) == "" {
		newName = oldPrj.Title
	}
	newPrj, err := ps.CreateProject(ctx, oldPrj.AccountID, newName, oldPrj.RoleTags)
	if err != nil {
		return nil, err
	}

	if len(summaryLines) > 0 {
		handoff := fmt.Sprintf(
			"Context handoff from previous project %q (%s). Recent highlights:\n%s\n\nPlease retain this context for upcoming tasks.",
			oldPrj.Title, oldPrj.HarkConversationID, strings.Join(summaryLines, "\n"),
		)
		_, _ = ps.SendManualMessage(ctx, newPrj.ID, handoff)
	}

	if archiveOld {
		_ = ps.ArchiveProject(ctx, oldPrj.ID, true)
	}
	return newPrj, nil
}
