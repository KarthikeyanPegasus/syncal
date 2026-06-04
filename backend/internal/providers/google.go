package providers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	GoogleCalendarBaseURL = "https://www.googleapis.com/calendar/v3"
	GoogleMaxResults      = 250
	GoogleWatchTTL        = 604800 // 7 days in seconds
)

// GoogleClient implements the Google Calendar API client.
type GoogleClient struct {
	httpClient  *HTTPClient
	accessToken string
}

// NewGoogleClient creates a new Google Calendar API client.
// 403 responses are NOT retried at the HTTP level — the body must be read
// to distinguish rate-limit 403s (userRateLimitExceeded) from abuse 403s.
// Retrying abuse responses immediately deepens Google's cooldown and risks
// exceeding the Cadence heartbeat timeout. Both cases are returned as typed
// sentinels and handled by isProviderRateLimited → Cadence-level backoff.
func NewGoogleClient(accessToken string) *GoogleClient {
	return &GoogleClient{
		httpClient:  NewHTTPClient(30 * time.Second),
		accessToken: accessToken,
	}
}

// SetAccessToken updates the access token (used after refresh).
func (c *GoogleClient) SetAccessToken(token string) {
	c.accessToken = token
}

// GoogleEvent represents a Google Calendar event in API responses.
type GoogleEvent struct {
	ID          string `json:"id,omitempty"`
	Status      string `json:"status,omitempty"`
	Summary     string `json:"summary,omitempty"`
	Description string `json:"description,omitempty"`
	Location    string `json:"location,omitempty"`
	Start       struct {
		DateTime string `json:"dateTime,omitempty"`
		TimeZone string `json:"timeZone,omitempty"`
		Date     string `json:"date,omitempty"`
	} `json:"start"`
	End struct {
		DateTime string `json:"dateTime,omitempty"`
		TimeZone string `json:"timeZone,omitempty"`
		Date     string `json:"date,omitempty"`
	} `json:"end"`
	Recurrence       []string `json:"recurrence,omitempty"`
	RecurringEventID string   `json:"recurringEventId,omitempty"`
	OriginalStartTime struct {
		DateTime string `json:"dateTime,omitempty"`
		Date     string `json:"date,omitempty"`
		TimeZone string `json:"timeZone,omitempty"`
	} `json:"originalStartTime,omitempty"`
	ETag         string `json:"etag,omitempty"`
	Transparency string `json:"transparency,omitempty"`
	Visibility   string `json:"visibility,omitempty"`
	HangoutLink  string `json:"hangoutLink,omitempty"`
	Attendees    []struct {
		Email          string `json:"email"`
		DisplayName    string `json:"displayName,omitempty"`
		ResponseStatus string `json:"responseStatus"`
		Organizer      bool   `json:"organizer,omitempty"`
	} `json:"attendees,omitempty"`
	ConferenceData *struct {
		EntryPoints []struct {
			EntryPointType string `json:"entryPointType"`
			URI            string `json:"uri"`
		} `json:"entryPoints,omitempty"`
	} `json:"conferenceData,omitempty"`
	ColorID string `json:"colorId,omitempty"`
}

// GoogleEventListResponse represents the response from the events.list API.
type GoogleEventListResponse struct {
	NextPageToken string        `json:"nextPageToken,omitempty"`
	NextSyncToken string        `json:"nextSyncToken,omitempty"`
	Items         []GoogleEvent `json:"items,omitempty"`
}

// GoogleWatchResponse represents the response from the events.watch API.
type GoogleWatchResponse struct {
	ID         string `json:"id"`
	ResourceID string `json:"resourceId"`
	Expiration string `json:"expiration"`
}

// ListEventsTimeRange fetches events within [timeMin, timeMax] (RFC3339).
// singleEvents=true expands recurring events into individual instances.
func (c *GoogleClient) ListEventsTimeRange(ctx context.Context, calendarID, timeMin, timeMax string) (*GoogleEventListResponse, error) {
	u := fmt.Sprintf("%s/calendars/%s/events", GoogleCalendarBaseURL, url.PathEscape(calendarID))

	q := url.Values{}
	q.Set("maxResults", fmt.Sprintf("%d", GoogleMaxResults))
	q.Set("singleEvents", "true")
	q.Set("orderBy", "startTime")
	if timeMin != "" {
		q.Set("timeMin", timeMin)
	}
	if timeMax != "" {
		q.Set("timeMax", timeMax)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u+"?"+q.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("google: failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("google: API error [%d]: %s", resp.StatusCode, string(body))
	}

	var result GoogleEventListResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("google: failed to decode response: %w", err)
	}
	return &result, nil
}

// GetEvent fetches a single event by its provider event ID.
func (c *GoogleClient) GetEvent(ctx context.Context, calendarID, eventID string) (*GoogleEvent, error) {
	u := fmt.Sprintf("%s/calendars/%s/events/%s", GoogleCalendarBaseURL, url.PathEscape(calendarID), url.PathEscape(eventID))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("google: failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("google: event not found")
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("google: API error [%d]: %s", resp.StatusCode, string(body))
	}

	var event GoogleEvent
	if err := json.NewDecoder(resp.Body).Decode(&event); err != nil {
		return nil, fmt.Errorf("google: failed to decode response: %w", err)
	}
	return &event, nil
}

// UpdateEvent replaces an existing event (full PUT).
func (c *GoogleClient) UpdateEvent(ctx context.Context, calendarID, eventID string, event *GoogleEvent) (*GoogleEvent, error) {
	u := fmt.Sprintf("%s/calendars/%s/events/%s", GoogleCalendarBaseURL, url.PathEscape(calendarID), url.PathEscape(eventID))

	payloadBytes, err := json.Marshal(event)
	if err != nil {
		return nil, fmt.Errorf("google: failed to marshal event: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(payloadBytes))
	if err != nil {
		return nil, fmt.Errorf("google: failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("google: API error [%d]: %s", resp.StatusCode, string(body))
	}

	var updated GoogleEvent
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		return nil, fmt.Errorf("google: failed to decode response: %w", err)
	}
	return &updated, nil
}

// DeleteEvent removes an event from Google Calendar.
func (c *GoogleClient) DeleteEvent(ctx context.Context, calendarID, eventID string) error {
	u := fmt.Sprintf("%s/calendars/%s/events/%s", GoogleCalendarBaseURL, url.PathEscape(calendarID), url.PathEscape(eventID))

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, nil)
	if err != nil {
		return fmt.Errorf("google: failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("google: request failed: %w", err)
	}
	defer resp.Body.Close()

	// 404 means the event is already gone from the provider, which is the
	// desired end state for a delete — treat it as success so the worker
	// does not retry indefinitely (idempotent delete).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("google: API error [%d]: %s", resp.StatusCode, string(body))
	}
	return nil
}

// CreateEvent pushes a new event to Google Calendar.
func (c *GoogleClient) CreateEvent(ctx context.Context, calendarID string, event *GoogleEvent) (*GoogleEvent, error) {
	u := fmt.Sprintf("%s/calendars/%s/events", GoogleCalendarBaseURL, url.PathEscape(calendarID))

	payloadBytes, err := json.Marshal(event)
	if err != nil {
		return nil, fmt.Errorf("google: failed to marshal event: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payloadBytes))
	if err != nil {
		return nil, fmt.Errorf("google: failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		log.Printf("google: CreateEvent [%d] calendarID=%s requestBody=%s", resp.StatusCode, calendarID, string(payloadBytes))
		return nil, fmt.Errorf("google: API error [%d]: %s", resp.StatusCode, string(body))
	}

	var createdEvent GoogleEvent
	if err := json.NewDecoder(resp.Body).Decode(&createdEvent); err != nil {
		return nil, fmt.Errorf("google: failed to decode response: %w", err)
	}

	return &createdEvent, nil
}

// ListEvents fetches events for a calendar, supporting sync tokens for incremental sync.
// timeMin and timeMax are RFC3339 timestamps applied only on the initial full sync (no
// syncToken). They are ignored when syncToken is set — the token already scopes the
// response to changes since the last sync, regardless of event start time.
func (c *GoogleClient) ListEvents(ctx context.Context, calendarID string, syncToken string, pageToken string, timeMin, timeMax string) (*GoogleEventListResponse, error) {
	u := fmt.Sprintf("%s/calendars/%s/events", GoogleCalendarBaseURL, url.PathEscape(calendarID))

	q := url.Values{}
	q.Set("maxResults", fmt.Sprintf("%d", GoogleMaxResults))
	// singleEvents=true expands recurring events into individual instances, consistent
	// with how ListEventsTimeRange works. orderBy=startTime is only valid alongside
	// singleEvents=true and must be omitted when a syncToken or pageToken is present.
	q.Set("singleEvents", "true")

	// pageToken takes priority: when paginating through a multi-page result
	// (whether incremental or full), subsequent pages must use the pageToken
	// returned by the previous page — NOT the original syncToken. Sending the
	// syncToken again would restart the incremental diff from the beginning.
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	} else if syncToken != "" {
		q.Set("syncToken", syncToken)
	} else {
		q.Set("orderBy", "startTime")
		if timeMin != "" {
			q.Set("timeMin", timeMin)
		}
		if timeMax != "" {
			q.Set("timeMax", timeMax)
		}
	}

	reqURL := u + "?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("google: failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google: request failed: %w", err)
	}
	defer resp.Body.Close()

	// Handle 410 Gone (sync token expired — must do full resync)
	if resp.StatusCode == http.StatusGone {
		return nil, fmt.Errorf("google: sync token expired (410 Gone)")
	}

	// Handle 400 Invalid page token — page tokens are short-lived and tied to
	// the original query context. Return a typed sentinel so the caller can
	// reset state and retry from scratch rather than writing to DLQ.
	if resp.StatusCode == http.StatusBadRequest {
		body, _ := io.ReadAll(resp.Body)
		if strings.Contains(string(body), "Invalid page token value") {
			return nil, fmt.Errorf("google: invalid page token")
		}
		return nil, fmt.Errorf("google: API error [400]: %s", string(body))
	}

	// Handle 403 — two distinct cases require different treatment:
	//   - userRateLimitExceeded / rateLimitExceeded / quota: transient, HTTP
	//     client already retried with backoff; propagate as-is so the activity
	//     layer recognises it as rate-limited and lets Cadence back off.
	//   - abuse: Google is signalling policy abuse. Retrying immediately (which
	//     the HTTP client would do for any 403) deepens the cooldown. Return a
	//     dedicated sentinel immediately so the HTTP retry loop is bypassed and
	//     Cadence handles the backoff at the workflow level.
	if resp.StatusCode == http.StatusForbidden {
		body, _ := io.ReadAll(resp.Body)
		bodyStr := string(body)
		if strings.Contains(bodyStr, `"abuse"`) {
			return nil, fmt.Errorf("google: abuse detected (403) — backing off: %s", bodyStr)
		}
		return nil, fmt.Errorf("google: API error [403]: %s", bodyStr)
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		retryAfter := resp.Header.Get("Retry-After")
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("google: API error [429] retry-after=%s: %s", retryAfter, string(body))
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("google: API error [%d]: %s", resp.StatusCode, string(body))
	}

	var result GoogleEventListResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("google: failed to decode response: %w", err)
	}

	return &result, nil
}

// WatchCalendar registers a webhook notification channel for a calendar.
// channelToken is echoed back by Google in X-Goog-Channel-Token on every notification
// so the ingress can verify the request is genuine. Pass a non-empty string to
// enable HMAC verification; pass "" to skip (not recommended for production).
func (c *GoogleClient) WatchCalendar(ctx context.Context, calendarID string, channelID string, webhookURL string, channelToken string) (*GoogleWatchResponse, error) {
	u := fmt.Sprintf("%s/calendars/%s/events/watch", GoogleCalendarBaseURL, url.PathEscape(calendarID))

	payload := map[string]interface{}{
		"id":      channelID,
		"type":    "web_hook",
		"address": webhookURL,
		"params": map[string]string{
			"ttl": fmt.Sprintf("%d", GoogleWatchTTL),
		},
	}
	if channelToken != "" {
		payload["token"] = channelToken
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("google: failed to marshal watch payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payloadBytes))
	if err != nil {
		return nil, fmt.Errorf("google: failed to create watch request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google: watch request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("google: watch API error [%d]: %s", resp.StatusCode, string(respBody))
	}

	var watchResp GoogleWatchResponse
	if err := json.NewDecoder(resp.Body).Decode(&watchResp); err != nil {
		return nil, fmt.Errorf("google: failed to decode watch response: %w", err)
	}

	return &watchResp, nil
}

// StopWatchChannel stops a webhook notification channel.
func (c *GoogleClient) StopWatchChannel(ctx context.Context, channelID string, resourceID string) error {
	u := GoogleCalendarBaseURL + "/channels/stop"

	payload := map[string]string{
		"id":         channelID,
		"resourceId": resourceID,
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("google: failed to marshal stop payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payloadBytes))
	if err != nil {
		return fmt.Errorf("google: failed to create stop request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("google: stop request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		// Channel already expired or stopped — treat as success.
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("google: stop API error [%d]: %s", resp.StatusCode, string(respBody))
	}

	return nil
}

// GoogleUserInfo represents the user profile from the Google userinfo endpoint.
type GoogleUserInfo struct {
	Email string `json:"email"`
	Name  string `json:"name"`
	ID    string `json:"id"`
}

// GoogleCalendarEntry represents one entry from the calendarList resource.
type GoogleCalendarEntry struct {
	ID          string `json:"id"`
	Summary     string `json:"summary"`
	Description string `json:"description,omitempty"`
	Primary     bool   `json:"primary,omitempty"`
	AccessRole  string `json:"accessRole"` // owner | writer | reader | freeBusyReader
}

// ListCalendars returns all calendars the authenticated user can access.
func (c *GoogleClient) ListCalendars(ctx context.Context) ([]GoogleCalendarEntry, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		GoogleCalendarBaseURL+"/users/me/calendarList?maxResults=250", nil)
	if err != nil {
		return nil, fmt.Errorf("google: listCalendars request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google: listCalendars: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("google: listCalendars [%d]: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Items []GoogleCalendarEntry `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("google: listCalendars decode: %w", err)
	}
	return result.Items, nil
}

// GetUserInfo fetches the authenticated user's profile from Google.
func GetGoogleUserInfo(ctx context.Context, accessToken string) (*GoogleUserInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.googleapis.com/oauth2/v1/userinfo", nil)
	if err != nil {
		return nil, fmt.Errorf("google: failed to create userinfo request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google: userinfo request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("google: userinfo error [%d]: %s", resp.StatusCode, string(body))
	}

	var info GoogleUserInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return nil, fmt.Errorf("google: failed to decode userinfo: %w", err)
	}
	return &info, nil
}

// RefreshTokenResponse represents the response from Google's OAuth token endpoints.
type RefreshTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ExpiresIn    int    `json:"expires_in"`
	TokenType    string `json:"token_type"`
	IDToken      string `json:"id_token,omitempty"` // present on code exchange when openid scope requested
}

// EmailFromIDToken extracts the email claim from the JWT id_token payload without
// verifying the signature (safe here — we just received the token from Google's token endpoint).
func EmailFromIDToken(idToken string) string {
	parts := strings.SplitN(idToken, ".", 3)
	if len(parts) != 3 {
		return ""
	}
	// JWT payload is base64url-encoded (no padding)
	payload := parts[1]
	// Add padding if needed
	switch len(payload) % 4 {
	case 2:
		payload += "=="
	case 3:
		payload += "="
	}
	decoded, err := base64.URLEncoding.DecodeString(payload)
	if err != nil {
		return ""
	}
	var claims struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal(decoded, &claims); err != nil {
		return ""
	}
	return claims.Email
}

// ExchangeGoogleOAuthCode exchanges an authorization code for an access token and refresh token.
func ExchangeGoogleOAuthCode(ctx context.Context, clientID, clientSecret, code, redirectURI string) (*RefreshTokenResponse, error) {
	u := "https://oauth2.googleapis.com/token"

	data := url.Values{}
	data.Set("client_id", clientID)
	data.Set("client_secret", clientSecret)
	data.Set("code", code)
	data.Set("redirect_uri", redirectURI)
	data.Set("grant_type", "authorization_code")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewBufferString(data.Encode()))
	if err != nil {
		return nil, fmt.Errorf("google: failed to create token exchange request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google: token exchange request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("google: token exchange error [%d]: %s", resp.StatusCode, string(body))
	}

	var result RefreshTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("google: failed to decode token exchange response: %w", err)
	}

	return &result, nil
}

// RefreshAccessToken refreshes the Google OAuth access token using a refresh token.
func RefreshGoogleAccessToken(ctx context.Context, clientID, clientSecret, refreshToken string) (*RefreshTokenResponse, error) {
	u := "https://oauth2.googleapis.com/token"

	data := url.Values{}
	data.Set("client_id", clientID)
	data.Set("client_secret", clientSecret)
	data.Set("refresh_token", refreshToken)
	data.Set("grant_type", "refresh_token")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewBufferString(data.Encode()))
	if err != nil {
		return nil, fmt.Errorf("google: failed to create token refresh request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google: token refresh request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("google: token refresh error [%d]: %s", resp.StatusCode, string(body))
	}

	var result RefreshTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("google: failed to decode token refresh response: %w", err)
	}
	if result.AccessToken == "" {
		return nil, fmt.Errorf("google: token refresh succeeded but response contained no access_token — " +
			"verify GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET are set correctly and the Google Calendar API " +
			"is enabled in your Google Cloud project (console.cloud.google.com → APIs & Services → Library)")
	}

	return &result, nil
}
