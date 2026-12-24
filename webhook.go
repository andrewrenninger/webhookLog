package webhookLog

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type TimeProvider struct {
	mu   sync.Mutex
	time time.Time
}

func (tp *TimeProvider) Stored() time.Time {
	tp.mu.Lock()
	defer tp.mu.Unlock()
	return tp.time
}

func (tp *TimeProvider) Set(t time.Time) {
	tp.mu.Lock()
	defer tp.mu.Unlock()
	tp.time = t
}

var webhookClient = &http.Client{
	Timeout: 10 * time.Second,
	// Never forward log contents to a redirect target.
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func (l *DefaultLogger) postMessage(message string) (status int, retryAfter time.Duration) {
	payload, err := json.Marshal(struct {
		Content  string `json:"content"`
		Username string `json:"username"`
	}{message, l.name})
	if err != nil {
		return 0, 0
	}

	resp, err := webhookClient.Post(l.webhookURL(), "application/json", bytes.NewReader(payload))
	if err != nil {
		return 0, 0
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	return resp.StatusCode, webhookDelay(resp.StatusCode, resp.Header, body)
}

func webhookDelay(status int, headers http.Header, body []byte) time.Duration {
	if value := headers.Get("Retry-After"); value != "" {
		if delay := delaySeconds(value); delay > 0 {
			return delay
		}
		if when, err := http.ParseTime(value); err == nil {
			if delay := time.Until(when); delay > 0 {
				return delay
			}
		}
	}
	if status == http.StatusTooManyRequests {
		var limit struct {
			RetryAfter json.Number `json:"retry_after"`
		}
		if json.Unmarshal(body, &limit) == nil {
			if delay := delaySeconds(limit.RetryAfter.String()); delay > 0 {
				return delay
			}
		}
	}
	if headers.Get("X-RateLimit-Remaining") == "0" {
		return delaySeconds(headers.Get("X-RateLimit-Reset-After"))
	}
	return 0
}

func delaySeconds(value string) time.Duration {
	seconds, err := strconv.ParseFloat(value, 64)
	if err == nil && seconds > 0 && seconds < (1<<63)/float64(time.Second) {
		return time.Duration(seconds * float64(time.Second))
	}
	return 0
}
