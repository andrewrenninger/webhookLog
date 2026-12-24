package webhookLog

import (
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxMessageBytes = 2000
	minInterval     = 70 * time.Millisecond
	maxRetryWait    = 5 * time.Minute
	maxAttempts     = 3
)

func (l *DefaultLogger) runBack() {
	defer close(l.stopped)
	sender := webhookSender{post: l.postMessage}
	drainQueue(l.queue, sender.send)
}

func drainQueue(queue <-chan logEntry, send func(string)) {
	batch := make([]byte, 0, maxMessageBytes)
	flush := func() {
		if len(batch) > 0 {
			send(string(batch))
			batch = batch[:0]
		}
	}

	for entry := range queue {
		message := strings.ToValidUTF8(entry.message, "\uFFFD")
		if len(message) > maxMessageBytes-len(batch) {
			flush()
		}
		for len(message) > maxMessageBytes {
			n := maxMessageBytes
			for !utf8.RuneStart(message[n]) {
				n--
			}
			send(message[:n])
			message = message[n:]
		}
		batch = append(batch, message...)
		if entry.done != nil || len(queue) == 0 || len(batch) == maxMessageBytes {
			flush()
		}
		if entry.done != nil {
			close(entry.done)
		}
	}
}

type webhookSender struct {
	post func(string) (int, time.Duration)
	next time.Time
	skip bool
}

func (s *webhookSender) send(message string) {
	for attempt := 1; ; attempt++ {
		if s.skip && time.Now().Before(s.next) {
			log.Print("WebhookLog: dropping message during extended cooldown")
			return
		}
		time.Sleep(time.Until(s.next))
		status, retryAfter := s.post(message)
		retry := status == 0 || status == http.StatusRequestTimeout ||
			status == http.StatusTooManyRequests || (status >= 500 && status < 600)

		delay := minInterval
		if retry {
			delay <<= attempt
		}
		if retryAfter > delay {
			delay = retryAfter
		}
		s.next = time.Now().Add(delay)
		s.skip = delay > maxRetryWait

		if status >= 200 && status < 300 {
			return
		}
		if !retry || attempt == maxAttempts {
			if status == 0 {
				log.Printf("WebhookLog: dropping message after %d failed requests", attempt)
			} else {
				log.Printf("WebhookLog: dropping message (HTTP %d)", status)
			}
			return
		}
	}
}
