package webhookLog

import (
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestDrainQueue(t *testing.T) {
	barrier := make(chan struct{})
	done := make(chan struct{})
	queue := make(chan logEntry, 6)
	queue <- logEntry{message: "one\n"}
	queue <- logEntry{message: "two\n"}
	queue <- logEntry{done: barrier}
	queue <- logEntry{message: "three\n", done: done}
	queue <- logEntry{message: "four\n"}
	close(queue)

	var got []string
	drainQueue(queue, func(message string) {
		select {
		case <-barrier:
			if len(got) == 0 {
				t.Fatal("flush returned before sending the first batch")
			}
		default:
			if len(got) > 0 {
				t.Fatal("flush waited for a later entry")
			}
		}
		got = append(got, message)
	})
	select {
	case <-done:
	default:
		t.Fatal("missing acknowledgement")
	}
	want := []string{"one\ntwo\n", "three\n", "four\n"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDrainQueueLargeMessage(t *testing.T) {
	queue := make(chan logEntry, 2)
	message := strings.Repeat("a", maxMessageBytes-1) + "🍵" + strings.Repeat("界", 1500)
	queue <- logEntry{message: message}
	queue <- logEntry{message: "\xff"}
	close(queue)

	var got strings.Builder
	drainQueue(queue, func(chunk string) {
		if len(chunk) == 0 || len(chunk) > maxMessageBytes || !utf8.ValidString(chunk) {
			t.Fatalf("invalid chunk of %d bytes", len(chunk))
		}
		got.WriteString(chunk)
	})
	if got.String() != message+"\uFFFD" {
		t.Fatal("content changed during chunking")
	}
}

func TestWebhookSenderRetries(t *testing.T) {
	for _, tc := range []struct {
		name     string
		statuses []int
	}{
		{"permanent", []int{400}},
		{"transient", []int{0, 503, 204}},
		{"exhausted", []int{408, 500, 502}},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			attempts := 0
			sender := webhookSender{post: func(message string) (int, time.Duration) {
				if message != "test" || attempts >= len(tc.statuses) {
					t.Fatalf("unexpected extra delivery %q", message)
				}
				attempts++
				return tc.statuses[attempts-1], 0
			}}
			sender.send("test")
			if attempts != len(tc.statuses) {
				t.Fatalf("got %d attempts, want %d", attempts, len(tc.statuses))
			}
		})
	}
}

func TestWebhookSenderPacing(t *testing.T) {
	const cooldown = 170 * time.Millisecond
	var requests []time.Time
	sender := webhookSender{post: func(message string) (int, time.Duration) {
		requests = append(requests, time.Now())
		switch len(requests) {
		case 1:
			return 429, cooldown
		case 2:
			return 204, cooldown
		default:
			return 200, 0
		}
	}}
	sender.send("first")
	sender.send("second")
	sender.send("third")
	if len(requests) != 4 {
		t.Fatalf("got %d requests, want 4", len(requests))
	}
	for i, delay := range []time.Duration{cooldown, cooldown, minInterval} {
		if gap := requests[i+1].Sub(requests[i]); gap < delay {
			t.Errorf("waited %v before request %d, want >= %v", gap, i+2, delay)
		}
	}
}

func TestWebhookSenderLongCooldown(t *testing.T) {
	calls := 0
	sender := webhookSender{post: func(message string) (int, time.Duration) {
		calls++
		if calls == 1 {
			return 429, time.Hour
		}
		return 204, 65 * time.Second
	}}
	before := time.Now()
	sender.send("rate limited")
	sender.send("during cooldown")
	if calls != 1 || sender.next.Before(before.Add(time.Hour)) {
		t.Fatal("extended cooldown was not respected")
	}
	sender.next = time.Now()
	sender.send("after cooldown")
	if calls != 2 || sender.skip || sender.next.Before(before.Add(65*time.Second)) {
		t.Fatal("did not resume normal delivery after extended cooldown")
	}
}

func BenchmarkDrainQueue(b *testing.B) {
	line := strings.Repeat("a", 100)
	b.ReportAllocs()
	b.SetBytes(int64(100 * len(line)))
	for i := 0; i < b.N; i++ {
		queue := make(chan logEntry, 100)
		for j := 0; j < cap(queue); j++ {
			queue <- logEntry{message: line}
		}
		close(queue)
		drainQueue(queue, func(string) {})
	}
}
