package mock

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"
)

// MockGoogleServer simulates the Google Calendar API for testing.
type MockGoogleServer struct {
	Server        *httptest.Server
	mu            sync.Mutex
	Events        []MockGoogleEvent
	SyncTokens    map[string]string // calendarID -> syncToken
	LastSyncToken string
	Count         int
	ShouldError   bool
	ErrorStatus   int
}

// MockGoogleEvent represents a test event.
type MockGoogleEvent struct {
	ID           string `json:"id"`
	Summary      string `json:"summary"`
	Status       string `json:"status"`
	Start        string `json:"start"`
	End          string `json:"end"`
	ETag         string `json:"etag"`
	Transparency string `json:"transparency"`
}

// NewMockGoogleServer creates and starts a mock Google Calendar API server.
func NewMockGoogleServer() *MockGoogleServer {
	m := &MockGoogleServer{
		SyncTokens: make(map[string]string),
		Events:     make([]MockGoogleEvent, 0),
	}

	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.Count++

		if m.ShouldError {
			w.WriteHeader(m.ErrorStatus)
			json.NewEncoder(w).Encode(map[string]string{"error": "mock_error"})
			return
		}

		// Parse the calendar ID from the URL: /calendar/v3/calendars/{calendarId}/events
		if r.URL.Path == "/calendar/v3/calendars/primary/events" || containsCalendar(r.URL.Path) {
			syncToken := r.URL.Query().Get("syncToken")
			pageToken := r.URL.Query().Get("pageToken")

			if syncToken == "expired_token" {
				w.WriteHeader(http.StatusGone)
				json.NewEncoder(w).Encode(map[string]string{"error": "Sync token expired"})
				return
			}

			response := map[string]interface{}{
				"items":         m.Events,
				"nextSyncToken": fmt.Sprintf("sync_token_%d", m.Count),
				"nextPageToken": "",
			}
			if pageToken != "" {
				response["nextPageToken"] = ""
			}

			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(response)
			return
		}

		// Watch request
		if strings.Contains(r.URL.Path, "/watch") {
			response := map[string]interface{}{
				"id":         "mock-channel-id",
				"resourceId": "mock-resource-id",
				"expiration": fmt.Sprintf("%d", time.Now().Add(7*24*time.Hour).UnixMilli()),
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(response)
			return
		}

		w.WriteHeader(http.StatusNotFound)
	}))

	return m
}

// Close stops the mock server.
func (m *MockGoogleServer) Close() {
	if m.Server != nil {
		m.Server.Close()
	}
}

// AddEvent adds an event to the mock server's event list.
func (m *MockGoogleServer) AddEvent(event MockGoogleEvent) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Events = append(m.Events, event)
}

// MockOutlookServer simulates Microsoft Graph API for testing.
type MockOutlookServer struct {
	Server          *httptest.Server
	mu              sync.Mutex
	Events          []MockOutlookEvent
	DeltaLink       string
	ShouldError     bool
	InvalidateToken bool
	Count           int
}

// MockOutlookEvent represents a test Outlook event.
type MockOutlookEvent struct {
	ID          string `json:"id"`
	Subject     string `json:"subject"`
	IsCancelled bool   `json:"isCancelled"`
	Start       struct {
		DateTime string `json:"dateTime"`
		TimeZone string `json:"timeZone"`
	} `json:"start"`
	End struct {
		DateTime string `json:"dateTime"`
		TimeZone string `json:"timeZone"`
	} `json:"end"`
}

// NewMockOutlookServer creates and starts a mock Microsoft Graph API server.
func NewMockOutlookServer() *MockOutlookServer {
	m := &MockOutlookServer{
		Events: make([]MockOutlookEvent, 0),
	}

	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.Count++

		if m.ShouldError {
			w.WriteHeader(http.StatusTooManyRequests)
			w.Header().Set("Retry-After", "5")
			return
		}

		// Delta query
		if strings.Contains(r.URL.Path, "/events/delta") || strings.Contains(r.URL.String(), "deltaLink") {
			if m.InvalidateToken {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]interface{}{
					"error": map[string]string{
						"code":    "ErrorInvalidDeltaToken",
						"message": "Delta token is invalid",
					},
				})
				return
			}

			response := map[string]interface{}{
				"value":            m.Events,
				"@odata.deltaLink": fmt.Sprintf("https://mock.graph.com/delta?token=%d", m.Count),
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(response)
			return
		}

		// Subscriptions
		if strings.Contains(r.URL.Path, "/subscriptions") {
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"id":                 "mock-subscription-id",
				"resource":           r.URL.Query().Get("resource"),
				"changeType":         "created,updated,deleted",
				"notificationUrl":    r.URL.Query().Get("notificationUrl"),
				"expirationDateTime": time.Now().Add(72 * time.Hour).Format(time.RFC3339),
			})
			return
		}

		w.WriteHeader(http.StatusNotFound)
	}))

	return m
}

// Close stops the mock server.
func (m *MockOutlookServer) Close() {
	if m.Server != nil {
		m.Server.Close()
	}
}

// AddEvent adds an event to the mock server's event list.
func (m *MockOutlookServer) AddEvent(event MockOutlookEvent) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Events = append(m.Events, event)
}

// Helper function
func containsCalendar(path string) bool {
	return len(path) > 10 && path[:10] == "/calendar/"
}
