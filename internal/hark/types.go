package hark

import (
	"errors"
	"fmt"
	"strings"
)

const (
	DefaultBaseURL        = "https://app.hark.com"
	SessionCookieName     = "__Secure-hark.session_token"
	LegacySessionCookie   = "better-auth.session_token"
	DefaultUserAgent      = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136.0.0.0 Safari/537.36"
	CaptchaHeader         = "x-captcha-response"
)

var (
	ErrAuth            = errors.New("hark session expired or unauthorized")
	ErrCaptchaRequired = errors.New("cloudflare turnstile captcha required")
	ErrRateLimited     = errors.New("hark rate limited")
)

type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("hark HTTP %d (%s): %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("hark HTTP %d: %s", e.Status, e.Message)
}

func IsAuthError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrAuth) {
		return true
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status == 401 || apiErr.Status == 403 && apiErr.Code != "CAPTCHA_REQUIRED"
	}
	return false
}

type SessionData struct {
	UserID    string
	Email     string
	Name      string
	ExpiresAt string
}

type UsageMeter struct {
	Used         int64  `json:"used"`
	Limit        int64  `json:"limit"`
	Remaining    int64  `json:"remaining"`
	RemainingPct int    `json:"remaining_pct"`
	ResetsAt     string `json:"resets_at"`
}

type BillingSummary struct {
	PlanName string     `json:"plan_name"`
	Daily    UsageMeter `json:"daily"`
	Monthly  UsageMeter `json:"monthly"`
}

type Conversation struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Kind      string `json:"kind"` // "main" | "project"
	Archived  bool   `json:"archived"`
	Unread    bool   `json:"unread"`
	UpdatedAt int64  `json:"updated_at"`
}

type Attachment struct {
	ID          string `json:"id,omitempty"`
	AttachmentID string `json:"attachment_id,omitempty"`
	Name        string `json:"name"`
	MediaType   string `json:"media_type"`
	Size        int64  `json:"size,omitempty"`
	DownloadURL string `json:"download_url,omitempty"`
	Path        string `json:"path,omitempty"`
	S3Key       string `json:"s3_key,omitempty"`
	Kind        string `json:"kind,omitempty"`
}

type ToolCall struct {
	DispatchID string `json:"dispatch_id,omitempty"`
	ToolName   string `json:"tool_name,omitempty"`
	Status     string `json:"status,omitempty"`
}

type Message struct {
	ID                   string       `json:"id"`
	Role                 string       `json:"role"`
	Content              string       `json:"content"`
	Source               string       `json:"source,omitempty"`
	Kind                 string       `json:"kind,omitempty"`
	TriggeredByMessageID string       `json:"triggered_by_message_id,omitempty"`
	JobStatus            string       `json:"job_status,omitempty"`
	IsStreaming          bool         `json:"is_streaming"`
	HasUserInputRequest  bool         `json:"has_user_input_request"`
	HasUserInputResolved bool         `json:"has_user_input_resolved"`
	UserInputPrompt      string       `json:"user_input_prompt,omitempty"`
	Attachments          []Attachment `json:"attachments,omitempty"`
	ToolCalls            []ToolCall   `json:"tool_calls,omitempty"`
	Timestamp            int64        `json:"timestamp"`
}

type ReplyEvaluation struct {
	Running               bool
	Terminal              bool
	NeedsClarification    bool
	ClarificationQuestion string
	Text                  string
	Attachments           []Attachment
	LastAssistantID       string
	Signature             string
}

// ParseCookieInput accepts either a raw __Secure-hark.session_token value or a full Cookie header string.
func ParseCookieInput(raw string) map[string]string {
	out := map[string]string{}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return out
	}
	// Strip leading "Cookie:" if user pasted the entire header line.
	if len(trimmed) > 7 && strings.EqualFold(trimmed[:7], "Cookie:") {
		trimmed = strings.TrimSpace(trimmed[7:])
	}
	if !strings.Contains(trimmed, ";") && !strings.Contains(trimmed, "=") {
		out[SessionCookieName] = trimmed
		return out
	}
	for _, part := range strings.Split(trimmed, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		idx := strings.IndexByte(part, '=')
		if idx <= 0 {
			continue
		}
		name := strings.TrimSpace(part[:idx])
		val := strings.TrimSpace(part[idx+1:])
		if name != "" {
			out[name] = val
		}
	}
	return out
}
