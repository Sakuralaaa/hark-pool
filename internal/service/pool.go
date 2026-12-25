package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"hark-pool/internal/crypto"
	"hark-pool/internal/db"
	"hark-pool/internal/hark"
	"hark-pool/internal/model"
)

type otpSession struct {
	client    *hark.Client
	createdAt time.Time
}

// PoolService manages Hark accounts, encrypted cookies, OTP onboarding, health keepalive, and Hark clients.
type PoolService struct {
	store  *db.Store
	keys   *crypto.KeyRing
	logger *slog.Logger

	onAccountExpired func(accountID, alias string)

	otpMu       sync.Mutex
	otpSessions map[string]*otpSession
}

func NewPoolService(store *db.Store, keys *crypto.KeyRing, logger *slog.Logger) *PoolService {
	if logger == nil {
		logger = slog.Default()
	}
	return &PoolService{
		store:       store,
		keys:        keys,
		logger:      logger,
		otpSessions: make(map[string]*otpSession),
	}
}

func (p *PoolService) SetOnAccountExpired(fn func(accountID, alias string)) {
	p.onAccountExpired = fn
}

func (p *PoolService) encryptCookieMap(cookies map[string]string) ([]byte, []byte, error) {
	if len(cookies) == 0 {
		return nil, nil, errors.New("cookie data is empty")
	}
	raw, err := json.Marshal(cookies)
	if err != nil {
		return nil, nil, err
	}
	return p.keys.EncryptCookie(raw)
}

func (p *PoolService) decryptCookieMap(ciphertext, nonce []byte) (map[string]string, error) {
	raw, err := p.keys.DecryptCookie(ciphertext, nonce)
	if err != nil {
		return nil, err
	}
	var cookies map[string]string
	if err := json.Unmarshal(raw, &cookies); err != nil {
		return nil, err
	}
	return cookies, nil
}

// ClientForAccount builds a Hark API client with the account's decrypted cookies and auto-rotation persistence.
func (p *PoolService) ClientForAccount(ctx context.Context, accountID string) (*hark.Client, error) {
	sec, err := p.store.GetAccountSecrets(ctx, accountID)
	if err != nil {
		return nil, err
	}
	cookies, err := p.decryptCookieMap(sec.CookieCiphertext, sec.CookieNonce)
	if err != nil {
		return nil, fmt.Errorf("decrypt cookies: %w", err)
	}
	cfg, err := p.store.GetRuntimeSettings(ctx)
	if err != nil {
		cfg = model.DefaultSettings()
	}
	client := hark.NewClient(
		cookies,
		hark.WithBaseURL(cfg.HarkBaseURL),
		hark.WithTimezone(cfg.Timezone),
		hark.WithCookieRotateCallback(func(updated map[string]string) {
			ct, nonce, err := p.encryptCookieMap(updated)
			if err != nil {
				p.logger.Warn("failed to encrypt rotated cookies", "account_id", accountID, "err", err)
				return
			}
			if err := p.store.UpdateAccountCookies(context.Background(), accountID, ct, nonce); err != nil {
				p.logger.Warn("failed to save rotated cookies", "account_id", accountID, "err", err)
			}
		}),
	)
	return client, nil
}

// AddAccountByCookie imports a Hark session token or full Cookie header, validates it, fetches billing, and syncs projects.
func (p *PoolService) AddAccountByCookie(ctx context.Context, alias, role string, specialty []string, rawCookie string) (*model.Account, error) {
	cookies := hark.ParseCookieInput(rawCookie)
	if len(cookies) == 0 {
		return nil, errors.New("invalid cookie or session token")
	}
	alias = strings.TrimSpace(alias)
	if alias == "" {
		// Derive alias from Hark session email if omitted
		cfg, _ := p.store.GetRuntimeSettings(ctx)
		if sess, err := hark.NewClient(cookies, hark.WithBaseURL(cfg.HarkBaseURL)).GetSession(ctx); err == nil && sess != nil {
			if sess.Email != "" {
				alias = strings.Split(sess.Email, "@")[0]
			} else if sess.Name != "" {
				alias = sess.Name
			}
		}
		if alias == "" {
			rnd, _ := crypto.RandomHex(2)
			alias = "hark-" + rnd
		}
	}
	if role != model.AccountRoleCommander && role != model.AccountRoleWorker {
		role = model.AccountRoleWorker
	}
	return p.createAndVerifyAccount(ctx, alias, role, specialty, cookies)
}

type BatchCookieItemResult struct {
	Line         int    `json:"line"`
	Status       string `json:"status"` // imported | skipped_duplicate | skipped_existing | failed
	AccountID    string `json:"account_id,omitempty"`
	AccountAlias string `json:"account_alias,omitempty"`
	Email        string `json:"email,omitempty"`
	Message      string `json:"message,omitempty"`
}

type BatchCookieImportResult struct {
	Total            int                     `json:"total"`
	Imported         int                     `json:"imported"`
	SkippedDuplicate int                     `json:"skipped_duplicate"`
	SkippedExisting  int                     `json:"skipped_existing"`
	Failed           int                     `json:"failed"`
	Items            []BatchCookieItemResult `json:"items"`
}

func canonicalCookieKey(cookies map[string]string) string {
	if tok := strings.TrimSpace(cookies[hark.SessionCookieName]); tok != "" {
		return "s:" + tok
	}
	if tok := strings.TrimSpace(cookies[hark.LegacySessionCookie]); tok != "" {
		return "l:" + tok
	}
	keys := make([]string, 0, len(cookies))
	for k := range cookies {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(cookies[k])
		b.WriteByte(';')
	}
	return b.String()
}

// BatchImportCookies parses one cookie/token per non-empty line, deduplicates identical tokens
// and already-existing Hark accounts (by hark_user_id or email), and imports new valid accounts.
func (p *PoolService) BatchImportCookies(ctx context.Context, rawText, singleAlias string) (*BatchCookieImportResult, error) {
	normalized := strings.ReplaceAll(rawText, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	type rawEntry struct {
		line    int
		cookies map[string]string
		key     string
	}

	var entries []rawEntry
	for idx, line := range strings.Split(normalized, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		cookies := hark.ParseCookieInput(trimmed)
		entries = append(entries, rawEntry{
			line:    idx + 1,
			cookies: cookies,
			key:     canonicalCookieKey(cookies),
		})
	}
	if len(entries) == 0 {
		return nil, errors.New("请至少输入一条 Cookie 或 Session Token")
	}

	res := &BatchCookieImportResult{
		Total: len(entries),
		Items: make([]BatchCookieItemResult, len(entries)),
	}

	// Step 1: Deduplicate invalid or repeated tokens within the pasted batch.
	seenToken := make(map[string]int, len(entries))
	toCheck := make([]int, 0, len(entries))
	for i, e := range entries {
		res.Items[i] = BatchCookieItemResult{Line: e.line}
		if len(e.cookies) == 0 || e.key == "" {
			res.Items[i].Status = "failed"
			res.Items[i].Message = "无效的 Cookie 格式"
			res.Failed++
			continue
		}
		if firstLine, dup := seenToken[e.key]; dup {
			res.Items[i].Status = "skipped_duplicate"
			res.Items[i].Message = fmt.Sprintf("与第 %d 行重复，已跳过", firstLine)
			res.SkippedDuplicate++
			continue
		}
		seenToken[e.key] = e.line
		toCheck = append(toCheck, i)
	}

	if len(toCheck) == 0 {
		return res, nil
	}

	// Step 2: Validate sessions concurrently (bounded to 4 workers) before writing to DB.
	cfg, _ := p.store.GetRuntimeSettings(ctx)
	type sessOutcome struct {
		sess *hark.SessionData
		err  error
	}
	outcomes := make([]sessOutcome, len(entries))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, idx := range toCheck {
		i := idx
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			c := hark.NewClient(entries[i].cookies, hark.WithBaseURL(cfg.HarkBaseURL), hark.WithTimezone(cfg.Timezone))
			sess, err := c.GetSession(ctx)
			outcomes[i] = sessOutcome{sess: sess, err: err}
		}()
	}
	wg.Wait()

	// Step 3: Load existing accounts from DB to skip any account already present (by hark_user_id or email)
	// and track used aliases to prevent UNIQUE(alias) collisions.
	existingAccounts, err := p.store.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	existingByUserID := make(map[string]string, len(existingAccounts))
	existingByEmail := make(map[string]string, len(existingAccounts))
	usedAliases := make(map[string]bool, len(existingAccounts))
	for _, a := range existingAccounts {
		if a.HarkUserID != "" {
			existingByUserID[a.HarkUserID] = a.Alias
		}
		if e := strings.ToLower(strings.TrimSpace(a.Email)); e != "" {
			existingByEmail[e] = a.Alias
		}
		if al := strings.ToLower(strings.TrimSpace(a.Alias)); al != "" {
			usedAliases[al] = true
		}
	}

	type acceptedItem struct {
		idx     int
		alias   string
		cookies map[string]string
	}
	var accepted []acceptedItem

	for _, i := range toCheck {
		out := outcomes[i]
		if out.err != nil || out.sess == nil || out.sess.UserID == "" {
			msg := "Cookie 无效或已过期"
			if out.err != nil && !hark.IsAuthError(out.err) {
				msg = out.err.Error()
			}
			res.Items[i].Status = "failed"
			res.Items[i].Message = msg
			res.Failed++
			continue
		}

		uid := strings.TrimSpace(out.sess.UserID)
		email := strings.TrimSpace(out.sess.Email)
		emailKey := strings.ToLower(email)

		if existingAlias, exists := existingByUserID[uid]; exists {
			res.Items[i].Status = "skipped_existing"
			res.Items[i].AccountAlias = existingAlias
			res.Items[i].Email = email
			res.Items[i].Message = fmt.Sprintf("账号已存在（%s），已跳过", existingAlias)
			res.SkippedExisting++
			continue
		}
		if emailKey != "" {
			if existingAlias, exists := existingByEmail[emailKey]; exists {
				res.Items[i].Status = "skipped_existing"
				res.Items[i].AccountAlias = existingAlias
				res.Items[i].Email = email
				res.Items[i].Message = fmt.Sprintf("账号已存在（%s），已跳过", existingAlias)
				res.SkippedExisting++
				continue
			}
		}

		// Determine a unique alias
		alias := ""
		if len(entries) == 1 && strings.TrimSpace(singleAlias) != "" {
			alias = strings.TrimSpace(singleAlias)
		} else if email != "" {
			alias = strings.Split(email, "@")[0]
		} else if strings.TrimSpace(out.sess.Name) != "" {
			alias = strings.TrimSpace(out.sess.Name)
		}
		if alias == "" {
			rnd, _ := crypto.RandomHex(2)
			alias = "hark-" + rnd
		}
		for usedAliases[strings.ToLower(alias)] {
			rnd, _ := crypto.RandomHex(2)
			alias = alias + "-" + rnd
		}

		// Mark immediately so another cookie for the same Hark account in this batch is also skipped!
		usedAliases[strings.ToLower(alias)] = true
		existingByUserID[uid] = alias
		if emailKey != "" {
			existingByEmail[emailKey] = alias
		}

		accepted = append(accepted, acceptedItem{
			idx:     i,
			alias:   alias,
			cookies: entries[i].cookies,
		})
	}

	// Step 4: Create & verify/sync accepted accounts (bounded to 3 concurrent workers).
	var mu sync.Mutex
	semImport := make(chan struct{}, 3)
	var wgImport sync.WaitGroup
	for _, item := range accepted {
		it := item
		wgImport.Add(1)
		go func() {
			defer wgImport.Done()
			semImport <- struct{}{}
			defer func() { <-semImport }()

			acc, err := p.createAndVerifyAccount(ctx, it.alias, model.AccountRoleWorker, nil, it.cookies)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if acc != nil {
					res.Items[it.idx].Status = "imported"
					res.Items[it.idx].AccountID = acc.ID
					res.Items[it.idx].AccountAlias = acc.Alias
					res.Items[it.idx].Email = acc.Email
					res.Items[it.idx].Message = "已保存但同步警告：" + err.Error()
					res.Imported++
				} else {
					res.Items[it.idx].Status = "failed"
					res.Items[it.idx].Message = err.Error()
					res.Failed++
				}
				return
			}
			res.Items[it.idx].Status = "imported"
			res.Items[it.idx].AccountID = acc.ID
			res.Items[it.idx].AccountAlias = acc.Alias
			res.Items[it.idx].Email = acc.Email
			res.Items[it.idx].Message = "已接入并同步"
			res.Imported++
		}()
	}
	wgImport.Wait()

	return res, nil
}

// ImportCookiesFromBrowser creates a new account or refreshes an existing account from captured browser cookies.
func (p *PoolService) ImportCookiesFromBrowser(ctx context.Context, existingAccountID, alias string, cookies map[string]string) (*model.Account, error) {
	if len(cookies) == 0 {
		return nil, errors.New("no cookies captured")
	}
	if strings.TrimSpace(existingAccountID) != "" {
		return p.UpdateAccountCookieMap(ctx, existingAccountID, cookies)
	}
	alias = strings.TrimSpace(alias)
	cfg, _ := p.store.GetRuntimeSettings(ctx)
	if alias == "" {
		if sess, err := hark.NewClient(cookies, hark.WithBaseURL(cfg.HarkBaseURL)).GetSession(ctx); err == nil && sess != nil {
			if sess.Email != "" {
				alias = strings.Split(sess.Email, "@")[0]
			} else if sess.Name != "" {
				alias = sess.Name
			}
		}
	}
	if alias == "" {
		rnd, _ := crypto.RandomHex(2)
		alias = "hark-" + rnd
	}
	// Avoid alias collision by appending a short suffix if needed
	if _, err := p.store.GetAccount(ctx, alias); err == nil {
		rnd, _ := crypto.RandomHex(2)
		alias = alias + "-" + rnd
	}
	return p.createAndVerifyAccount(ctx, alias, model.AccountRoleWorker, nil, cookies)
}

// RequestEmailOTP starts the email OTP login flow for an email address.
func (p *PoolService) RequestEmailOTP(ctx context.Context, email, captchaToken string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || !strings.Contains(email, "@") {
		return errors.New("valid email address is required")
	}
	cfg, _ := p.store.GetRuntimeSettings(ctx)
	client := hark.NewClient(nil, hark.WithBaseURL(cfg.HarkBaseURL), hark.WithTimezone(cfg.Timezone))
	if err := client.RequestEmailOTP(ctx, email, captchaToken); err != nil {
		return err
	}
	p.otpMu.Lock()
	p.cleanupExpiredOTPLocked()
	p.otpSessions[email] = &otpSession{client: client, createdAt: time.Now()}
	p.otpMu.Unlock()
	return nil
}

// CompleteEmailOTP verifies the OTP code and either creates a new account or updates an existing account's cookies.
func (p *PoolService) CompleteEmailOTP(ctx context.Context, existingAccountID, alias, role string, specialty []string, email, otp string) (*model.Account, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	otp = strings.TrimSpace(otp)
	if email == "" || otp == "" {
		return nil, errors.New("email and otp are required")
	}

	p.otpMu.Lock()
	sess := p.otpSessions[email]
	delete(p.otpSessions, email)
	p.otpMu.Unlock()

	var client *hark.Client
	if sess != nil {
		client = sess.client
	} else {
		cfg, _ := p.store.GetRuntimeSettings(ctx)
		client = hark.NewClient(nil, hark.WithBaseURL(cfg.HarkBaseURL), hark.WithTimezone(cfg.Timezone))
	}

	if _, err := client.LoginEmailOTP(ctx, email, otp); err != nil {
		return nil, fmt.Errorf("email OTP verification failed: %w", err)
	}
	cookies := client.ExportCookies()
	if len(cookies) == 0 {
		return nil, errors.New("login succeeded but Hark returned no session cookies")
	}

	if strings.TrimSpace(existingAccountID) != "" {
		return p.UpdateAccountCookieMap(ctx, existingAccountID, cookies)
	}
	if strings.TrimSpace(alias) == "" {
		alias = strings.Split(email, "@")[0]
	}
	if role != model.AccountRoleCommander && role != model.AccountRoleWorker {
		role = model.AccountRoleWorker
	}
	return p.createAndVerifyAccount(ctx, alias, role, specialty, cookies)
}

func (p *PoolService) cleanupExpiredOTPLocked() {
	cutoff := time.Now().Add(-15 * time.Minute)
	for k, v := range p.otpSessions {
		if v.createdAt.Before(cutoff) {
			delete(p.otpSessions, k)
		}
	}
}

func (p *PoolService) createAndVerifyAccount(ctx context.Context, alias, role string, specialty []string, cookies map[string]string) (*model.Account, error) {
	ct, nonce, err := p.encryptCookieMap(cookies)
	if err != nil {
		return nil, err
	}
	idHex, err := crypto.RandomHex(6)
	if err != nil {
		return nil, err
	}
	now := model.NowUnix()
	acc := model.Account{
		ID:                  "acc_" + idHex,
		Alias:               alias,
		Role:                role,
		Specialty:           specialty,
		Status:              model.AccountStatusPending,
		Enabled:             true,
		DailyRemainingPct:   100,
		MonthlyRemainingPct: 100,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	if err := p.store.CreateAccount(ctx, acc, ct, nonce); err != nil {
		return nil, err
	}
	verified, err := p.VerifyAndRefreshAccount(ctx, acc.ID)
	if err != nil {
		// Keep account record so user can see exact error and retry or delete,
		// but return both account and error.
		curr, _ := p.store.GetAccount(ctx, acc.ID)
		return curr, err
	}
	return verified, nil
}

// ReimportAccountCookie replaces an account's cookies and immediately verifies + syncs.
func (p *PoolService) ReimportAccountCookie(ctx context.Context, accountID, rawCookie string) (*model.Account, error) {
	cookies := hark.ParseCookieInput(rawCookie)
	if len(cookies) == 0 {
		return nil, errors.New("invalid cookie or session token")
	}
	return p.UpdateAccountCookieMap(ctx, accountID, cookies)
}

func (p *PoolService) UpdateAccountCookieMap(ctx context.Context, accountID string, cookies map[string]string) (*model.Account, error) {
	ct, nonce, err := p.encryptCookieMap(cookies)
	if err != nil {
		return nil, err
	}
	if err := p.store.UpdateAccountCookies(ctx, accountID, ct, nonce); err != nil {
		return nil, err
	}
	return p.VerifyAndRefreshAccount(ctx, accountID)
}

// VerifyAndRefreshAccount calls get-session + billing/summary and syncs projects.
func (p *PoolService) VerifyAndRefreshAccount(ctx context.Context, accountID string) (*model.Account, error) {
	acc, err := p.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, err
	}
	client, err := p.ClientForAccount(ctx, acc.ID)
	if err != nil {
		_ = p.store.MarkAccountStatus(ctx, acc.ID, model.AccountStatusError, err.Error())
		return nil, err
	}

	sess, err := client.GetSession(ctx)
	if err != nil {
		if hark.IsAuthError(err) {
			p.HandleAccountExpired(ctx, acc.ID, acc.Alias, "Session expired or invalid cookie")
		} else {
			_ = p.store.MarkAccountStatus(ctx, acc.ID, model.AccountStatusError, err.Error())
		}
		return nil, err
	}

	now := model.NowUnix()
	acc.Email = sess.Email
	acc.HarkUserID = sess.UserID
	acc.Status = model.AccountStatusHealthy
	acc.StatusMessage = "OK"
	acc.LastKeepaliveAt = &now

	if billing, berr := client.GetBillingSummary(ctx); berr == nil && billing != nil {
		acc.PlanName = billing.PlanName
		acc.DailyUsed = billing.Daily.Used
		acc.DailyLimit = billing.Daily.Limit
		acc.DailyRemainingPct = billing.Daily.RemainingPct
		acc.DailyResetsAt = billing.Daily.ResetsAt
		acc.MonthlyUsed = billing.Monthly.Used
		acc.MonthlyLimit = billing.Monthly.Limit
		acc.MonthlyRemainingPct = billing.Monthly.RemainingPct
		acc.MonthlyResetsAt = billing.Monthly.ResetsAt
	} else if berr != nil {
		p.logger.Warn("billing summary fetch failed", "account", acc.Alias, "err", berr)
	}

	if err := p.store.UpdateAccountHealth(ctx, *acc); err != nil {
		return nil, err
	}

	// Also sync projects right after verification
	projSvc := NewProjectService(p.store, p, p.logger)
	if _, serr := projSvc.SyncAccountProjects(ctx, acc.ID); serr != nil {
		p.logger.Warn("initial project sync failed", "account", acc.Alias, "err", serr)
	}

	return p.store.GetAccount(ctx, acc.ID)
}

// KeepaliveAll refreshes session + billing for all enabled accounts.
func (p *PoolService) KeepaliveAll(ctx context.Context) {
	accounts, err := p.store.ListAccounts(ctx)
	if err != nil {
		p.logger.Error("keepalive list accounts failed", "err", err)
		return
	}
	for _, acc := range accounts {
		if !acc.Enabled {
			continue
		}
		if _, err := p.KeepaliveOne(ctx, acc.ID); err != nil {
			p.logger.Warn("account keepalive failed", "account", acc.Alias, "err", err)
		}
	}
}

func (p *PoolService) KeepaliveOne(ctx context.Context, accountID string) (*model.Account, error) {
	acc, err := p.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, err
	}
	client, err := p.ClientForAccount(ctx, acc.ID)
	if err != nil {
		return nil, err
	}
	sess, err := client.GetSession(ctx)
	if err != nil {
		if hark.IsAuthError(err) {
			p.HandleAccountExpired(ctx, acc.ID, acc.Alias, "Cookie expired during keepalive")
		} else {
			_ = p.store.MarkAccountStatus(ctx, acc.ID, model.AccountStatusError, err.Error())
		}
		return nil, err
	}

	now := model.NowUnix()
	acc.Email = sess.Email
	acc.HarkUserID = sess.UserID
	acc.Status = model.AccountStatusHealthy
	acc.StatusMessage = "OK"
	acc.LastKeepaliveAt = &now

	if billing, berr := client.GetBillingSummary(ctx); berr == nil && billing != nil {
		acc.PlanName = billing.PlanName
		acc.DailyUsed = billing.Daily.Used
		acc.DailyLimit = billing.Daily.Limit
		acc.DailyRemainingPct = billing.Daily.RemainingPct
		acc.DailyResetsAt = billing.Daily.ResetsAt
		acc.MonthlyUsed = billing.Monthly.Used
		acc.MonthlyLimit = billing.Monthly.Limit
		acc.MonthlyRemainingPct = billing.Monthly.RemainingPct
		acc.MonthlyResetsAt = billing.Monthly.ResetsAt
	}
	if err := p.store.UpdateAccountHealth(ctx, *acc); err != nil {
		return nil, err
	}
	return p.store.GetAccount(ctx, acc.ID)
}

// HandleAccountExpired marks the account expired and triggers failover of queued tasks.
func (p *PoolService) HandleAccountExpired(ctx context.Context, accountID, alias, reason string) {
	_ = p.store.MarkAccountStatus(ctx, accountID, model.AccountStatusExpired, reason)
	if n, err := p.store.RerouteQueuedTasksFromAccount(ctx, accountID, alias); err == nil && n > 0 {
		p.logger.Info("rerouted queued tasks away from expired account", "account", alias, "count", n)
	}
	if p.onAccountExpired != nil {
		p.onAccountExpired(accountID, alias)
	}
}
