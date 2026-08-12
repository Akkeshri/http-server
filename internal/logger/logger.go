package logger

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

type Level string

const (
	LevelDebug Level = "debug"
	LevelInfo  Level = "info"
	LevelWarn  Level = "warn"
	LevelError Level = "error"
)

type Logger struct {
	mu     sync.Mutex
	out    io.Writer
	level  Level
	debug  bool
}

func New(debug bool) *Logger {
	return &Logger{
		out:   os.Stderr,
		level: LevelInfo,
		debug: debug,
	}
}

func (l *Logger) SetOutput(w io.Writer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.out = w
}

type Fields map[string]any

func (l *Logger) log(level Level, event string, fields Fields) {
	l.mu.Lock()
	defer l.mu.Unlock()

	entry := map[string]any{
		"level":     level,
		"event":     event,
		"timestamp": time.Now().UTC().Format(time.RFC3339Nano),
	}
	for k, v := range fields {
		entry[k] = v
	}

	data, err := json.Marshal(entry)
	if err != nil {
		fmt.Fprintf(l.out, `{"level":"error","event":"log_marshal_failed","error":%q}`+"\n", err.Error())
		return
	}
	fmt.Fprintln(l.out, string(data))
}

func (l *Logger) Info(event string, fields Fields)  { l.log(LevelInfo, event, fields) }
func (l *Logger) Warn(event string, fields Fields)  { l.log(LevelWarn, event, fields) }
func (l *Logger) Error(event string, fields Fields) { l.log(LevelError, event, fields) }

func (l *Logger) Debug(event string, fields Fields) {
	if l.debug {
		l.log(LevelDebug, event, fields)
	}
}

func (l *Logger) RequestCompleted(requestID, method, path, remoteAddr string, status int, durationMs int64, cache string) {
	fields := Fields{
		"requestId":  requestID,
		"method":     method,
		"path":       path,
		"status":     status,
		"durationMs": durationMs,
		"remoteAddr": remoteAddr,
	}
	if cache != "" {
		fields["cache"] = cache
	}
	l.Info("request_completed", fields)
}
