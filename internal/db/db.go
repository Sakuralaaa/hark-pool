package db

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"hark-pool/internal/model"
)

//go:embed schema.sql
var schemaSQL string

var ErrNotFound = errors.New("not found")

type Store struct {
	db *sql.DB
}

func Open(dbPath string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)", dbPath)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// SQLite works best with a single writer connection in WAL mode to avoid SQLITE_BUSY.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	sqlDB.SetConnMaxLifetime(0)

	if _, err := sqlDB.Exec(schemaSQL); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	// Idempotent column migrations for existing databases
	_, _ = sqlDB.Exec(`ALTER TABLE accounts ADD COLUMN description TEXT NOT NULL DEFAULT ''`)
	_, _ = sqlDB.Exec(`ALTER TABLE api_keys ADD COLUMN permissions TEXT NOT NULL DEFAULT '[]'`)
	return &Store{db: sqlDB}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

// =========================================================================
// Settings
// =========================================================================

func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error) {
	var val string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	now := model.NowUnix()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO settings(key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, now,
	)
	return err
}

func (s *Store) GetRuntimeSettings(ctx context.Context) (model.RuntimeSettings, error) {
	cfg := model.DefaultSettings()
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return cfg, err
	}
	defer rows.Close()

	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return cfg, err
		}
		switch k {
		case "initialized":
			cfg.Initialized = v == "true"
		case "public_base_url":
			cfg.PublicBaseURL = strings.TrimRight(strings.TrimSpace(v), "/")
		case "account_concurrency":
			if n, err := strconv.Atoi(v); err == nil && n >= 1 {
				cfg.AccountConcurrency = n
			}
		case "task_timeout_seconds":
			if n, err := strconv.Atoi(v); err == nil && n >= 30 {
				cfg.TaskTimeoutSeconds = n
			}
		case "quota_min_daily_pct":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 100 {
				cfg.QuotaMinDailyPct = n
			}
		case "quota_min_monthly_pct":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 100 {
				cfg.QuotaMinMonthlyPct = n
			}
		case "keepalive_interval_minutes":
			if n, err := strconv.Atoi(v); err == nil && n >= 5 {
				cfg.KeepaliveIntervalMinutes = n
			}
		case "sync_interval_minutes":
			if n, err := strconv.Atoi(v); err == nil && n >= 1 {
				cfg.SyncIntervalMinutes = n
			}
		case "poll_min_seconds":
			if n, err := strconv.Atoi(v); err == nil && n >= 1 {
				cfg.PollMinSeconds = n
			}
		case "poll_max_seconds":
			if n, err := strconv.Atoi(v); err == nil && n >= 1 {
				cfg.PollMaxSeconds = n
			}
		case "max_task_retries":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				cfg.MaxTaskRetries = n
			}
		case "project_rotate_msg_threshold":
			if n, err := strconv.Atoi(v); err == nil && n >= 10 {
				cfg.ProjectRotateMsgThreshold = n
			}
		case "file_url_ttl_minutes":
			if n, err := strconv.Atoi(v); err == nil && n >= 5 {
				cfg.FileURLTTLMinutes = n
			}
		case "hark_base_url":
			if strings.TrimSpace(v) != "" {
				cfg.HarkBaseURL = strings.TrimRight(strings.TrimSpace(v), "/")
			}
		case "timezone":
			if strings.TrimSpace(v) != "" {
				cfg.Timezone = strings.TrimSpace(v)
			}
		}
	}
	if cfg.PollMaxSeconds < cfg.PollMinSeconds {
		cfg.PollMaxSeconds = cfg.PollMinSeconds
	}
	return cfg, rows.Err()
}

func (s *Store) SaveRuntimeSettings(ctx context.Context, cfg model.RuntimeSettings) error {
	pairs := map[string]string{
		"public_base_url":              strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/"),
		"account_concurrency":          strconv.Itoa(maxInt(1, cfg.AccountConcurrency)),
		"task_timeout_seconds":         strconv.Itoa(maxInt(30, cfg.TaskTimeoutSeconds)),
		"quota_min_daily_pct":          strconv.Itoa(clampInt(cfg.QuotaMinDailyPct, 0, 100)),
		"quota_min_monthly_pct":        strconv.Itoa(clampInt(cfg.QuotaMinMonthlyPct, 0, 100)),
		"keepalive_interval_minutes":   strconv.Itoa(maxInt(5, cfg.KeepaliveIntervalMinutes)),
		"sync_interval_minutes":        strconv.Itoa(maxInt(1, cfg.SyncIntervalMinutes)),
		"poll_min_seconds":             strconv.Itoa(maxInt(1, cfg.PollMinSeconds)),
		"poll_max_seconds":             strconv.Itoa(maxInt(maxInt(1, cfg.PollMinSeconds), cfg.PollMaxSeconds)),
		"max_task_retries":             strconv.Itoa(maxInt(0, cfg.MaxTaskRetries)),
		"project_rotate_msg_threshold": strconv.Itoa(maxInt(10, cfg.ProjectRotateMsgThreshold)),
		"file_url_ttl_minutes":         strconv.Itoa(maxInt(5, cfg.FileURLTTLMinutes)),
		"hark_base_url":                nonEmpty(strings.TrimRight(strings.TrimSpace(cfg.HarkBaseURL), "/"), "https://app.hark.com"),
		"timezone":                     nonEmpty(strings.TrimSpace(cfg.Timezone), "Asia/Shanghai"),
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := model.NowUnix()
	for k, v := range pairs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO settings(key, value, updated_at) VALUES (?, ?, ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
			k, v, now,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// =========================================================================
// Admin Sessions
// =========================================================================

func (s *Store) CreateAdminSession(ctx context.Context, tokenHash string, expiresAt int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO admin_sessions(token_hash, expires_at, created_at) VALUES (?, ?, ?)`,
		tokenHash, expiresAt, model.NowUnix(),
	)
	return err
}

func (s *Store) ValidateAdminSession(ctx context.Context, tokenHash string) (bool, error) {
	var exp int64
	err := s.db.QueryRowContext(ctx, `SELECT expires_at FROM admin_sessions WHERE token_hash = ?`, tokenHash).Scan(&exp)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if time.Now().Unix() > exp {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM admin_sessions WHERE token_hash = ?`, tokenHash)
		return false, nil
	}
	return true, nil
}

func (s *Store) DeleteAdminSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM admin_sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) DeleteAllAdminSessions(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM admin_sessions`)
	return err
}

// =========================================================================
// API Keys
// =========================================================================

func (s *Store) CreateAPIKey(ctx context.Context, k model.APIKey) error {
	var bound any
	if k.BoundAccountID != "" {
		bound = k.BoundAccountID
	}
	permsJSON, _ := json.Marshal(k.EffectivePermissions())
	if k.Scope == "" {
		k.Scope = "custom"
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO api_keys(id, name, prefix, key_hash, scope, permissions, bound_account_id, revoked, last_used_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		k.ID, k.Name, k.Prefix, k.KeyHash, k.Scope, string(permsJSON), bound, boolToInt(k.Revoked), k.LastUsedAt, k.CreatedAt,
	)
	return err
}

func (s *Store) GetAPIKeyByHash(ctx context.Context, keyHash string) (*model.APIKey, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, name, prefix, key_hash, scope, permissions, COALESCE(bound_account_id, ''), revoked, last_used_at, created_at
		 FROM api_keys WHERE key_hash = ?`, keyHash)
	var k model.APIKey
	var permsJSON string
	var revoked int
	var lastUsed sql.NullInt64
	if err := row.Scan(&k.ID, &k.Name, &k.Prefix, &k.KeyHash, &k.Scope, &permsJSON, &k.BoundAccountID, &revoked, &lastUsed, &k.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	_ = json.Unmarshal([]byte(permsJSON), &k.Permissions)
	if len(k.Permissions) == 0 {
		k.Permissions = model.LegacyScopeToPermissions(k.Scope)
	}
	k.Revoked = revoked != 0
	if lastUsed.Valid {
		v := lastUsed.Int64
		k.LastUsedAt = &v
	}
	return &k, nil
}

func (s *Store) TouchAPIKeyUsed(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE api_keys SET last_used_at = ? WHERE id = ?`, model.NowUnix(), id)
	return err
}

func (s *Store) ListAPIKeys(ctx context.Context) ([]model.APIKey, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, prefix, key_hash, scope, permissions, COALESCE(bound_account_id, ''), revoked, last_used_at, created_at
		 FROM api_keys ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.APIKey{}
	for rows.Next() {
		var k model.APIKey
		var permsJSON string
		var revoked int
		var lastUsed sql.NullInt64
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &k.KeyHash, &k.Scope, &permsJSON, &k.BoundAccountID, &revoked, &lastUsed, &k.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(permsJSON), &k.Permissions)
		if len(k.Permissions) == 0 {
			k.Permissions = model.LegacyScopeToPermissions(k.Scope)
		}
		k.Revoked = revoked != 0
		if lastUsed.Valid {
			v := lastUsed.Int64
			k.LastUsedAt = &v
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) RevokeAPIKey(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE api_keys SET revoked = 1 WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// =========================================================================
// Accounts
// =========================================================================

func (s *Store) CreateAccount(ctx context.Context, a model.Account, ciphertext, nonce []byte) error {
	specJSON, _ := json.Marshal(normalizeTags(a.Specialty))
	now := model.NowUnix()
	if a.CreatedAt == 0 {
		a.CreatedAt = now
	}
	if a.UpdatedAt == 0 {
		a.UpdatedAt = now
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO accounts(
			id, alias, role, specialty, description, email, hark_user_id, main_conversation_id,
			cookie_ciphertext, cookie_nonce, status, status_message, enabled,
			plan_name, daily_used, daily_limit, daily_remaining_pct, daily_resets_at,
			monthly_used, monthly_limit, monthly_remaining_pct, monthly_resets_at,
			last_keepalive_at, last_sync_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Alias, a.Role, string(specJSON), a.Description, a.Email, a.HarkUserID, a.MainConversationID,
		ciphertext, nonce, a.Status, a.StatusMessage, boolToInt(a.Enabled),
		a.PlanName, a.DailyUsed, a.DailyLimit, a.DailyRemainingPct, a.DailyResetsAt,
		a.MonthlyUsed, a.MonthlyLimit, a.MonthlyRemainingPct, a.MonthlyResetsAt,
		a.LastKeepaliveAt, a.LastSyncAt, a.CreatedAt, a.UpdatedAt,
	)
	return err
}

func (s *Store) UpdateAccountCookies(ctx context.Context, id string, ciphertext, nonce []byte) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE accounts SET cookie_ciphertext = ?, cookie_nonce = ?, updated_at = ? WHERE id = ?`,
		ciphertext, nonce, model.NowUnix(), id,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdateAccountMeta(ctx context.Context, id, alias, role string, specialty []string, description string, enabled bool) error {
	specJSON, _ := json.Marshal(normalizeTags(specialty))
	res, err := s.db.ExecContext(ctx,
		`UPDATE accounts SET alias = ?, role = ?, specialty = ?, description = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		alias, role, string(specJSON), strings.TrimSpace(description), boolToInt(enabled), model.NowUnix(), id,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdateAccountHealth(ctx context.Context, a model.Account) error {
	now := model.NowUnix()
	_, err := s.db.ExecContext(ctx,
		`UPDATE accounts SET
			email = ?, hark_user_id = ?, main_conversation_id = CASE WHEN ? != '' THEN ? ELSE main_conversation_id END,
			status = ?, status_message = ?,
			plan_name = ?,
			daily_used = ?, daily_limit = ?, daily_remaining_pct = ?, daily_resets_at = ?,
			monthly_used = ?, monthly_limit = ?, monthly_remaining_pct = ?, monthly_resets_at = ?,
			last_keepalive_at = ?, updated_at = ?
		 WHERE id = ?`,
		a.Email, a.HarkUserID, a.MainConversationID, a.MainConversationID,
		a.Status, a.StatusMessage,
		a.PlanName,
		a.DailyUsed, a.DailyLimit, a.DailyRemainingPct, a.DailyResetsAt,
		a.MonthlyUsed, a.MonthlyLimit, a.MonthlyRemainingPct, a.MonthlyResetsAt,
		a.LastKeepaliveAt, now, a.ID,
	)
	return err
}

func (s *Store) MarkAccountStatus(ctx context.Context, id, status, message string) error {
	now := model.NowUnix()
	_, err := s.db.ExecContext(ctx,
		`UPDATE accounts SET status = ?, status_message = ?, last_keepalive_at = ?, updated_at = ? WHERE id = ?`,
		status, message, now, now, id,
	)
	return err
}

func (s *Store) SetAccountMainConversation(ctx context.Context, id, mainConvID string) error {
	now := model.NowUnix()
	_, err := s.db.ExecContext(ctx,
		`UPDATE accounts SET main_conversation_id = ?, last_sync_at = ?, updated_at = ? WHERE id = ?`,
		mainConvID, now, now, id,
	)
	return err
}

func (s *Store) TouchAccountSync(ctx context.Context, id string) error {
	now := model.NowUnix()
	_, err := s.db.ExecContext(ctx, `UPDATE accounts SET last_sync_at = ?, updated_at = ? WHERE id = ?`, now, now, id)
	return err
}

func (s *Store) DeleteAccount(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM accounts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetAccountSecrets(ctx context.Context, id string) (*model.AccountSecrets, error) {
	var sec model.AccountSecrets
	sec.AccountID = id
	err := s.db.QueryRowContext(ctx,
		`SELECT cookie_ciphertext, cookie_nonce FROM accounts WHERE id = ?`, id,
	).Scan(&sec.CookieCiphertext, &sec.CookieNonce)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &sec, nil
}

func scanAccount(scanner interface{ Scan(...any) error }) (*model.Account, error) {
	var a model.Account
	var specJSON string
	var enabled int
	var lastKeep, lastSync sql.NullInt64
	if err := scanner.Scan(
		&a.ID, &a.Alias, &a.Role, &specJSON, &a.Description, &a.Email, &a.HarkUserID, &a.MainConversationID,
		&a.Status, &a.StatusMessage, &enabled,
		&a.PlanName,
		&a.DailyUsed, &a.DailyLimit, &a.DailyRemainingPct, &a.DailyResetsAt,
		&a.MonthlyUsed, &a.MonthlyLimit, &a.MonthlyRemainingPct, &a.MonthlyResetsAt,
		&lastKeep, &lastSync, &a.CreatedAt, &a.UpdatedAt,
		&a.ProjectCount, &a.ActiveTasks,
	); err != nil {
		return nil, err
	}
	a.Enabled = enabled != 0
	_ = json.Unmarshal([]byte(specJSON), &a.Specialty)
	if a.Specialty == nil {
		a.Specialty = []string{}
	}
	if lastKeep.Valid {
		v := lastKeep.Int64
		a.LastKeepaliveAt = &v
	}
	if lastSync.Valid {
		v := lastSync.Int64
		a.LastSyncAt = &v
	}
	a.Busy = a.ActiveTasks > 0
	return &a, nil
}

const accountSelectSQL = `
SELECT
	a.id, a.alias, a.role, a.specialty, a.description, a.email, a.hark_user_id, a.main_conversation_id,
	a.status, a.status_message, a.enabled,
	a.plan_name,
	a.daily_used, a.daily_limit, a.daily_remaining_pct, a.daily_resets_at,
	a.monthly_used, a.monthly_limit, a.monthly_remaining_pct, a.monthly_resets_at,
	a.last_keepalive_at, a.last_sync_at, a.created_at, a.updated_at,
	(SELECT COUNT(*) FROM projects p WHERE p.account_id = a.id AND p.kind = 'project' AND p.archived = 0) AS project_count,
	(SELECT COUNT(*) FROM tasks t WHERE t.assigned_account_id = a.id AND t.status IN ('dispatched', 'running', 'awaiting_clarification')) AS active_tasks
FROM accounts a`

func (s *Store) ListAccounts(ctx context.Context) ([]model.Account, error) {
	rows, err := s.db.QueryContext(ctx, accountSelectSQL+` ORDER BY a.created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Account{}
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (s *Store) GetAccount(ctx context.Context, idOrAlias string) (*model.Account, error) {
	row := s.db.QueryRowContext(ctx, accountSelectSQL+` WHERE a.id = ? OR LOWER(a.alias) = LOWER(?) LIMIT 1`, idOrAlias, idOrAlias)
	a, err := scanAccount(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}

// =========================================================================
// Projects
// =========================================================================

func scanProject(scanner interface{ Scan(...any) error }) (*model.Project, error) {
	var p model.Project
	var tagsJSON string
	var archived int
	var lastTask, lastSync sql.NullInt64
	if err := scanner.Scan(
		&p.ID, &p.AccountID, &p.AccountAlias, &p.HarkConversationID, &p.Title, &p.Kind,
		&tagsJSON, &archived, &p.BusyTaskID, &p.MessageCount, &p.TaskCount,
		&lastTask, &lastSync, &p.CreatedAt, &p.UpdatedAt,
	); err != nil {
		return nil, err
	}
	p.Archived = archived != 0
	_ = json.Unmarshal([]byte(tagsJSON), &p.RoleTags)
	if p.RoleTags == nil {
		p.RoleTags = []string{}
	}
	if lastTask.Valid {
		v := lastTask.Int64
		p.LastTaskAt = &v
	}
	if lastSync.Valid {
		v := lastSync.Int64
		p.LastSyncedAt = &v
	}
	return &p, nil
}

const projectSelectSQL = `
SELECT
	p.id, p.account_id, COALESCE(a.alias, ''), p.hark_conversation_id, p.title, p.kind,
	p.role_tags, p.archived, p.busy_task_id, p.message_count, p.task_count,
	p.last_task_at, p.last_synced_at, p.created_at, p.updated_at
FROM projects p
LEFT JOIN accounts a ON a.id = p.account_id`

func (s *Store) ListProjects(ctx context.Context, accountID string, includeArchived bool, includeMain bool) ([]model.Project, error) {
	var conds []string
	var args []any
	if accountID != "" {
		conds = append(conds, "p.account_id = ?")
		args = append(args, accountID)
	}
	if !includeArchived {
		conds = append(conds, "p.archived = 0")
	}
	if !includeMain {
		conds = append(conds, "p.kind = 'project'")
	}
	q := projectSelectSQL
	if len(conds) > 0 {
		q += " WHERE " + strings.Join(conds, " AND ")
	}
	q += " ORDER BY CASE WHEN p.kind = 'main' THEN 0 ELSE 1 END, p.archived ASC, p.updated_at DESC"
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (s *Store) GetProject(ctx context.Context, idOrConv string) (*model.Project, error) {
	row := s.db.QueryRowContext(ctx, projectSelectSQL+` WHERE p.id = ? OR p.hark_conversation_id = ? LIMIT 1`, idOrConv, idOrConv)
	p, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (s *Store) FindProjectByAccountAndIdentifier(ctx context.Context, accountID, identifier string) (*model.Project, error) {
	q := projectSelectSQL + ` WHERE (p.id = ? OR p.hark_conversation_id = ? OR LOWER(p.title) = LOWER(?))`
	args := []any{identifier, identifier, identifier}
	if accountID != "" {
		q += ` AND p.account_id = ?`
		args = append(args, accountID)
	}
	q += ` ORDER BY p.archived ASC LIMIT 1`
	p, err := scanProject(s.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (s *Store) UpsertProject(ctx context.Context, p model.Project) (*model.Project, error) {
	now := model.NowUnix()
	tagsJSON, _ := json.Marshal(normalizeTags(p.RoleTags))
	if p.CreatedAt == 0 {
		p.CreatedAt = now
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO projects(
			id, account_id, hark_conversation_id, title, kind, role_tags, archived,
			busy_task_id, message_count, task_count, last_task_at, last_synced_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, '', ?, 0, NULL, ?, ?, ?)
		 ON CONFLICT(account_id, hark_conversation_id) DO UPDATE SET
			title = excluded.title,
			kind = excluded.kind,
			archived = excluded.archived,
			role_tags = CASE WHEN excluded.role_tags != '[]' THEN excluded.role_tags ELSE projects.role_tags END,
			last_synced_at = excluded.last_synced_at,
			updated_at = excluded.updated_at`,
		p.ID, p.AccountID, p.HarkConversationID, p.Title, p.Kind, string(tagsJSON), boolToInt(p.Archived),
		p.MessageCount, now, p.CreatedAt, now,
	)
	if err != nil {
		return nil, err
	}
	return s.GetProject(ctx, p.HarkConversationID)
}

func (s *Store) ArchiveMissingProjects(ctx context.Context, accountID string, presentConvIDs map[string]bool) (int, error) {
	projects, err := s.ListProjects(ctx, accountID, false, false)
	if err != nil {
		return 0, err
	}
	archivedCount := 0
	now := model.NowUnix()
	for _, p := range projects {
		if !presentConvIDs[p.HarkConversationID] {
			if _, err := s.db.ExecContext(ctx, `UPDATE projects SET archived = 1, updated_at = ? WHERE id = ?`, now, p.ID); err != nil {
				return archivedCount, err
			}
			archivedCount++
		}
	}
	return archivedCount, nil
}

func (s *Store) UpdateProjectRoleTags(ctx context.Context, projectID string, tags []string) error {
	tagsJSON, _ := json.Marshal(normalizeTags(tags))
	res, err := s.db.ExecContext(ctx, `UPDATE projects SET role_tags = ?, updated_at = ? WHERE id = ?`, string(tagsJSON), model.NowUnix(), projectID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetProjectArchived(ctx context.Context, projectID string, archived bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE projects SET archived = ?, updated_at = ? WHERE id = ?`, boolToInt(archived), model.NowUnix(), projectID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdateProjectMessageCount(ctx context.Context, projectID string, count int) error {
	_, err := s.db.ExecContext(ctx, `UPDATE projects SET message_count = ?, updated_at = ? WHERE id = ?`, count, model.NowUnix(), projectID)
	return err
}

func (s *Store) SetProjectBusy(ctx context.Context, projectID, taskID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE projects SET busy_task_id = ?, updated_at = ? WHERE id = ?`, taskID, model.NowUnix(), projectID)
	return err
}

func (s *Store) ReleaseProjectBusy(ctx context.Context, projectID, taskID string) error {
	if projectID == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE projects SET busy_task_id = '', updated_at = ? WHERE id = ? AND (busy_task_id = ? OR ? = '')`,
		model.NowUnix(), projectID, taskID, taskID,
	)
	return err
}

func (s *Store) IncrementProjectTaskStats(ctx context.Context, projectID string) error {
	now := model.NowUnix()
	_, err := s.db.ExecContext(ctx, `UPDATE projects SET task_count = task_count + 1, last_task_at = ?, updated_at = ? WHERE id = ?`, now, now, projectID)
	return err
}

// =========================================================================
// Tasks & Events
// =========================================================================

func scanTask(scanner interface{ Scan(...any) error }) (*model.Task, error) {
	var t model.Task
	var inJSON, outJSON string
	var idem sql.NullString
	var assignedAcc, assignedPrj sql.NullString
	var dispatchedAt, startedAt, completedAt sql.NullInt64
	if err := scanner.Scan(
		&t.ID, &idem, &t.Source, &t.Title, &t.Brief,
		&t.RequestedAccount, &t.RequestedProject, &t.RequestedRole,
		&t.Priority, &t.Status,
		&assignedAcc, &t.AssignedAccountAlias, &assignedPrj, &t.AssignedProjectTitle,
		&t.HarkConversationID, &t.LastUserMessageID, &t.LastAssistantMessageID,
		&t.ResultSource, &t.ResultSummary, &t.ResultText,
		&t.ClarificationQuestion, &t.ErrorMessage,
		&t.RetryCount, &t.TimeoutSeconds,
		&inJSON, &outJSON,
		&t.CreatedAt, &dispatchedAt, &startedAt, &completedAt, &t.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if idem.Valid {
		t.IdempotencyKey = idem.String
	}
	if assignedAcc.Valid {
		t.AssignedAccountID = assignedAcc.String
	}
	if assignedPrj.Valid {
		t.AssignedProjectID = assignedPrj.String
	}
	_ = json.Unmarshal([]byte(inJSON), &t.InputFileIDs)
	_ = json.Unmarshal([]byte(outJSON), &t.OutputFileIDs)
	if dispatchedAt.Valid {
		v := dispatchedAt.Int64
		t.DispatchedAt = &v
	}
	if startedAt.Valid {
		v := startedAt.Int64
		t.StartedAt = &v
	}
	if completedAt.Valid {
		v := completedAt.Int64
		t.CompletedAt = &v
	}
	return &t, nil
}

const taskSelectSQL = `
SELECT
	t.id, t.idempotency_key, t.source, t.title, t.brief,
	t.requested_account, t.requested_project, t.requested_role,
	t.priority, t.status,
	t.assigned_account_id, COALESCE(a.alias, ''), t.assigned_project_id, COALESCE(p.title, ''),
	t.hark_conversation_id, t.last_user_message_id, t.last_assistant_message_id,
	t.result_source, t.result_summary, t.result_text,
	t.clarification_question, t.error_message,
	t.retry_count, t.timeout_seconds,
	t.input_file_ids, t.output_file_ids,
	t.created_at, t.dispatched_at, t.started_at, t.completed_at, t.updated_at
FROM tasks t
LEFT JOIN accounts a ON a.id = t.assigned_account_id
LEFT JOIN projects p ON p.id = t.assigned_project_id`

func (s *Store) CreateTask(ctx context.Context, t model.Task) (*model.Task, error) {
	now := model.NowUnix()
	if t.CreatedAt == 0 {
		t.CreatedAt = now
	}
	if t.UpdatedAt == 0 {
		t.UpdatedAt = now
	}
	inJSON, _ := json.Marshal(t.InputFileIDs)
	if len(t.InputFileIDs) == 0 {
		inJSON = []byte("[]")
	}
	outJSON, _ := json.Marshal(t.OutputFileIDs)
	if len(t.OutputFileIDs) == 0 {
		outJSON = []byte("[]")
	}
	var idem any
	if strings.TrimSpace(t.IdempotencyKey) != "" {
		idem = strings.TrimSpace(t.IdempotencyKey)
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO tasks(
			id, idempotency_key, source, title, brief,
			requested_account, requested_project, requested_role,
			priority, status, timeout_seconds, input_file_ids, output_file_ids,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, idem, t.Source, t.Title, t.Brief,
		t.RequestedAccount, t.RequestedProject, t.RequestedRole,
		t.Priority, t.Status, t.TimeoutSeconds, string(inJSON), string(outJSON),
		t.CreatedAt, t.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return s.GetTask(ctx, t.ID)
}

func (s *Store) GetTask(ctx context.Context, id string) (*model.Task, error) {
	row := s.db.QueryRowContext(ctx, taskSelectSQL+` WHERE t.id = ?`, id)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return t, err
}

func (s *Store) GetTaskByIdempotencyKey(ctx context.Context, key string) (*model.Task, error) {
	if strings.TrimSpace(key) == "" {
		return nil, ErrNotFound
	}
	row := s.db.QueryRowContext(ctx, taskSelectSQL+` WHERE t.idempotency_key = ?`, strings.TrimSpace(key))
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return t, err
}

func (s *Store) ListTasks(ctx context.Context, limit int, status, accountID, projectID string) ([]model.Task, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var conds []string
	var args []any
	if status != "" {
		conds = append(conds, "t.status = ?")
		args = append(args, status)
	}
	if accountID != "" {
		conds = append(conds, "t.assigned_account_id = ?")
		args = append(args, accountID)
	}
	if projectID != "" {
		conds = append(conds, "t.assigned_project_id = ?")
		args = append(args, projectID)
	}
	q := taskSelectSQL
	if len(conds) > 0 {
		q += " WHERE " + strings.Join(conds, " AND ")
	}
	q += " ORDER BY t.created_at DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Store) ListQueuedTasks(ctx context.Context) ([]model.Task, error) {
	rows, err := s.db.QueryContext(ctx,
		taskSelectSQL+` WHERE t.status = 'queued' ORDER BY t.priority DESC, t.created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Store) ListActiveTasks(ctx context.Context) ([]model.Task, error) {
	rows, err := s.db.QueryContext(ctx,
		taskSelectSQL+` WHERE t.status IN ('dispatched', 'running') ORDER BY t.created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Store) CountTasksByStatus(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM tasks GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var cnt int
		if err := rows.Scan(&st, &cnt); err != nil {
			return nil, err
		}
		out[st] = cnt
	}
	return out, rows.Err()
}

// AssignTaskAtomically claims a queued task and locks the target project in a single transaction.
func (s *Store) AssignTaskAtomically(ctx context.Context, taskID, accountID, projectID, harkConvID string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var busy string
	var archived int
	if err := tx.QueryRowContext(ctx, `SELECT busy_task_id, archived FROM projects WHERE id = ?`, projectID).Scan(&busy, &archived); err != nil {
		return false, err
	}
	if busy != "" || archived != 0 {
		return false, nil
	}

	now := model.NowUnix()
	res, err := tx.ExecContext(ctx,
		`UPDATE tasks SET
			status = 'dispatched',
			assigned_account_id = ?,
			assigned_project_id = ?,
			hark_conversation_id = ?,
			dispatched_at = ?,
			updated_at = ?
		 WHERE id = ? AND status = 'queued'`,
		accountID, projectID, harkConvID, now, now, taskID,
	)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return false, nil
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE projects SET busy_task_id = ?, task_count = task_count + 1, last_task_at = ?, updated_at = ? WHERE id = ?`,
		taskID, now, now, projectID,
	); err != nil {
		return false, err
	}

	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) MarkTaskRunning(ctx context.Context, taskID, userMsgID string) error {
	now := model.NowUnix()
	_, err := s.db.ExecContext(ctx,
		`UPDATE tasks SET
			status = 'running',
			last_user_message_id = ?,
			clarification_question = '',
			started_at = COALESCE(started_at, ?),
			updated_at = ?
		 WHERE id = ? AND status IN ('dispatched', 'running', 'awaiting_clarification')`,
		userMsgID, now, now, taskID,
	)
	return err
}

func (s *Store) MarkTaskAwaitingClarification(ctx context.Context, taskID, assistantMsgID, question string) error {
	now := model.NowUnix()
	_, err := s.db.ExecContext(ctx,
		`UPDATE tasks SET
			status = 'awaiting_clarification',
			last_assistant_message_id = ?,
			clarification_question = ?,
			updated_at = ?
		 WHERE id = ? AND status IN ('dispatched', 'running')`,
		assistantMsgID, question, now, taskID,
	)
	return err
}

func (s *Store) CompleteTask(ctx context.Context, taskID, resultSource, summary, resultText, assistantMsgID string, outputFileIDs []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var projID sql.NullString
	var existingStatus string
	if err := tx.QueryRowContext(ctx, `SELECT assigned_project_id, status FROM tasks WHERE id = ?`, taskID).Scan(&projID, &existingStatus); err != nil {
		return err
	}
	if existingStatus == model.TaskStatusDone || existingStatus == model.TaskStatusCancelled {
		return nil
	}
	outJSON, _ := json.Marshal(outputFileIDs)
	if len(outputFileIDs) == 0 {
		outJSON = []byte("[]")
	}
	now := model.NowUnix()
	if _, err := tx.ExecContext(ctx,
		`UPDATE tasks SET
			status = 'done',
			result_source = ?,
			result_summary = ?,
			result_text = ?,
			last_assistant_message_id = CASE WHEN ? != '' THEN ? ELSE last_assistant_message_id END,
			output_file_ids = ?,
			clarification_question = '',
			error_message = '',
			completed_at = ?,
			updated_at = ?
		 WHERE id = ?`,
		resultSource, summary, resultText, assistantMsgID, assistantMsgID, string(outJSON), now, now, taskID,
	); err != nil {
		return err
	}
	if projID.Valid && projID.String != "" {
		if _, err := tx.ExecContext(ctx,
			`UPDATE projects SET busy_task_id = '', updated_at = ? WHERE id = ? AND busy_task_id = ?`,
			now, projID.String, taskID,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) FailTask(ctx context.Context, taskID, errMsg string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var projID sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT assigned_project_id FROM tasks WHERE id = ?`, taskID).Scan(&projID); err != nil {
		return err
	}
	now := model.NowUnix()
	if _, err := tx.ExecContext(ctx,
		`UPDATE tasks SET status = 'failed', error_message = ?, completed_at = ?, updated_at = ?
		 WHERE id = ? AND status NOT IN ('done', 'cancelled')`,
		errMsg, now, now, taskID,
	); err != nil {
		return err
	}
	if projID.Valid && projID.String != "" {
		_, _ = tx.ExecContext(ctx, `UPDATE projects SET busy_task_id = '', updated_at = ? WHERE id = ? AND busy_task_id = ?`, now, projID.String, taskID)
	}
	return tx.Commit()
}

func (s *Store) RequeueTask(ctx context.Context, taskID string, incrementRetry bool, clearAssignment bool, clearRequestedAccount bool, reason string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var projID sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT assigned_project_id FROM tasks WHERE id = ?`, taskID).Scan(&projID); err != nil {
		return err
	}
	now := model.NowUnix()
	retryDelta := 0
	if incrementRetry {
		retryDelta = 1
	}
	if clearAssignment {
		if clearRequestedAccount {
			_, err = tx.ExecContext(ctx,
				`UPDATE tasks SET
					status = 'queued',
					requested_account = '',
					requested_project = '',
					assigned_account_id = NULL,
					assigned_project_id = NULL,
					hark_conversation_id = '',
					last_user_message_id = '',
					clarification_question = '',
					error_message = ?,
					retry_count = retry_count + ?,
					dispatched_at = NULL,
					started_at = NULL,
					completed_at = NULL,
					updated_at = ?
				 WHERE id = ?`,
				reason, retryDelta, now, taskID,
			)
		} else {
			_, err = tx.ExecContext(ctx,
				`UPDATE tasks SET
					status = 'queued',
					assigned_account_id = NULL,
					assigned_project_id = NULL,
					hark_conversation_id = '',
					last_user_message_id = '',
					clarification_question = '',
					error_message = ?,
					retry_count = retry_count + ?,
					dispatched_at = NULL,
					started_at = NULL,
					completed_at = NULL,
					updated_at = ?
				 WHERE id = ?`,
				reason, retryDelta, now, taskID,
			)
		}
	} else {
		_, err = tx.ExecContext(ctx,
			`UPDATE tasks SET
				status = 'queued',
				error_message = ?,
				retry_count = retry_count + ?,
				completed_at = NULL,
				updated_at = ?
			 WHERE id = ?`,
			reason, retryDelta, now, taskID,
		)
	}
	if err != nil {
		return err
	}
	if projID.Valid && projID.String != "" {
		_, _ = tx.ExecContext(ctx, `UPDATE projects SET busy_task_id = '', updated_at = ? WHERE id = ? AND busy_task_id = ?`, now, projID.String, taskID)
	}
	return tx.Commit()
}

func (s *Store) CancelTask(ctx context.Context, taskID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var projID sql.NullString
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT assigned_project_id, status FROM tasks WHERE id = ?`, taskID).Scan(&projID, &status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if status == model.TaskStatusDone || status == model.TaskStatusCancelled {
		return nil
	}
	now := model.NowUnix()
	if _, err := tx.ExecContext(ctx,
		`UPDATE tasks SET status = 'cancelled', completed_at = ?, updated_at = ? WHERE id = ?`,
		now, now, taskID,
	); err != nil {
		return err
	}
	if projID.Valid && projID.String != "" {
		_, _ = tx.ExecContext(ctx, `UPDATE projects SET busy_task_id = '', updated_at = ? WHERE id = ? AND busy_task_id = ?`, now, projID.String, taskID)
	}
	return tx.Commit()
}

// RerouteQueuedTasksFromAccount clears requested_account/project on queued tasks targeting an expired account
// so they can automatically fail over to another healthy account.
func (s *Store) RerouteQueuedTasksFromAccount(ctx context.Context, accountID, alias string) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE tasks SET requested_account = '', requested_project = '', updated_at = ?
		 WHERE status = 'queued' AND (
			LOWER(requested_account) = LOWER(?) OR requested_account = ?
			OR requested_project IN (SELECT id FROM projects WHERE account_id = ?)
			OR requested_project IN (SELECT hark_conversation_id FROM projects WHERE account_id = ?)
		 )`,
		model.NowUnix(), alias, accountID, accountID, accountID,
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) AddTaskEvent(ctx context.Context, taskID, eventType, detail string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO task_events(task_id, event_type, detail, created_at) VALUES (?, ?, ?, ?)`,
		taskID, eventType, detail, model.NowUnix(),
	)
	return err
}

func (s *Store) ListTaskEvents(ctx context.Context, taskID string) ([]model.TaskEvent, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, task_id, event_type, detail, created_at FROM task_events WHERE task_id = ? ORDER BY id ASC`,
		taskID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.TaskEvent{}
	for rows.Next() {
		var e model.TaskEvent
		if err := rows.Scan(&e.ID, &e.TaskID, &e.EventType, &e.Detail, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// =========================================================================
// Files
// =========================================================================

func (s *Store) CreateFile(ctx context.Context, f model.FileRecord) error {
	var taskID, projectID, accountID any
	if f.TaskID != "" {
		taskID = f.TaskID
	}
	if f.ProjectID != "" {
		projectID = f.ProjectID
	}
	if f.AccountID != "" {
		accountID = f.AccountID
	}
	if f.CreatedAt == 0 {
		f.CreatedAt = model.NowUnix()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO files(id, task_id, project_id, account_id, direction, original_name, stored_name, media_type, size_bytes, sha256, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, taskID, projectID, accountID, f.Direction, f.OriginalName, f.StoredName, f.MediaType, f.SizeBytes, f.SHA256, f.CreatedAt,
	)
	return err
}

func scanFile(scanner interface{ Scan(...any) error }) (*model.FileRecord, error) {
	var f model.FileRecord
	if err := scanner.Scan(
		&f.ID, &f.TaskID, &f.ProjectID, &f.AccountID, &f.Direction,
		&f.OriginalName, &f.StoredName, &f.MediaType, &f.SizeBytes, &f.SHA256, &f.CreatedAt,
	); err != nil {
		return nil, err
	}
	return &f, nil
}

const fileSelectSQL = `
SELECT id, COALESCE(task_id, ''), COALESCE(project_id, ''), COALESCE(account_id, ''),
       direction, original_name, stored_name, media_type, size_bytes, sha256, created_at
FROM files`

func (s *Store) GetFile(ctx context.Context, id string) (*model.FileRecord, error) {
	f, err := scanFile(s.db.QueryRowContext(ctx, fileSelectSQL+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return f, err
}

func (s *Store) ListFilesByTask(ctx context.Context, taskID string) ([]model.FileRecord, error) {
	rows, err := s.db.QueryContext(ctx, fileSelectSQL+` WHERE task_id = ? ORDER BY created_at ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.FileRecord{}
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *f)
	}
	return out, rows.Err()
}

func (s *Store) ListFilesByProject(ctx context.Context, projectID string) ([]model.FileRecord, error) {
	rows, err := s.db.QueryContext(ctx, fileSelectSQL+` WHERE project_id = ? ORDER BY created_at DESC LIMIT 100`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.FileRecord{}
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *f)
	}
	return out, rows.Err()
}

func (s *Store) ListFilesByIDs(ctx context.Context, ids []string) ([]model.FileRecord, error) {
	if len(ids) == 0 {
		return []model.FileRecord{}, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx, fileSelectSQL+` WHERE id IN (`+strings.Join(placeholders, ",")+`) ORDER BY created_at ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.FileRecord{}
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *f)
	}
	return out, rows.Err()
}

// =========================================================================
// Helpers
// =========================================================================

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func nonEmpty(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func normalizeTags(tags []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		clean := strings.ToLower(strings.TrimSpace(t))
		if clean != "" && !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out
}
