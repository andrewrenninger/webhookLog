package webhookLog

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
)

func TestLoggerDelivery(t *testing.T) {
	received := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct{ Content string }
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		received <- payload.Content
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	l := NewDefaultLogger("test", "unused")
	defer l.Close()
	l.mu.Lock()
	l.url = server.URL
	l.mu.Unlock()

	l.Debug("filtered")
	const literal = "100% complete %s \"quoted\" \\ \r\n\tline two"
	l.Info(literal)
	l.Flush()
	check := func(suffix string) {
		t.Helper()
		select {
		case got := <-received:
			if !strings.HasSuffix(got, suffix) || strings.Contains(got, "filtered") {
				t.Fatalf("unexpected message %q, want suffix %q", got, suffix)
			}
		default:
			t.Fatalf("missing delivery for %q", suffix)
		}
	}
	check("[INFO] " + literal + "\n")

	l.SetLevel(Debug)
	l.Debugf("progress %d%%", 50)
	l.Close()
	check("[DEBUG] progress 50%\n")

	l.Error("ignored")
	l.Flush()
	if len(received) != 0 {
		t.Fatal("unexpected extra delivery")
	}
}

func TestLoggerConcurrentUse(t *testing.T) {
	l := &DefaultLogger{queue: make(chan logEntry, 1), stopped: make(chan struct{})}
	go func() {
		defer close(l.stopped)
		drainQueue(l.queue, func(string) { _ = l.webhookURL() })
	}()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l.SetKey("new")
			l.SetLevel(Info)
			l.Info("test")
			l.Flush()
			l.Close()
		}()
	}
	wg.Wait()
	if got := l.webhookURL(); got != webhookBaseURL+"new" {
		t.Fatalf("unexpected URL %q", got)
	}
}

func TestFatalWaitsForDelivery(t *testing.T) {
	if os.Getenv("WEBHOOKLOG_FATAL_HELPER") == "1" {
		l := &DefaultLogger{queue: make(chan logEntry, 2)}
		go drainQueue(l.queue, func(message string) { fmt.Print(message) })
		l.Fatalf("failure %d", 42)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestFatalWaitsForDelivery$")
	cmd.Env = append(os.Environ(), "WEBHOOKLOG_FATAL_HELPER=1")
	output, err := cmd.CombinedOutput()
	exit, ok := err.(*exec.ExitError)
	if !ok || exit.ExitCode() != 1 || !strings.Contains(string(output), "[FATAL] failure 42\n") {
		t.Fatalf("unexpected Fatalf result: %v, output %q", err, output)
	}
}
