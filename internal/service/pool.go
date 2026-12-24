package service

import (
	"context"
	"encoding/json"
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
