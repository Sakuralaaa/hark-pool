package auth

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"hark-pool/internal/crypto"
	"hark-pool/internal/db"
	"hark-pool/internal/model"
)

const (
	AdminCookieName = "hark_pool_admin"
	adminSessionTTL = 7 * 24 * time.Hour
)

type ctxKey int

const (
	apiKeyCtxKey ctxKey = iota
)

// Manager handles admin setup/login, login rate limiting, and API key auth.
type Manager struct {
	store *db.Store

	rlMu      sync.Mutex
	attempts  map[string][]time.Time
	rlWindow  time.Duration
	rlMaxHits int
}

func NewManager(store *db.Store) *Manager {
	return &Manager{
		store:     store,
		attempts:  make(map[string][]time.Time),
		rlWindow:  5 * time.Minute,
		rlMaxHits: 10,
	}
}

func (m *Manager) IsInitialized(ctx context.Context) (bool, error) {
	v, ok, err := m.store.GetSetting(ctx, "initialized")
	if err != nil {
		return false, err
	}
	return ok && v == "true", nil
}

func (m *Manager) SetupAdmin(ctx context.Context, password, publicBaseURL string) (string, error) {
	init, err := m.IsInitialized(ctx)
	if err != nil {
		return "", err
	}
	if init {
		return "", errors.New("system is already initialized")
	}
	if len(password) < 8 {
		return "", errors.New("password must be at least 8 characters")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	if err := m.store.SetSetting(ctx, "admin_password_hash", string(hash)); err != nil {
		return "", err
	}
	if strings.TrimSpace(publicBaseURL) != "" {
		if err := m.store.SetSetting(ctx, "public_base_url", strings.TrimRight(strings.TrimSpace(publicBaseURL), "/")); err != nil {
			return "", err
		}
	}
	if err := m.store.SetSetting(ctx, "initialized", "true"); err != nil {
		return "", err
	}
	return m.CreateAdminSession(ctx)
}

func (m *Manager) ChangePassword(ctx context.Context, currentPassword, newPassword string) (string, error) {
	if len(newPassword) < 8 {
		return "", errors.New("new password must be at least 8 characters")
	}
	hash, ok, err := m.store.GetSetting(ctx, "admin_password_hash")
	if err != nil || !ok {
		return "", errors.New("admin password not set")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(currentPassword)); err != nil {
		return "", errors.New("current password is incorrect")
	}
	newHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	if err := m.store.SetSetting(ctx, "admin_password_hash", string(newHash)); err != nil {
		return "", err
	}
	_ = m.store.DeleteAllAdminSessions(ctx)
	return m.CreateAdminSession(ctx)
}

func (m *Manager) CheckRateLimit(ip string) bool {
	m.rlMu.Lock()
	defer m.rlMu.Unlock()
	now := time.Now()
	cutoff := now.Add(-m.rlWindow)
	list := m.attempts[ip]
	kept := list[:0]
	for _, ts := range list {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= m.rlMaxHits {
		m.attempts[ip] = kept
		return false
	}
	m.attempts[ip] = kept
	return true
}

func (m *Manager) RecordFailedLogin(ip string) {
	m.rlMu.Lock()
	defer m.rlMu.Unlock()
	m.attempts[ip] = append(m.attempts[ip], time.Now())
}

func (m *Manager) ClearFailedLogin(ip string) {
	m.rlMu.Lock()
	defer m.rlMu.Unlock()
	delete(m.attempts, ip)
}

func (m *Manager) LoginAdmin(ctx context.Context, password, clientIP string) (string, error) {
	if !m.CheckRateLimit(clientIP) {
		return "", errors.New("too many failed login attempts, please try again later")
	}
	hash, ok, err := m.store.GetSetting(ctx, "admin_password_hash")
	if err != nil || !ok {
		return "", errors.New("admin account not initialized")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		m.RecordFailedLogin(clientIP)
		return "", errors.New("invalid password")
	}
	m.ClearFailedLogin(clientIP)
	return m.CreateAdminSession(ctx)
}

func (m *Manager) CreateAdminSession(ctx context.Context) (string, error) {
	raw, err := crypto.RandomHex(32)
	if err != nil {
		return "", err
	}
	exp := time.Now().Add(adminSessionTTL).Unix()
	if err := m.store.CreateAdminSession(ctx, crypto.SHA256Hex(raw), exp); err != nil {
		return "", err
	}
	return raw, nil
}

func (m *Manager) ValidateAdminRequest(r *http.Request) bool {
	c, err := r.Cookie(AdminCookieName)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return false
	}
	ok, err := m.store.ValidateAdminSession(r.Context(), crypto.SHA256Hex(c.Value))
	return err == nil && ok
}

func (m *Manager) LogoutAdmin(r *http.Request) {
	c, err := r.Cookie(AdminCookieName)
	if err != nil || c.Value == "" {
		return
	}
	_ = m.store.DeleteAdminSession(r.Context(), crypto.SHA256Hex(c.Value))
}

func SetAdminCookie(w http.ResponseWriter, r *http.Request, token string) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     AdminCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   int(adminSessionTTL.Seconds()),
	})
}

func ClearAdminCookie(w http.ResponseWriter, r *http.Request) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     AdminCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   -1,
	})
}

// =========================================================================
// API Keys
// =========================================================================

func (m *Manager) GenerateAPIKey(ctx context.Context, name, scope, boundAccountID string) (model.APIKey, string, error) {
	perms := model.LegacyScopeToPermissions(scope)
	if len(perms) == 0 {
		return model.APIKey{}, "", fmt.Errorf("invalid scope: %s", scope)
	}
	return m.GenerateAPIKeyWithPermissions(ctx, name, perms, scope, boundAccountID)
}

func (m *Manager) GenerateAPIKeyWithPermissions(ctx context.Context, name string, permissions []string, scope, boundAccountID string) (model.APIKey, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return model.APIKey{}, "", errors.New("key name is required")
	}
	allowed := map[string]bool{}
	for _, p := range model.AllPermissions {
		allowed[p] = true
	}
	seen := map[string]bool{}
	cleanPerms := make([]string, 0, len(permissions))
	for _, p := range permissions {
		p = strings.TrimSpace(p)
		if allowed[p] && !seen[p] {
			seen[p] = true
			cleanPerms = append(cleanPerms, p)
		}
	}
	if len(cleanPerms) == 0 {
		return model.APIKey{}, "", errors.New("at least one permission must be selected")
	}
	if scope == "" {
		scope = "custom"
	}
	secretPart, err := crypto.RandomHex(24)
	if err != nil {
		return model.APIKey{}, "", err
	}
	idPart, err := crypto.RandomHex(6)
	if err != nil {
		return model.APIKey{}, "", err
	}
	plaintext := "hk_" + secretPart
	prefix := plaintext[:12]
	rec := model.APIKey{
		ID:             "key_" + idPart,
		Name:           name,
		Prefix:         prefix,
		KeyHash:        crypto.SHA256Hex(plaintext),
		Scope:          scope,
		Permissions:    cleanPerms,
		BoundAccountID: strings.TrimSpace(boundAccountID),
		Revoked:        false,
		CreatedAt:      model.NowUnix(),
	}
	if err := m.store.CreateAPIKey(ctx, rec); err != nil {
		return model.APIKey{}, "", err
	}
	return rec, plaintext, nil
}

func (m *Manager) VerifyBearerToken(ctx context.Context, rawToken string) (*model.APIKey, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return nil, errors.New("missing bearer token")
	}
	k, err := m.store.GetAPIKeyByHash(ctx, crypto.SHA256Hex(rawToken))
	if err != nil {
		return nil, errors.New("invalid api key")
	}
	if k.Revoked {
		return nil, errors.New("api key has been revoked")
	}
	_ = m.store.TouchAPIKeyUsed(ctx, k.ID)
	return k, nil
}

func ExtractBearer(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

func WithAPIKey(ctx context.Context, k *model.APIKey) context.Context {
	return context.WithValue(ctx, apiKeyCtxKey, k)
}

func APIKeyFromContext(ctx context.Context) *model.APIKey {
	v, _ := ctx.Value(apiKeyCtxKey).(*model.APIKey)
	return v
}

func ClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
			return strings.TrimSpace(parts[0])
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}
