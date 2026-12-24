package webhookLog

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPostMessage(t *testing.T) {
	const name = "log \"name\"\\☃"
	const message = "100% \"quoted\"\t\\path\r\n🦔\x00"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected webhook request: %s %q", r.Method, r.Header.Get("Content-Type"))
		}
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decoding webhook payload: %v", err)
		}
		if payload["content"] != message || payload["username"] != name {
			t.Errorf("payload did not round-trip: %#v", payload)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	logger := &DefaultLogger{name: name, url: server.URL}
	if status, delay := logger.postMessage(message); status != http.StatusNoContent || delay != 0 {
		t.Fatalf("got status %d, delay %v", status, delay)
	}
}

func TestPostMessageResponses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/limit":
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"retry_after": 0.25}`)
		case "/unavailable":
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/exhausted":
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset-After", "1.25")
			w.WriteHeader(http.StatusOK)
		case "/malformed":
			w.Header().Set("Retry-After", "invalid")
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, "no JSON here")
		case "/redirect":
			http.Redirect(w, r, "/limit", http.StatusTemporaryRedirect)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	for _, tc := range []struct {
		path   string
		status int
		delay  time.Duration
	}{
		{"/limit", 429, 250 * time.Millisecond},
		{"/unavailable", 503, 2 * time.Second},
		{"/exhausted", 200, 1250 * time.Millisecond},
		{"/malformed", 429, 0},
		{"/redirect", 307, 0},
		{"/invalid%zz", 0, 0},
	} {
		logger := &DefaultLogger{url: server.URL + tc.path}
		status, delay := logger.postMessage("test")
		if status != tc.status || delay != tc.delay {
			t.Errorf("%s: got (%d, %v), want (%d, %v)", tc.path, status, delay, tc.status, tc.delay)
		}
	}
}
