package logging

import (
	"context"
	"log/slog"
	"os"
	"runtime"
	"time"
)

// Logger wraps slog.Logger with convenience methods.
type Logger struct {
	*slog.Logger
}

// NewLogger creates a new structured JSON logger.
// level can be "debug", "info", "warn", "error".
func NewLogger(level string) *Logger {
	var l slog.Level
	switch level {
	case "debug":
		l = slog.LevelDebug
	case "info":
		l = slog.LevelInfo
	case "warn":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{
		Level: l,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.String("timestamp", time.Now().UTC().Format(time.RFC3339Nano))
			}
			return a
		},
	}

	handler := slog.NewJSONHandler(os.Stdout, opts)
	return &Logger{slog.New(handler)}
}

// With returns a new Logger with the given attributes attached.
func (l *Logger) With(args ...any) *Logger {
	return &Logger{l.Logger.With(args...)}
}

// Fatal logs at Error level and then calls os.Exit(1).
func (l *Logger) Fatal(msg string, args ...any) {
	l.Logger.Error(msg, args...)
	os.Exit(1)
}

// LogAttrs logs a message at the specified level with structured attributes.
func (l *Logger) LogAttrs(ctx context.Context, level slog.Level, msg string, attrs ...slog.Attr) {
	l.Logger.LogAttrs(ctx, level, msg, attrs...)
}

// SourceAttr returns a slog.Attr with the caller's file and line.
func SourceAttr() slog.Attr {
	_, file, line, ok := runtime.Caller(1)
	if !ok {
		return slog.String("source", "unknown")
	}
	// Trim to just the last two path components
	short := file
	for i := 0; i < 2; i++ {
		if j := len(short) - 1; j > 0 {
			for k := j; k >= 0; k-- {
				if short[k] == '/' {
					short = short[k+1:]
					break
				}
			}
		}
	}
	return slog.String("source", short+":"+itoa(line))
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [20]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(buf[pos:])
}
