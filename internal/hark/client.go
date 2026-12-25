package hark

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Client is a cookie-authenticated HTTP client for Hark's web API (app.hark.com/api).
type Client struct {
	baseURL    string
	timezone   string
	httpClient *http.Client

	mu        sync.RWMutex
	cookies   map[string]string
	onRotate  func(cookies map[string]string)
}

type ClientOption func(*Client)

func WithBaseURL(u string) ClientOption {
	return func(c *Client) {
		if strings.TrimSpace(u) != "" {
			c.baseURL = strings.TrimRight(strings.TrimSpace(u), "/")
		}
	}
}

func WithTimezone(tz string) ClientOption {
	return func(c *Client) {
		if strings.TrimSpace(tz) != "" {
			c.timezone = strings.TrimSpace(tz)
		}
	}
}

func WithCookieRotateCallback(fn func(map[string]string)) ClientOption {
	return func(c *Client) {
		c.onRotate = fn
	}
}

func WithHTTPClient(hc *http.Client) ClientOption {
	return func(c *Client) {
		if hc != nil {
			c.httpClient = hc
		}
	}
}

func NewClient(cookies map[string]string, opts ...ClientOption) *Client {
	copied := make(map[string]string, len(cookies))
	for k, v := range cookies {
		copied[k] = v
	}
	c := &Client{
		baseURL:  DefaultBaseURL,
		timezone: "Asia/Shanghai",
		cookies:  copied,
		httpClient: &http.Client{
			Timeout: 45 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func (c *Client) ExportCookies() map[string]string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[string]string, len(c.cookies))
	for k, v := range c.cookies {
		out[k] = v
	}
	return out
}

func (c *Client) cookieHeader() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.cookies) == 0 {
		return ""
	}
	parts := make([]string, 0, len(c.cookies))
	for k, v := range c.cookies {
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, "; ")
}

func (c *Client) captureSetCookies(resp *http.Response) {
	setCookies := resp.Cookies()
	if len(setCookies) == 0 {
		return
	}
	changed := false
	c.mu.Lock()
	for _, sc := range setCookies {
		if sc.Name == "" {
			continue
		}
		if sc.MaxAge < 0 || sc.Value == "" {
			if _, ok := c.cookies[sc.Name]; ok {
				delete(c.cookies, sc.Name)
				changed = true
			}
			continue
		}
		if c.cookies[sc.Name] != sc.Value {
			c.cookies[sc.Name] = sc.Value
			changed = true
		}
	}
	var snapshot map[string]string
	if changed && c.onRotate != nil {
		snapshot = make(map[string]string, len(c.cookies))
		for k, v := range c.cookies {
			snapshot[k] = v
		}
	}
	c.mu.Unlock()
	if snapshot != nil && c.onRotate != nil {
		c.onRotate(snapshot)
	}
}

func (c *Client) doJSON(ctx context.Context, method, apiPath string, query url.Values, body any, extraHeaders map[string]string) (any, error) {
	fullURL := c.baseURL + "/api" + apiPath
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}

	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("User-Agent", DefaultUserAgent)
	req.Header.Set("Origin", c.baseURL)
	req.Header.Set("Referer", c.baseURL+"/")
	req.Header.Set("X-Hark-Locale", "zh-CN")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if ch := c.cookieHeader(); ch != "" {
		req.Header.Set("Cookie", ch)
	}
	for k, v := range extraHeaders {
		if v != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("hark request %s %s failed: %w", method, apiPath, err)
	}
	defer resp.Body.Close()
	c.captureSetCookies(resp)

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("read hark response: %w", err)
	}

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, ErrAuth
	}
	if resp.StatusCode == 401 {
		return nil, ErrAuth
	}
	if resp.StatusCode == 429 {
		return nil, ErrRateLimited
	}
	if resp.StatusCode >= 400 {
		var errObj map[string]any
		_ = json.Unmarshal(rawResp, &errObj)
		code := asString(errObj["code"])
		msg := asString(errObj["message"])
		if msg == "" {
			msg = asString(errObj["error"])
		}
		if msg == "" {
			msg = strings.TrimSpace(string(rawResp))
			if len(msg) > 240 {
				msg = msg[:240]
			}
		}
		if resp.StatusCode == 403 && code == "CAPTCHA_REQUIRED" {
			return nil, fmt.Errorf("%w: %s", ErrCaptchaRequired, msg)
		}
		if resp.StatusCode == 403 {
			return nil, fmt.Errorf("%w: %s", ErrAuth, msg)
		}
		return nil, &APIError{Status: resp.StatusCode, Code: code, Message: msg}
	}

	trimmed := bytes.TrimSpace(rawResp)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var parsed any
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return nil, fmt.Errorf("invalid json from hark %s: %w", apiPath, err)
	}
	return parsed, nil
}

// =========================================================================
// Auth Endpoints
// =========================================================================

func (c *Client) GetSession(ctx context.Context) (*SessionData, error) {
	raw, err := c.doJSON(ctx, http.MethodGet, "/auth/get-session", nil, nil, nil)
	if err != nil {
		return nil, err
	}
	m, ok := raw.(map[string]any)
	if !ok || m == nil {
		return nil, ErrAuth
	}
	user, _ := m["user"].(map[string]any)
	sess, _ := m["session"].(map[string]any)
	if user == nil && sess == nil {
		return nil, ErrAuth
	}
	userID := asString(user["id"])
	if userID == "" {
		userID = asString(sess["userId"])
	}
	if userID == "" {
		return nil, ErrAuth
	}
	return &SessionData{
		UserID:    userID,
		Email:     asString(user["email"]),
		Name:      asString(user["name"]),
		ExpiresAt: asString(sess["expiresAt"]),
	}, nil
}

func (c *Client) RequestEmailOTP(ctx context.Context, email, captchaToken string) error {
	headers := map[string]string{}
	if strings.TrimSpace(captchaToken) != "" {
		headers[CaptchaHeader] = strings.TrimSpace(captchaToken)
	}
	_, err := c.doJSON(ctx, http.MethodPost, "/auth/email-otp/send-verification-otp", nil, map[string]any{
		"email": strings.TrimSpace(email),
		"type":  "sign-in",
	}, headers)
	return err
}

func (c *Client) LoginEmailOTP(ctx context.Context, email, otp string) (*SessionData, error) {
	raw, err := c.doJSON(ctx, http.MethodPost, "/auth/sign-in/email-otp", nil, map[string]any{
		"email": strings.TrimSpace(email),
		"otp":   strings.TrimSpace(otp),
	}, nil)
	if err != nil {
		return nil, err
	}
	if m, ok := raw.(map[string]any); ok {
		user, _ := m["user"].(map[string]any)
		sess, _ := m["session"].(map[string]any)
		if user != nil {
			return &SessionData{
				UserID:    asString(user["id"]),
				Email:     asString(user["email"]),
				Name:      asString(user["name"]),
				ExpiresAt: asString(sess["expiresAt"]),
			}, nil
		}
	}
	// Verify via get-session if sign-in returned minimal body
	return c.GetSession(ctx)
}

// =========================================================================
// Billing Summary
// =========================================================================

func (c *Client) GetBillingSummary(ctx context.Context) (*BillingSummary, error) {
	raw, err := c.doJSON(ctx, http.MethodGet, "/billing/summary", nil, nil, nil)
	if err != nil {
		return nil, err
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("unexpected billing summary payload")
	}
	return ParseBillingSummary(m), nil
}

func ParseBillingSummary(payload map[string]any) *BillingSummary {
	out := &BillingSummary{PlanName: "Unknown"}
	if plan, ok := payload["plan"].(map[string]any); ok {
		if name := strings.TrimSpace(asString(plan["name"])); name != "" {
			out.PlanName = name
		}
	}
	meters, _ := payload["meters"].(map[string]any)
	tokens, _ := meters["harkTokens"].(map[string]any)
	if tokens != nil {
		out.Daily = parseMeter(
			asInt64(tokens["dailyUsed"]),
			asInt64(tokens["dailyLimit"]),
			asString(tokens["dailyResetsAt"]),
		)
		out.Monthly = parseMeter(
			asInt64(tokens["poolUsed"]),
			asInt64(tokens["poolLimit"]),
			asString(tokens["poolResetsAt"]),
		)
	} else {
		out.Daily.RemainingPct = 100
		out.Monthly.RemainingPct = 100
	}
	return out
}

func parseMeter(used, limit int64, resetsAt string) UsageMeter {
	if limit <= 0 {
		return UsageMeter{Used: used, Limit: limit, Remaining: 0, RemainingPct: 100, ResetsAt: resetsAt}
	}
	rem := limit - used
	if rem < 0 {
		rem = 0
	}
	pct := int(math.Round(float64(rem) / float64(limit) * 100))
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return UsageMeter{
		Used:         used,
		Limit:        limit,
		Remaining:    rem,
		RemainingPct: pct,
		ResetsAt:     resetsAt,
	}
}

// =========================================================================
// Conversations & Projects
// =========================================================================

func (c *Client) ListConversations(ctx context.Context) ([]Conversation, error) {
	raw, err := c.doJSON(ctx, http.MethodGet, "/conversations", nil, nil, nil)
	if err != nil {
		return nil, err
	}
	var items []any
	switch v := raw.(type) {
	case []any:
		items = v
	case map[string]any:
		if arr, ok := v["conversations"].([]any); ok {
			items = arr
		}
	}
	out := make([]Conversation, 0, len(items))
	for _, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		conv := parseConversation(m)
		if conv.ID != "" {
			out = append(out, conv)
		}
	}
	return out, nil
}

func (c *Client) GetMainConversation(ctx context.Context) (*Conversation, error) {
	q := url.Values{"timezone": {c.timezone}}
	raw, err := c.doJSON(ctx, http.MethodGet, "/conversations/main", q, nil, nil)
	if err != nil {
		return nil, err
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("unexpected /conversations/main payload")
	}
	conv := parseConversation(m)
	if conv.Kind == "" {
		conv.Kind = "main"
	}
	if conv.Title == "" {
		conv.Title = "Main Chat"
	}
	if conv.ID == "" {
		return nil, fmt.Errorf("main conversation response missing id")
	}
	return &conv, nil
}

func (c *Client) ArchiveConversation(ctx context.Context, convID string) error {
	_, err := c.doJSON(ctx, http.MethodPost, "/conversations/"+url.PathEscape(convID)+"/archive", nil, map[string]any{}, nil)
	return err
}

func (c *Client) UnarchiveConversation(ctx context.Context, convID string) error {
	_, err := c.doJSON(ctx, http.MethodPost, "/conversations/"+url.PathEscape(convID)+"/unarchive", nil, map[string]any{}, nil)
	return err
}

func parseConversation(m map[string]any) Conversation {
	id := asString(m["id"])
	if id == "" {
		id = asString(m["conversationId"])
	}
	if id == "" {
		id = asString(m["threadId"])
	}
	kind := strings.ToLower(asString(m["kind"]))
	if kind == "" {
		if asBool(m["isMain"]) {
			kind = "main"
		} else {
			kind = "project"
		}
	}
	title := strings.TrimSpace(asString(m["title"]))
	if title == "" {
		title = strings.TrimSpace(asString(m["name"]))
	}
	if title == "" {
		if kind == "main" {
			title = "Main Chat"
		} else {
			title = id
		}
	}
	return Conversation{
		ID:        id,
		Title:     title,
		Kind:      kind,
		Archived:  asBool(m["archived"]),
		Unread:    asBool(m["unread"]),
		UpdatedAt: asInt64(m["updatedAt"]),
	}
}

// =========================================================================
// Messages & History
// =========================================================================

func (c *Client) SendMessage(ctx context.Context, convID, message, userID, idempotencyKey string, attachments []map[string]any) (string, error) {
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey == "" {
		idempotencyKey = uuid.NewString()
	} else if _, err := uuid.Parse(idempotencyKey); err != nil {
		// Hark strictly validates that idempotencyKey is a UUID; derive a deterministic UUIDv5.
		idempotencyKey = uuid.NewSHA1(uuid.NameSpaceOID, []byte(idempotencyKey)).String()
	}
	body := map[string]any{
		"timezone":          c.timezone,
		"conversationId":    convID,
		"message":           message,
		"idempotencyKey":    idempotencyKey,
		"responseMessageId": uuid.NewString(),
	}
	if strings.TrimSpace(userID) != "" {
		body["expectedUserId"] = userID
	}
	if len(attachments) > 0 {
		body["attachments"] = attachments
	}
	q := url.Values{"cid": {convID}}
	raw, err := c.doJSON(ctx, http.MethodPost, "/messages/send", q, body, nil)
	if err != nil {
		return "", err
	}
	m, _ := raw.(map[string]any)
	if m != nil {
		if okVal, exists := m["success"]; exists && !asBool(okVal) {
			return "", fmt.Errorf("hark rejected message: %v", m)
		}
		if msgID := asString(m["messageId"]); msgID != "" {
			return msgID, nil
		}
		if msgID := asString(m["id"]); msgID != "" {
			return msgID, nil
		}
	}
	return idempotencyKey, nil
}

func (c *Client) GetHistory(ctx context.Context, convID string) ([]Message, error) {
	q := url.Values{
		"conversationId": {convID},
		"v":              {"2"},
	}
	raw, err := c.doJSON(ctx, http.MethodGet, "/messages/history", q, nil, nil)
	if err != nil {
		return nil, err
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, nil
	}
	return ParseHistoryMessages(m), nil
}

// ParseHistoryMessages normalizes both shape="records" (messages map + log array) and legacy list payloads.
func ParseHistoryMessages(payload map[string]any) []Message {
	byID := map[string]map[string]any{}
	var fallbackList []map[string]any

	rawMsgs := payload["messages"]
	if rawMsgs == nil {
		rawMsgs = payload["data"]
	}
	switch v := rawMsgs.(type) {
	case map[string]any:
		for k, item := range v {
			if rec, ok := item.(map[string]any); ok {
				if asString(rec["id"]) == "" {
					rec["id"] = k
				}
				byID[k] = rec
			}
		}
	case []any:
		for _, item := range v {
			if rec, ok := item.(map[string]any); ok {
				fallbackList = append(fallbackList, rec)
				if id := asString(rec["id"]); id != "" {
					byID[id] = rec
				}
			}
		}
	}

	ordered := make([]Message, 0, len(byID))
	seen := map[string]bool{}

	if logArr, ok := payload["log"].([]any); ok && len(logArr) > 0 {
		for _, entry := range logArr {
			em, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			mid := asString(em["id"])
			if mid == "" || seen[mid] {
				continue
			}
			if rec, ok := byID[mid]; ok {
				ordered = append(ordered, parseMessage(rec))
				seen[mid] = true
			}
		}
	}
	if len(fallbackList) > 0 {
		for _, rec := range fallbackList {
			mid := asString(rec["id"])
			if mid != "" && seen[mid] {
				continue
			}
			ordered = append(ordered, parseMessage(rec))
			if mid != "" {
				seen[mid] = true
			}
		}
	}
	if len(byID) > len(ordered) {
		var extra []Message
		for mid, rec := range byID {
			if !seen[mid] {
				extra = append(extra, parseMessage(rec))
				seen[mid] = true
			}
		}
		sort.SliceStable(extra, func(i, j int) bool {
			return extra[i].Timestamp < extra[j].Timestamp
		})
		ordered = append(ordered, extra...)
	}
	return ordered
}

func parseMessage(m map[string]any) Message {
	msg := Message{
		ID:                   asString(m["id"]),
		Role:                 strings.ToLower(asString(m["role"])),
		Source:               strings.ToLower(asString(m["source"])),
		Kind:                 strings.ToLower(asString(m["kind"])),
		TriggeredByMessageID: asString(m["triggeredByMessageId"]),
		JobStatus:            strings.ToLower(asString(m["jobStatus"])),
		IsStreaming:          asBool(m["isStreaming"]),
		Timestamp:            asInt64(m["timestamp"]),
	}
	if msg.Timestamp == 0 {
		msg.Timestamp = asInt64(m["createdAt"])
	}
	for _, key := range []string{"content", "text", "message", "body", "rendered"} {
		if v, ok := m[key]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				msg.Content = s
				break
			}
			if sub, ok := v.(map[string]any); ok {
				if inner := asString(sub["text"]); inner != "" {
					msg.Content = inner
					break
				}
				if inner := asString(sub["value"]); inner != "" {
					msg.Content = inner
					break
				}
			}
		}
	}

	if reqObj, ok := m["userInputRequest"]; ok && reqObj != nil {
		msg.HasUserInputRequest = true
		if rm, ok := reqObj.(map[string]any); ok {
			for _, k := range []string{"question", "prompt", "message", "title", "text"} {
				if s := strings.TrimSpace(asString(rm[k])); s != "" {
					msg.UserInputPrompt = s
					break
				}
			}
		} else if s, ok := reqObj.(string); ok {
			msg.UserInputPrompt = strings.TrimSpace(s)
		}
	}
	if resObj, ok := m["userInputResolution"]; ok && resObj != nil {
		msg.HasUserInputResolved = true
	}

	if rawAtts, ok := m["attachments"].([]any); ok {
		for _, item := range rawAtts {
			am, ok := item.(map[string]any)
			if !ok {
				continue
			}
			msg.Attachments = append(msg.Attachments, Attachment{
				ID:           asString(am["id"]),
				AttachmentID: asString(am["attachment_id"]),
				Name:         asString(am["name"]),
				MediaType:    firstNonEmpty(asString(am["mediaType"]), asString(am["media_type"]), "application/octet-stream"),
				Size:         asInt64(am["size"]),
				DownloadURL:  firstNonEmpty(asString(am["downloadUrl"]), asString(am["download_url"])),
				Path:         asString(am["path"]),
				S3Key:        asString(am["s3_key"]),
				Kind:         asString(am["kind"]),
			})
		}
	}
	if rawTCs, ok := m["toolCalls"].([]any); ok {
		for _, item := range rawTCs {
			tm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			msg.ToolCalls = append(msg.ToolCalls, ToolCall{
				DispatchID: asString(tm["dispatchId"]),
				ToolName:   asString(tm["toolName"]),
				Status:     strings.ToLower(asString(tm["status"])),
			})
		}
	}
	return msg
}

// EvaluateReply inspects history messages triggered by userMessageID and determines
// whether the assistant is still running, asking for clarification, or finished.
func EvaluateReply(history []Message, userMessageID string) ReplyEvaluation {
	var replies []Message
	for _, msg := range history {
		if msg.Role == "assistant" && msg.TriggeredByMessageID == userMessageID {
			replies = append(replies, msg)
		}
	}
	// Fallback: if Hark didn't populate triggeredByMessageId, collect assistant messages after userMessageID.
	if len(replies) == 0 && userMessageID != "" {
		foundUser := false
		for _, msg := range history {
			if msg.ID == userMessageID {
				foundUser = true
				continue
			}
			if foundUser && msg.Role == "assistant" {
				replies = append(replies, msg)
			}
		}
	}

	eval := ReplyEvaluation{}
	if len(replies) == 0 {
		eval.Running = true
		return eval
	}

	activeStates := map[string]bool{
		"queued": true, "pending": true, "running": true,
		"processing": true, "in_progress": true, "streaming": true,
	}
	completeStates := map[string]bool{
		"completed": true, "failed": true, "cancelled": true, "interrupted": true,
	}

	var textParts []string
	seenText := map[string]bool{}
	seenAtt := map[string]bool{}
	var sigBuilder strings.Builder

	anyActive := false
	anyTerminal := false

	for _, m := range replies {
		eval.LastAssistantID = m.ID
		fmt.Fprintf(&sigBuilder, "%s|%v|%s|%d|%d;", m.ID, m.IsStreaming, m.JobStatus, len(m.Content), len(m.Attachments))

		if m.IsStreaming || activeStates[m.JobStatus] {
			anyActive = true
		}
		for _, tc := range m.ToolCalls {
			if activeStates[tc.Status] {
				anyActive = true
			}
		}
		if (m.HasUserInputRequest && !m.HasUserInputResolved) || m.Kind == "question" {
			eval.NeedsClarification = true
			if m.UserInputPrompt != "" {
				eval.ClarificationQuestion = m.UserInputPrompt
			} else if strings.TrimSpace(m.Content) != "" {
				eval.ClarificationQuestion = strings.TrimSpace(m.Content)
			} else {
				eval.ClarificationQuestion = "Worker requested clarification."
			}
		}

		if m.Source != "web" && m.Source != "onboarding" {
			txt := strings.TrimSpace(m.Content)
			if txt != "" && !seenText[txt] {
				seenText[txt] = true
				textParts = append(textParts, txt)
			}
			for _, a := range m.Attachments {
				k := firstNonEmpty(a.ID, a.DownloadURL, a.Name)
				if k != "" && !seenAtt[k] {
					seenAtt[k] = true
					eval.Attachments = append(eval.Attachments, a)
				}
			}
			if txt != "" || len(m.Attachments) > 0 {
				anyTerminal = true
			}
		}
		if completeStates[m.JobStatus] {
			anyTerminal = true
		}
	}

	eval.Text = strings.Join(textParts, "\n\n")
	eval.Signature = sigBuilder.String()

	if eval.NeedsClarification && !anyActive {
		eval.Running = false
		return eval
	}
	if anyActive {
		eval.Running = true
		return eval
	}
	if anyTerminal {
		eval.Terminal = true
		eval.Running = false
		return eval
	}
	eval.Running = true
	return eval
}

// =========================================================================
// Attachments (Presign Upload & Download)
// =========================================================================

func (c *Client) UploadAttachment(ctx context.Context, convID, filename, mediaType string, content []byte) (map[string]any, error) {
	if filename == "" {
		filename = "attachment"
	}
	if mediaType == "" {
		mediaType = "application/octet-stream"
	}
	if idx := strings.IndexByte(mediaType, ';'); idx > 0 {
		mediaType = strings.TrimSpace(mediaType[:idx])
	}
	rawPre, err := c.doJSON(ctx, http.MethodPost, "/files/upload/"+url.PathEscape(convID)+"/presign", nil, map[string]any{
		"filename":     path.Base(filename),
		"content_type": mediaType,
		"size":         len(content),
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("presign upload: %w", err)
	}
	pre, ok := rawPre.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("invalid presign response")
	}
	uploadURL := asString(pre["upload_url"])
	attID := asString(pre["attachment_id"])
	s3Key := asString(pre["s3_key"])
	filePath := asString(pre["path"])
	if uploadURL == "" || attID == "" || s3Key == "" || filePath == "" {
		return nil, fmt.Errorf("incomplete presign metadata from hark")
	}

	putReq, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, bytes.NewReader(content))
	if err != nil {
		return nil, err
	}
	ct := firstNonEmpty(asString(pre["content_type"]), mediaType)
	putReq.Header.Set("Content-Type", ct)
	putResp, err := c.httpClient.Do(putReq)
	if err != nil {
		return nil, fmt.Errorf("put presigned attachment: %w", err)
	}
	defer putResp.Body.Close()
	if putResp.StatusCode >= 400 {
		return nil, fmt.Errorf("put presigned attachment HTTP %d", putResp.StatusCode)
	}

	rawFin, err := c.doJSON(ctx, http.MethodPost, "/files/"+url.PathEscape(convID)+"/"+url.PathEscape(attID)+"/finalize", nil, map[string]any{
		"s3_key": s3Key,
		"path":   filePath,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("finalize upload: %w", err)
	}
	fin, _ := rawFin.(map[string]any)
	return map[string]any{
		"attachment_id": firstNonEmpty(asString(fin["attachment_id"]), attID),
		"name":          firstNonEmpty(asString(fin["name"]), path.Base(filename)),
		"media_type":    firstNonEmpty(asString(fin["media_type"]), mediaType),
		"size":          len(content),
		"path":          firstNonEmpty(asString(fin["path"]), filePath),
		"s3_key":        firstNonEmpty(asString(fin["s3_key"]), s3Key),
		"kind":          "file",
	}, nil
}

func (c *Client) DownloadAttachment(ctx context.Context, downloadURL string, maxBytes int64) ([]byte, string, error) {
	if maxBytes <= 0 {
		maxBytes = 50 * 1024 * 1024
	}
	target := downloadURL
	if strings.HasPrefix(downloadURL, "/") {
		target = c.baseURL + downloadURL
	}
	baseParsed, _ := url.Parse(c.baseURL)
	targetParsed, err := url.Parse(target)
	if err != nil {
		return nil, "", err
	}
	sameHost := baseParsed != nil && strings.EqualFold(targetParsed.Hostname(), baseParsed.Hostname())

	// Follow redirects for S3 presigned URLs, but strip Hark cookies when leaving Hark's host.
	dlClient := &http.Client{
		Timeout: 90 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("too many redirects")
			}
			if baseParsed != nil && !strings.EqualFold(req.URL.Hostname(), baseParsed.Hostname()) {
				req.Header.Del("Cookie")
				req.Header.Del("Referer")
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	if sameHost {
		req.Header.Set("Referer", c.baseURL+"/")
		if ch := c.cookieHeader(); ch != "" {
			req.Header.Set("Cookie", ch)
		}
	}
	resp, err := dlClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return nil, "", ErrAuth
	}
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("download attachment HTTP %d", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if parsed, _, err := mime.ParseMediaType(ct); err == nil && parsed != "" {
		ct = parsed
	}
	if ct == "text/html" && resp.Request != nil && resp.Request.URL != nil {
		p := strings.ToLower(resp.Request.URL.Path)
		if strings.Contains(p, "/login") || strings.Contains(p, "/auth") {
			return nil, "", ErrAuth
		}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > maxBytes {
		return nil, "", fmt.Errorf("attachment exceeds max size limit")
	}
	return data, ct, nil
}

// =========================================================================
// JSON Type Coercion Helpers
// =========================================================================

func asString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case fmt.Stringer:
		return x.String()
	default:
		return ""
	}
}

func asBool(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

func asInt64(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case int64:
		return x
	case int:
		return int64(x)
	case json.Number:
		n, _ := x.Int64()
		return n
	default:
		return 0
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
