package webhookLog

import (
	"fmt"
	"os"
	"sync"
	"time"
)

type LogLevel int

const (
	Debug LogLevel = iota
	Info
	Warn
	Error
	Fatal
)

type Logger interface {
	SetLevel(level LogLevel)
	Debug(msg string)
	Info(msg string)
	Warn(msg string)
	Error(msg string)
	Fatal(msg string)
}

var _ Logger = (*DefaultLogger)(nil)

type logEntry struct {
	message string
	done    chan struct{}
}

type DefaultLogger struct {
	name string

	mu    sync.RWMutex
	url   string
	level LogLevel

	queueMu sync.Mutex
	queue   chan logEntry
	closed  bool
	stopped chan struct{}
}

const webhookBaseURL = "https://discord.com/api/webhooks/"

func NewDefaultLogger(name string, key string) *DefaultLogger {
	l := &DefaultLogger{
		level:   Info,
		name:    name,
		queue:   make(chan logEntry, 100),
		stopped: make(chan struct{}),
		url:     webhookBaseURL + key,
	}
	go l.runBack()

	return l
}

func (l *DefaultLogger) SetLevel(level LogLevel) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.level = level
}

func (l *DefaultLogger) enabled(level LogLevel) bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.level <= level
}

func (l *DefaultLogger) SetKey(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.url = webhookBaseURL + key
}

func (l *DefaultLogger) webhookURL() string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.url
}

func (l *DefaultLogger) enqueue(entry logEntry) bool {
	l.queueMu.Lock()
	defer l.queueMu.Unlock()
	if l.closed {
		return false
	}
	l.queue <- entry
	return true
}

func (l *DefaultLogger) Flush() {
	done := make(chan struct{})
	if l.enqueue(logEntry{done: done}) {
		<-done
	} else {
		<-l.stopped
	}
}

func (l *DefaultLogger) Close() {
	l.queueMu.Lock()
	if !l.closed {
		l.closed = true
		close(l.queue)
	}
	l.queueMu.Unlock()
	<-l.stopped
}

func (l *DefaultLogger) Debugf(msg string, args ...interface{}) {
	l.logf(Debug, msg, args...)
}

func (l *DefaultLogger) Infof(msg string, args ...interface{}) {
	l.logf(Info, msg, args...)
}

func (l *DefaultLogger) Warnf(msg string, args ...interface{}) {
	l.logf(Warn, msg, args...)
}

func (l *DefaultLogger) Errorf(msg string, args ...interface{}) {
	l.logf(Error, msg, args...)
}

func (l *DefaultLogger) Fatalf(msg string, args ...interface{}) {
	l.logf(Fatal, msg, args...)
}

func (l *DefaultLogger) Debug(msg string) {
	l.Debugf("%s", msg)
}

func (l *DefaultLogger) Info(msg string) {
	l.Infof("%s", msg)
}

func (l *DefaultLogger) Warn(msg string) {
	l.Warnf("%s", msg)
}

func (l *DefaultLogger) Error(msg string) {
	l.Errorf("%s", msg)
}

func (l *DefaultLogger) Fatal(msg string) {
	l.Fatalf("%s", msg)
}

func (l *DefaultLogger) logf(level LogLevel, format string, args ...interface{}) {
	if !l.enabled(level) {
		return
	}
	msg := fmt.Sprintf(format, args...)
	formatted := fmt.Sprintf("[%s] [%s] %s\n", time.Now().Format(time.RFC3339), levelToString(level), msg)
	l.enqueue(logEntry{message: formatted})
	if level == Fatal {
		l.Flush()
		os.Exit(1)
	}
}

func levelToString(level LogLevel) string {
	switch level {
	case Debug:
		return "DEBUG"
	case Info:
		return "INFO"
	case Warn:
		return "WARN"
	case Error:
		return "ERROR"
	case Fatal:
		return "FATAL"
	}
	return ""
}
