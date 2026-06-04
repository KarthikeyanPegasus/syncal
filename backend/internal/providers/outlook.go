package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const (
	OutlookGraphBaseURL = "https://graph.microsoft.com/v1.0"
	OutlookMaxResults   = 250
)

// OutlookClient implements the Microsoft Graph API client for calendars.
type OutlookClient struct {
	httpClient  *HTTPClient
	accessToken string
}

// NewOutlookClient creates a new Microsoft Graph API client.
func NewOutlookClient(accessToken string) *OutlookClient {
	return &OutlookClient{
		httpClient:  NewHTTPClient(30 * time.Second),
		accessToken: accessToken,
	}
}

// SetAccessToken updates the access token.
func (c *OutlookClient) SetAccessToken(token string) {
	c.accessToken = token
}

// OutlookEvent represents a calendar event in Microsoft Graph.
type OutlookEvent struct {
	ID          string `json:"id"`
	Subject     string `json:"subject,omitempty"`
	BodyPreview string `json:"bodyPreview,omitempty"`
	// Body contains the full event body (fetched with $select=body). OUTLOOK-2 FIX.
	Body struct {
		ContentType string `json:"contentType,omitempty"` // text|html
		Content     string `json:"content,omitempty"`
	} `json:"body,omitempty"`
	Location struct {
		DisplayName string `json:"displayName,omitempty"`
	} `json:"location,omitempty"`
	Start struct {
		DateTime string `json:"dateTime"`
		TimeZone string `json:"timeZone"`
	} `json:"start"`
	End struct {
		DateTime string `json:"dateTime"`
		TimeZone string `json:"timeZone"`
	} `json:"end"`
	Recurrence     *OutlookRecurrence `json:"recurrence,omitempty"`
	Type           string             `json:"type,omitempty"`
	ICalUId        string             `json:"iCalUId,omitempty"`
	SeriesMasterID *string            `json:"seriesMasterId,omitempty"`
	IsCancelled    bool               `json:"isCancelled,omitempty"`
	IsAllDay       bool               `json:"isAllDay,omitempty"`
	ShowAs         string             `json:"showAs,omitempty"`
	Sensitivity    string             `json:"sensitivity,omitempty"` // normal|personal|private|confidential
	ChangeKey      string             `json:"changeKey,omitempty"`
	Attendees      []OutlookAttendee  `json:"attendees,omitempty"`
	Organizer      struct {
		EmailAddress struct {
			Name    string `json:"name,omitempty"`
			Address string `json:"address,omitempty"`
		} `json:"emailAddress,omitempty"`
	} `json:"organizer,omitempty"`
	OnlineMeeting *struct {
		JoinURL string `json:"joinUrl,omitempty"`
	} `json:"onlineMeeting,omitempty"`
	Categories     []string        `json:"categories,omitempty"`
	ODataContext   string          `json:"@odata.context,omitempty"`
	ODataDeltaLink string          `json:"@odata.deltaLink,omitempty"`
	ODataNextLink  string          `json:"@odata.nextLink,omitempty"`
	ODataRemoved   *OutlookRemoved `json:"@removed,omitempty"`
}

// OutlookRecurrence represents a recurring event pattern.
type OutlookRecurrence struct {
	Pattern struct {
		Type       string   `json:"type"`
		Interval   int      `json:"interval"`
		DaysOfWeek []string `json:"daysOfWeek,omitempty"`
		Index      string   `json:"index,omitempty"`
	} `json:"pattern"`
	Range struct {
		Type                string `json:"type"`
		StartDate           string `json:"startDate"`
		EndDate             string `json:"endDate,omitempty"`
		NumberOfOccurrences int    `json:"numberOfOccurrences,omitempty"`
	} `json:"range"`
}

// OutlookAttendee represents an event attendee.
type OutlookAttendee struct {
	EmailAddress struct {
		Name    string `json:"name,omitempty"`
		Address string `json:"address"`
	} `json:"emailAddress"`
	Status struct {
		Response string `json:"response"`
	} `json:"status"`
	Type string `json:"type"`
}

// OutlookRemoved indicates a deleted event in delta results.
type OutlookRemoved struct {
	Reason string `json:"reason"`
}

// OutlookEventListResponse represents a paginated response from Microsoft Graph.
type OutlookEventListResponse struct {
	ODataContext   string         `json:"@odata.context,omitempty"`
	ODataNextLink  string         `json:"@odata.nextLink,omitempty"`
	ODataDeltaLink string         `json:"@odata.deltaLink,omitempty"`
	Value          []OutlookEvent `json:"value"`
}

// OutlookSubscription represents a webhook subscription.
type OutlookSubscription struct {
	ID                 string    `json:"id"`
	Resource           string    `json:"resource"`
	ChangeType         string    `json:"changeType"`
	ClientState        string    `json:"clientState"`
	NotificationURL    string    `json:"notificationUrl"`
	ExpirationDateTime time.Time `json:"expirationDateTime"`
}

// ListEventsTimeRange fetches events in [startDateTime, endDateTime] using the
// calendarView endpoint, which correctly expands recurring events.
func (c *OutlookClient) ListEventsTimeRange(ctx context.Context, userID, calendarID, startDateTime, endDateTime string) (*OutlookEventListResponse, error) {
	u := fmt.Sprintf("%s/users/%s/calendars/%s/calendarView?startDateTime=%s&endDateTime=%s&$top=250&$select=id,subject,bodyPreview,start,end,location,showAs,isCancelled,attendees,recurrence,changeKey",
		OutlookGraphBaseURL, url.PathEscape(userID), url.PathEscape(calendarID),
		url.QueryEscape(startDateTime), url.QueryEscape(endDateTime))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("outlook: failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("outlook: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("outlook: API error [%d]: %s", resp.StatusCode, string(body))
	}

	var result OutlookEventListResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("outlook: failed to decode response: %w", err)
	}
	return &result, nil
}

// ListEventsPage fetches a page of events from a raw @odata.nextLink URL.
func (c *OutlookClient) ListEventsPage(ctx context.Context, nextLink string) (*OutlookEventListResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, nextLink, nil)
	if err != nil {
		return nil, fmt.Errorf("outlook: failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("outlook: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("outlook: API error [%d]: %s", resp.StatusCode, string(body))
	}

	var result OutlookEventListResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("outlook: failed to decode response: %w", err)
	}
	return &result, nil
}

// GetEvent fetches a single event by its provider event ID.
func (c *OutlookClient) GetEvent(ctx context.Context, userID, calendarID, eventID string) (*OutlookEvent, error) {
	u := fmt.Sprintf("%s/users/%s/calendars/%s/events/%s",
		OutlookGraphBaseURL, url.PathEscape(userID), url.PathEscape(calendarID), url.PathEscape(eventID))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("outlook: failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("outlook: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("outlook: event not found")
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("outlook: API error [%d]: %s", resp.StatusCode, string(body))
	}

	var event OutlookEvent
	if err := json.NewDecoder(resp.Body).Decode(&event); err != nil {
		return nil, fmt.Errorf("outlook: failed to decode response: %w", err)
	}
	return &event, nil
}

// UpdateEvent patches an existing event on Microsoft Graph.
func (c *OutlookClient) UpdateEvent(ctx context.Context, userID, calendarID, eventID string, event *OutlookEvent) (*OutlookEvent, error) {
	u := fmt.Sprintf("%s/users/%s/calendars/%s/events/%s",
		OutlookGraphBaseURL, url.PathEscape(userID), url.PathEscape(calendarID), url.PathEscape(eventID))

	payloadBytes, err := json.Marshal(event)
	if err != nil {
		return nil, fmt.Errorf("outlook: failed to marshal event: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, u, bytes.NewReader(payloadBytes))
	if err != nil {
		return nil, fmt.Errorf("outlook: failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("outlook: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("outlook: API error [%d]: %s", resp.StatusCode, string(body))
	}

	var updated OutlookEvent
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		return nil, fmt.Errorf("outlook: failed to decode response: %w", err)
	}
	return &updated, nil
}

// DeleteEvent removes an event from Microsoft Graph.
func (c *OutlookClient) DeleteEvent(ctx context.Context, userID, calendarID, eventID string) error {
	u := fmt.Sprintf("%s/users/%s/calendars/%s/events/%s",
		OutlookGraphBaseURL, url.PathEscape(userID), url.PathEscape(calendarID), url.PathEscape(eventID))

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, nil)
	if err != nil {
		return fmt.Errorf("outlook: failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("outlook: request failed: %w", err)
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
		return fmt.Errorf("outlook: API error [%d]: %s", resp.StatusCode, string(body))
	}
	return nil
}

// CreateEvent pushes a new event to Microsoft Graph.
func (c *OutlookClient) CreateEvent(ctx context.Context, userID, calendarID string, event *OutlookEvent) (*OutlookEvent, error) {
	u := fmt.Sprintf("%s/users/%s/calendars/%s/events", OutlookGraphBaseURL, url.PathEscape(userID), url.PathEscape(calendarID))

	payloadBytes, err := json.Marshal(event)
	if err != nil {
		return nil, fmt.Errorf("outlook: failed to marshal event: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payloadBytes))
	if err != nil {
		return nil, fmt.Errorf("outlook: failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("outlook: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("outlook: API error [%d]: %s", resp.StatusCode, string(body))
	}

	var createdEvent OutlookEvent
	if err := json.NewDecoder(resp.Body).Decode(&createdEvent); err != nil {
		return nil, fmt.Errorf("outlook: failed to decode response: %w", err)
	}

	return &createdEvent, nil
}

// ListEventsDelta fetches events using delta query for incremental sync.
// timeMin and timeMax are RFC3339 timestamps applied only on the initial fetch (no
// deltaLink) via startDateTime/endDateTime query params. They are ignored when
// deltaLink is set — the delta token already scopes the response.
func (c *OutlookClient) ListEventsDelta(ctx context.Context, userID string, calendarID string, deltaLink string, timeMin, timeMax string) (*OutlookEventListResponse, error) {
	var u string
	if deltaLink != "" {
		u = deltaLink
	} else {
		// calendarView/delta is the Outlook equivalent of Google's singleEvents=true:
		// it expands recurring series into individual event instances rather than
		// returning series-master records. startDateTime/endDateTime are required on
		// the initial request (no deltaLink); they are already set below when provided.
		// Note: $top is not supported with delta (change-tracking) queries.
		// Page size must be expressed via the Prefer: odata.maxpagesize header instead.
		base := fmt.Sprintf("%s/users/%s/calendars/%s/calendarView/delta?$select=subject,body,bodyPreview,start,end,recurrence,type,iCalUId,seriesMasterId,isCancelled,isAllDay,showAs,sensitivity,changeKey,attendees,location,organizer,onlineMeeting",
			OutlookGraphBaseURL, url.PathEscape(userID), url.PathEscape(calendarID))
		if timeMin != "" {
			base += "&startDateTime=" + url.QueryEscape(timeMin)
		}
		if timeMax != "" {
			base += "&endDateTime=" + url.QueryEscape(timeMax)
		}
		u = base
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("outlook: failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Accept", "application/json")
	// Graph delta queries require page size via Prefer header, not $top query param.
	req.Header.Set("Prefer", fmt.Sprintf("odata.maxpagesize=%d", OutlookMaxResults))

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("outlook: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusBadRequest {
		body, _ := io.ReadAll(resp.Body)
		var apiErr struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &apiErr) == nil && apiErr.Error.Code == "ErrorInvalidDeltaToken" {
			return nil, fmt.Errorf("outlook: delta token expired (ErrorInvalidDeltaToken)")
		}
		return nil, fmt.Errorf("outlook: API error [%d]: %s", resp.StatusCode, string(body))
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		retryAfter := resp.Header.Get("Retry-After")
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("outlook: API error [429] retry-after=%s: %s", retryAfter, string(body))
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("outlook: API error [%d]: %s", resp.StatusCode, string(body))
	}

	var result OutlookEventListResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("outlook: failed to decode response: %w", err)
	}

	return &result, nil
}

// CreateSubscription creates a webhook subscription for calendar changes.
func (c *OutlookClient) CreateSubscription(ctx context.Context, userID string, calendarID string, notificationURL string, clientState string, expirationDateTime time.Time) (*OutlookSubscription, error) {
	u := OutlookGraphBaseURL + "/subscriptions"

	payload := map[string]interface{}{
		"changeType":         "created,updated,deleted",
		"notificationUrl":    notificationURL,
		"resource":           fmt.Sprintf("users/%s/calendars/%s/events", userID, calendarID),
		"expirationDateTime": expirationDateTime.Format(time.RFC3339),
		"clientState":        clientState,
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("outlook: failed to marshal subscription payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payloadBytes))
	if err != nil {
		return nil, fmt.Errorf("outlook: failed to create subscription request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("outlook: subscription request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		respBody, _ := io.ReadAll(resp.Body)
		// Parse the Graph error envelope so we can give a precise message for
		// the most common failure: Graph tried to validate the notification URL
		// and got a non-200 response (often because WEBHOOK_BASE_URL points to
		// localhost, which Microsoft cannot reach from their servers).
		var graphErr struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(respBody, &graphErr) == nil && graphErr.Error.Code == "ValidationError" {
			return nil, fmt.Errorf(
				"outlook: subscription validation failed — Microsoft could not reach the notification URL %q. "+
					"Ensure WEBHOOK_BASE_URL is set to a publicly accessible address (not localhost). "+
					"Graph error: %s",
				notificationURL, graphErr.Error.Message,
			)
		}
		return nil, fmt.Errorf("outlook: subscription API error [%d]: %s", resp.StatusCode, string(respBody))
	}

	var subscription OutlookSubscription
	if err := json.NewDecoder(resp.Body).Decode(&subscription); err != nil {
		return nil, fmt.Errorf("outlook: failed to decode subscription response: %w", err)
	}

	return &subscription, nil
}

// RenewSubscription renews a webhook subscription's expiration.
func (c *OutlookClient) RenewSubscription(ctx context.Context, subscriptionID string, newExpiration time.Time) error {
	u := fmt.Sprintf("%s/subscriptions/%s", OutlookGraphBaseURL, subscriptionID)

	payload := map[string]interface{}{
		"expirationDateTime": newExpiration.Format(time.RFC3339),
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("outlook: failed to marshal renewal payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, u, bytes.NewReader(payloadBytes))
	if err != nil {
		return fmt.Errorf("outlook: failed to create renewal request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("outlook: renewal request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("outlook: renewal API error [%d]: %s", resp.StatusCode, string(respBody))
	}

	return nil
}

// DeleteSubscription deletes a webhook subscription.
func (c *OutlookClient) DeleteSubscription(ctx context.Context, subscriptionID string) error {
	u := fmt.Sprintf("%s/subscriptions/%s", OutlookGraphBaseURL, subscriptionID)

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, nil)
	if err != nil {
		return fmt.Errorf("outlook: failed to create delete request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("outlook: delete request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		// Subscription already expired or deleted — treat as success.
		return nil
	}
	if resp.StatusCode == http.StatusServiceUnavailable {
		// Microsoft backend transiently unavailable for this mailbox. The subscription
		// will expire naturally (≤3 days); our side is already cleaned up.
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("outlook: delete API error [%d]: %s", resp.StatusCode, string(respBody))
	}

	return nil
}

// OutlookUserInfo represents the user profile from the Microsoft Graph /me endpoint.
type OutlookUserInfo struct {
	ID                string `json:"id"`
	DisplayName       string `json:"displayName"`
	Mail              string `json:"mail"`
	UserPrincipalName string `json:"userPrincipalName"`
}

// OutlookCalendarEntry represents one calendar from the Microsoft Graph /me/calendars list.
type OutlookCalendarEntry struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	CanEdit          bool   `json:"canEdit"`
	IsDefaultCalendar bool  `json:"isDefaultCalendar"`
}

// ListCalendars returns all calendars the authenticated user can access.
func (c *OutlookClient) ListCalendars(ctx context.Context) ([]OutlookCalendarEntry, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		OutlookGraphBaseURL+"/me/calendars?$select=id,name,canEdit,isDefaultCalendar&$top=100", nil)
	if err != nil {
		return nil, fmt.Errorf("outlook: listCalendars request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("outlook: listCalendars: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("outlook: listCalendars [%d]: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Value []OutlookCalendarEntry `json:"value"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("outlook: listCalendars decode: %w", err)
	}
	return result.Value, nil
}

// GetOutlookUserInfo fetches the authenticated user's profile from Microsoft Graph.
func GetOutlookUserInfo(ctx context.Context, accessToken string) (*OutlookUserInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, OutlookGraphBaseURL+"/me", nil)
	if err != nil {
		return nil, fmt.Errorf("outlook: failed to create userinfo request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("outlook: userinfo request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("outlook: userinfo error [%d]: %s", resp.StatusCode, string(body))
	}

	var info OutlookUserInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return nil, fmt.Errorf("outlook: failed to decode userinfo: %w", err)
	}
	return &info, nil
}

// OutlookTokenResponse represents the response from Microsoft's OAuth token endpoint.
type OutlookTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ExpiresIn    int    `json:"expires_in"`
	TokenType    string `json:"token_type"`
}

// ExchangeOutlookOAuthCode exchanges an authorization code for an access token and refresh token.
func ExchangeOutlookOAuthCode(ctx context.Context, clientID, clientSecret, code, redirectURI, tenantID string) (*OutlookTokenResponse, error) {
	if tenantID == "" {
		tenantID = "common"
	}

	u := fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/token", tenantID)

	data := url.Values{}
	data.Set("client_id", clientID)
	data.Set("client_secret", clientSecret)
	data.Set("code", code)
	data.Set("redirect_uri", redirectURI)
	data.Set("grant_type", "authorization_code")
	data.Set("scope", "openid profile offline_access User.Read Calendars.Read Calendars.ReadWrite")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewBufferString(data.Encode()))
	if err != nil {
		return nil, fmt.Errorf("outlook: failed to create token exchange request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("outlook: token exchange request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("outlook: token exchange error [%d]: %s", resp.StatusCode, string(body))
	}

	var result OutlookTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("outlook: failed to decode token exchange response: %w", err)
	}

	return &result, nil
}

// RefreshOutlookAccessToken refreshes an Outlook access token.
func RefreshOutlookAccessToken(ctx context.Context, clientID, clientSecret, refreshToken string, tenantID string) (*OutlookTokenResponse, error) {
	if tenantID == "" {
		tenantID = "common"
	}

	u := fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/token", tenantID)

	data := url.Values{}
	data.Set("client_id", clientID)
	data.Set("client_secret", clientSecret)
	data.Set("refresh_token", refreshToken)
	data.Set("grant_type", "refresh_token")
	// Refresh scope rules for Microsoft v2.0 token endpoint:
	//  - OIDC scopes (openid, profile) must NOT be included — they are only
	//    valid during the authorization code exchange and trigger AADSTS70011 here.
	//  - User.Read must NOT be included — it is only needed at account-connect
	//    time to read the email address.  Requesting it on refresh fails with
	//    AADSTS70011 if the original OAuth grant did not explicitly include it
	//    (e.g. accounts connected via third-party tools or older app versions).
	//  - Calendars.Read is omitted because Calendars.ReadWrite covers read access.
	//  - offline_access is required to receive a new refresh token in the response.
	data.Set("scope", "offline_access Calendars.ReadWrite")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewBufferString(data.Encode()))
	if err != nil {
		return nil, fmt.Errorf("outlook: failed to create token refresh request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("outlook: token refresh request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("outlook: token refresh error [%d]: %s", resp.StatusCode, string(body))
	}

	var result OutlookTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("outlook: failed to decode token refresh response: %w", err)
	}

	return &result, nil
}
